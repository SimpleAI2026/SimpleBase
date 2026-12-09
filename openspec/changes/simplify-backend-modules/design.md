# Design

依据 `skills/simplify-code`（submodule `81347c5`，v2.3.0）：`SKILL.md` 工作流 0–7、`references/levels.md`、`references/refactoring.md`、`references/backend.md`、`references/rules.md` §6/§7/§19/§20/§22。

**模式 Refactor，强度 ultra。** ultra 允许额外审视 YAGNI、近重复必须同步修改的代码、以及范围内的私有模块是否仍应存在；但**实际应用仍须等价**，收缩 API、删模块、外移只作为建议等批准。这正是本变更的边界：能直接落地的只有等价项，剩下的写成分级建议。

## 一、口径与注释规则

### 行数口径

```bash
./scripts/loc.sh   # 生产 .go（排除 _test.go）总行、注释、空行、代码、目标、允许代码、需减代码及占比
```

`--check` 未达标退出 1。四区域以此为准，不换口径。

### 注释规则（硬约束，可机械校验）

1. 注释只能随它描述的代码一起删除；不因为「占行数」而删注释。
2. 文件头注释块（`// 文件说明` + 用法 / 调用架构 / 主要符号）在删代码后必须同步移除失效条目——这是随代码更新，不是删注释。
3. 改写注释（例如把实现细节注释改为说明为什么）允许，但要在 diff 里可辨认。
4. `scripts/comment_guard.sh` 逐文件检查 diff：删除的注释若与同文件删除的代码不共享标识符、也没有同文件或同批纯搬移的相似新增注释、文件也没被删/改名，即报「孤儿注释删除」并退出 1。开工前的历史未提交改动写进 `COMMENT_GUARD_BASELINE` 基线文件后跳过。

基线（2026-12-05）：`gocloudagent/group/fence.go`、`internal/api/cataloghttp/projects.go` 已有孤儿删除，属开工前状态，已列基线。

### 因此目标等价于代码目标

| 区域 | 总行 | 注释+空行（固定） | 现有代码 | 目标 | 允许代码 | 需减代码 | 占现有代码 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `internal/` | 76,741 | 17,328 | 59,413 | 50,000 | 32,672 | −26,741 | 45% |
| `gosandbox/` | 20,634 | 6,764 | 13,870 | 15,000 | 8,236 | −5,634 | 40% |
| `gocloudagent/` | 16,934 | 4,119 | 12,815 | 10,000 | 5,881 | −6,934 | 54% |
| `godatabase/` | 14,321 | 4,188 | 10,133 | 10,000 | 5,812 | −4,321 | 42% |

**四个目标都需要删掉 40%–54% 的实际代码。** 这是本次取证最重要的结论：之前把注释块当成主要杠杆的方案不成立——注释不是可削减项。

## 二、取证结果（实测，非估算）

工具：`go/ast` 引用分类（生产引用 / 仅测试引用 / 零引用）、纯转发检测、单实现接口检测、8 行归一化窗口重复（剔除纯错误处理窗口后重算）、单行转发文件统计。脚本在 `.session_tmps/<session>/`，可重放。

| 指标 | internal | gosandbox | gocloudagent | godatabase |
| --- | --- | --- | --- | --- |
| ≥100 行生产函数 | 21 | 3 | 2 | 7 |
| 零引用顶层符号（个 / 行） | 91 / 212 | 13 / 64 | 6 / 75 | 3 / 10 |
| 仅测试引用（个 / 行） | 100 / 491 | 13 / 109 | 7 / 57 | 9 / 80 |
| 纯转发函数（个） | 67 | 9 | 10 | 12 |
| 单行转发集中文件（个） | — | — | — | — |
| 语义重复行（8 行窗口） | 17,270（22%） | 3,177（15%） | 1,885（11%） | 1,894（13%） |

单行转发函数合计 164 个、涉及 39 个文件；最集中的是 `internal/api/datahttp/adapter.go`（13 个 / 269 行）、`internal/observability/zaplog.go`（10 个 / 229 行）、`internal/api/httpkit/audit.go`（6 个 / 376 行）、`internal/api/datahttp/kv_init.go`（6 个 / 127 行）、`gosandbox/vm/applevm/vmm_darwin.go`（6 个 / 238 行）。

单实现接口 150 个，但**大多数是分层端口**：`internal/agentrun/ports.go`、`agentbridge/ports.go`、`gosandbox/vm/driver.go` 的接口由别的包实现（`internal/app`、`vm/box`、`vm/applevm`、`vm/local` 或测试里的 fake）。删除这些端口会把跨层依赖变成具体类型，属于架构回退，不能算简化。真正可收缩的是「同包唯一实现且没有测试 fake」的那一类，需要逐个核对，不入批量任务。

### 样板族（可机械收敛，行数为上限估算）

| 样板 | 实测出现次数 | 收敛方式 | 上限节省 |
| --- | --- | --- | --- |
| `s.conn()` + `if connErr != nil` 前置 | 124 处（其中 54 个函数 ≤22 行，共 3,515 行） | `Store` 内统一的 `onConn(func(*sql.DB) error)` | ≈370 |
| `pc, err := httpkit.RequireProject(c); if err != nil { return httpkit.WriteError(c, err) }` | 85 处，跨 8 个 `*http` 包 | `httpkit.WithProject(c, func(pc) error)` 包装 | ≈250 |
| `errors.Is(err, sql.ErrNoRows)` → 映射 3 行 | 73 处 | `systemdb`/`queryOne` 已有泛型，收敛到 helper | ≈145 |
| `sbcli` 的 `need(f, "x")` + 两行错误返回 | 93 处，10 个文件 | 参数结构体 + 反射/表驱动解码 | ≈280 |
| `objectstore.KeyBuilder` 对 `blob.KeyBuilder` 的 16 个转发方法 | 25 处字面量、16 个方法 | 直接用 `blob.KeyBuilder`，保留 `RootPrefix` 字段用法 | ≈40 |
| `observability` 对 zap 的 75 个别名 + 52 个日志方法变量 | 全仓零调用（仅 1 个测试用 `observability.String`） | 删别名，调用方直接用 `zap` | ≈75 |

### 同构结构（需要特征测试才能动）

- `gosandbox/proto/codec.go`：60 个 `encodeX`/`decodeX`，合计 714 行，结构一致（`writer.u32` + 字段 + `reader` 逆序）。可表驱动化，但帧字节、字段顺序、`ErrTruncated`/`ErrFieldTooLong` 文本是 wire 契约。
- `godatabase/kv` 五类型：1,229 行有效代码、41 个方法，`getMeta`/`validKeys` 骨架在每个类型重复 4–5 次。SQL 文本与返回类型是命令契约。
- `internal/systemdb`：7,349 行有效代码，`queryOne`/`queryList`/`execAffectOne`/`flushBatch` 已存在（已迁移 50 处调用），仍有 124 处 `s.conn()` 与 26 处裸 `rows.Scan`。

### 功能块体量（ultra 允许质疑「是否仍需存在」）

| 功能块 | 有效代码 | 说明 |
| --- | --- | --- |
| `gocloudagent/cli` | 4,403 | 24 个文件，`group_*` 六个文件 ≈1,650 行 |
| `internal/systemdb` | 7,349 | 最大单包 |
| `internal/api/datahttp` | 6,183 | 含 KV 命令分发 1,162 行 |
| `internal/sbcli` | 3,572 | 其中 `dev_*` 1,701 行（本地开发/回放工具链） |
| `internal/api/sandboxhttp/e2b_*` | 1,505 | E2B 兼容层 |
| `internal/api/perfbench` | 1,496 | 已有 K3 外移计划 |
| `internal/api/mcp_*` | 1,175 | 内置 MCP 桥 |
| `gosandbox/vm/applevm` | 995 | 仅 darwin |
| `godatabase/cmd` | 649 | 独立 CLI |

## 三、分级：什么能直接做，什么必须批准

### A 类（等价，本变更主体，`skip_specs` 成立）

| ID | 位置 | 动作 | 风险 |
| --- | --- | --- | --- |
| A-1 | `terminalTurn`、`scopedPolicy`、`invalidf`、`turnContext`、`traceToolOutputMax`、`traceToolCardMaxChars` | 删除（全仓含测试零引用），同步文件头索引 | 编译可证 |
| A-2 | `observability` 的 zap 别名块、`httpkit.FieldString/FieldDuration`、`objectstore.KeyBuilder` 转发方法 | 删别名层，调用方直接用底层包 | 低：内部包，引用可核 |
| A-3 | 98 个纯转发函数中「无校验、无追踪、无所有权移交」的部分 | 内联到调用点 | 中：逐个确认 `defer`/闭包/接口实现 |
| A-4 | `s.conn()`、`RequireProject`、`ErrNoRows`、`need/mustFlags` 四族样板 | 抽统一入口，错误文案与返回顺序不变 | 中：错误优先级 |
| A-5 | `internal/config` 的 `applyYAML` Agent/LLM 内联段；`NewMetrics`；`RunDoctor`；`Import`；`Factory.Open`；`cache.evict` | 拆分为按域函数，顺序与清理次数不变 | 中 |
| A-6 | `vm/box` 与 `vm/applevm` 的 `resolveCwd`/`kindOf`/`isNotExist` 三份逐字重复 | 收敛到 `vm` 与 `proto` | 低 |
| A-7 | 文件级搬移：`filedb/remote.go`、`tools.go`、`repl.go`、`godb-cli.go`、`box/session.go` | 纯搬移，不减少代码 | 低 |

A 类合计上限估算（不是测量）：`internal` ≈3.2k、`gosandbox` ≈0.7k、`gocloudagent` ≈0.6k、`godatabase` ≈0.5k 代码行。相对需求缺口分别是 26.7k / 5.6k / 6.9k / 4.3k，**A 类只能覆盖 9%–13%**。

### B 类（需批准：改签名、需新测试基础设施）

| ID | 动作 | 收益估算 | 代价 |
| --- | --- | --- | --- |
| B-1 | `proto/codec` 表驱动编解码 | ≈300（714 行的 40%） | 需全 30 种 Kind 的字节快照，wire 契约风险中高 |
| B-2 | `kv` 五类型 CRUD 模板合并（泛型骨架） | ≈300（1,229 行的 25%） | SQL 文本与命令返回值必须逐字保持，需每命令用例 |
| B-3 | `sbcli` 命令表 + 参数结构体 | ≈280–430 | CLI 输出是逐字契约，需快照测试 |
| B-4 | `gocloudagent/cli` 子命令注册表 | ≈400（4,403 行的 9%） | 需 CLI 快照 |
| B-5 | 收缩「同包唯一实现且无 fake」的接口 | ≈150 | 逐个核对实现者，误判即架构回退 |
| B-6 | `datahttp`/`httpkit`/`app` 的适配器合并（`sqlLeaseAdapter` 与 `kvLeaseAdapter` 除格式外逐字相同） | ≈60 | 低风险，但改内部导出 |

B 类合计约 1.5k 行。A+B 仍未到任何目标。

### C 类（范围决策，不计入简化收益）

| ID | 选项 | 移出/删除行数 | 代价 |
| --- | --- | --- | --- |
| C-1 | `internal/api/perfbench` → `bench/`（既有 K3 计划） | 1,496 | `cmd/perfbench` 与 `internal/app` 测试引用需改 |
| C-2 | `internal/sbcli/dev_*`（本地开发回放）是否仍需保留 | 1,701 | 失去本地回放能力 |
| C-3 | `internal/api/sandboxhttp/e2b_*` + `e2bproto`（E2B 兼容层） | 1,884 | 失去 E2B 协议兼容 |
| C-4 | `internal/api/mcp_*`（内置 MCP 桥） | 1,175 | 失去内置 MCP |
| C-5 | `gocloudagent/cli` 独立为模块 | 4,403 | 只移出统计口径，代码不减少；R9 边界要重审 |
| C-6 | `internal/sbcli` 移入 `packages/` | 3,572 | 同上 |

C 类是唯一能让 `internal` 接近 50k 的路径，但它是**功能取舍**，必须由用户决定，且要在报告里与简化收益分开列。

## 四、可达性结论与建议

| 区域 | 现状总行 | A 类后（估算） | A+B 后（估算） | 目标 | 是否可达 |
| --- | --- | --- | --- | --- | --- |
| `internal/` | 76,741 | ≈73.5k | ≈72k | 50,000 | 否；需 C 类合计 ≈11k 或删功能 |
| `gosandbox/` | 20,634 | ≈19.9k | ≈19.6k | 15,000 | 否；缺口 4.6k 无等价手段 |
| `gocloudagent/` | 16,934 | ≈16.3k | ≈15.9k | 10,000 | 否；缺口 5.9k，54% 代码要消失 |
| `godatabase/` | 14,321 | ≈13.8k | ≈13.5k | 10,000 | 否；缺口 3.5k |

建议把目标改成三段式，并在每个检查点贴数：

1. **可承诺（等价）**：A 类全做，`internal ≈73.5k`、`gosandbox ≈19.9k`、`gocloudagent ≈16.3k`、`godatabase ≈13.8k`。这已包含 98 个转发、4 大样板族、全部死代码与长函数拆分。
2. **需批准（结构）**：B 类全做，再降约 1.5k，其中 `godatabase` 可到 ≈13.5k。
3. **需决策（范围）**：C 类按功能取舍，单列「外移/删除行数」，不写成简化收益。若目标是硬约束，请在 A+B 之后按 C 表逐项拍板。

不做的事：不通过删注释、合并空行、把代码写得更密、弱化断言来凑数。目标未达成就如实报差额。

## 五、冻结契约与可变面

冻结：导出符号与签名（嵌套模块只增不改不删）、HTTP 路径与错误文案、SSE 帧、`proto` 帧字节布局与错误文本、`godatabase` 磁盘契约（S3 键、manifest/lease/instance-format 字段）、`Factory.Open` 的清理次数与顺序、`config` 覆盖顺序与键名、依赖方向 R1–R10。

可变：私有函数、同包文件划分、私有 helper 边界、错误包装的措辞（同包装链）、`internal/` 内未被引用的导出符号（删前用引用工具核对）。

## 六、顺带发现（只报告，不在本变更修复）

1. `internal/observability/zaplog.go:162`：`Int32p = zap.Int32`，应为 `zap.Int32p`。当前全仓无调用，属于潜伏陷阱；修它会改变导出符号行为，按 Optimize 单独立项。
2. `git diff` 显示 `gocloudagent/group/fence.go`、`internal/api/cataloghttp/projects.go` 在开工前就删掉了实现注释（代码保留），属既有状态，未纳入本变更。

## 七、检查点

每个批次结束：`./scripts/loc.sh`、`./scripts/comment_guard.sh`、`gofmt -l`、目标包 build/vet/test、`TestArchitectureGate`。数字不动或注释保护失败即回退该批，不用叙述替代证据。
