# Design

## Context

动机见 `proposal.md`；全部实测数字见 `baseline.md`（2026-12-14 取证）。设计只依赖这些已测事实：

- 后端生产代码 **103,880 行**（`internal` 62,556 / `gosandbox` 13,488 / `gocloudagent` 10,830 / `godatabase` 9,893 / `gofunction` 7,113），前端 `ui/src` **46,843 行**，测试代码另有 110,349 行 Go + 36,739 行 TS。
- 零引用顶层符号仅 **52 个**（另有 60 个仅测试引用），估算 700–1,100 行——死代码不是主要杠杆。
- 样板族实测：`sql.ErrNoRows` 映射 123 处、`s.conn()` 66 处、`RequireProject` 29 处、`rows.Scan` 30 处；`proto` 编解码 62 函数 / 1,028 行；`kv_cmd_*` 1,162 行；`sbcli/dev_*` 1,628 行；`cli/group_*` 1,027 行；`filedb`+`ducklake` 同步 ≈2,000 行。
- **性能门禁当前不可用**：`perfbench` 自举用初始密码登录，被 `423 must_change_password` 拒绝；无 `output/perf/` 历史产物；无 baseline 对比模式。
- 属性测试基础设施为零（全仓无 `rapid` / `gopter` / `testing/quick`）。
- 硬约束：不新增生产依赖；`TestArchitectureGate` R1–R10 与 `TestKernelResidueFiles`（25 个顶层文件）不得放宽；四个嵌套模块互不 import 根模块；`scripts/comment_guard.sh` 禁止"删注释凑行数"；系统库只读；`/v1` 路由、错误信封、SSE v4 帧、S3 磁盘契约、CLI 信封不变。

## Goals / Non-Goals

**Goals:**
- 把 7 类隐含不变量变成**可机检**产物：能证明的给出证明，证明不了的给出**最小反例**并修复。
- 把历史已修复缺陷全部转成可收缩属性测试，并在 CI 里以固定种子区间可复现。
- 代码体积按 **T1（等价，硬承诺）** 落地，把 T2/T3 变成需批准的显式决策项，而不是含糊的"删一半"。
- 性能按**分域可量化目标**落地，并先修复验证基础设施（perfbench）使目标可被第三方复核。

**Non-Goals:**
- 不做分布式化（无外部锁服务 / 消息队列 / 多副本写）。
- 不改对外协议（REST / SSE / S3 / CLI 信封），不复用"性能"名义放松校验。
- 不弱化或删除测试断言来换取体积或速度指标。
- 不承诺"全仓统一 100x"——见 D6 的分域乘数与其上界依据。

## Decisions

### D1 执行顺序：验证先行 → 等价瘦身 → 加速，每阶段有独立退出条件

```text
P0 基线可复现   → perfbench 自举修复 + baseline 对比模式 + loc.sh 参数化
P1 不变量与属性  → INV-1..7 验证器 + 历史 Bug 属性套件（无一通过则不改生产代码）
P2 等价瘦身 T1   → 每波次必须全绿：契约测试 + 属性测试 + 架构门禁 + e2e
P3 分域加速      → 每个域先 profile 取证，再改，再以同一基准复核
P4 决策项 T2/T3  → 显式批准后才动整块功能
```

顺序不可交换：P3 的锁无关缓存与值层重写若先于 P1，会让"性能提升"与"语义回归"无法区分。

### D2 属性测试框架：零依赖、确定性、可收缩

`internal/testutil/proptest` 与 `godatabase/internal/testutil/proptest` 各自实现（遵守 R9，不互引），API 面刻意小：

```go
type Gen[T any] func(*Rand) T
func IntRange(lo, hi int) Gen[int]
func OneOf[T any](gens ...Gen[T]) Gen[T]
func Slice[T any](elem Gen[T], maxLen int) Gen[[]T]
func Map[A, B any](g Gen[A], f func(A) B) Gen[B]

type Prop func(t *testing.T, r *Rand) bool
func Check(t *testing.T, seed uint64, cases int, p Prop)          // 失败即打印 PROPTEST_SEED
func CheckWithShrink(t *testing.T, seed uint64, cases int, s Shrinker, p Prop)

type Model[S, C any] struct{ Init S; Step func(S, C) (S, error); Ops Gen[C]; Invariants []func(S) error }
func RunModel[S, C any](t *testing.T, m Model[S, C], steps int)  // 有状态模型对照
```

约定：
1. **种子**：`PROPTEST_SEED` 环境变量优先；未设置时按 `测试名+F-固定盐` 派生，保证 CI 与本地一致；失败输出可直接 `PROPTEST_SEED=... go test -run TestX` 复现。
2. **收缩**：序列收缩（删元素→减到最短）、整数收缩（二分逼近）、切片收缩（去重/截断）；每次收缩后重跑同一断言，只保留仍失败的最小用例。
3. **规模**：快套件 200 例（默认，进 `go test`），深套件 10,000 例（`-tags=proptest_deep`，进夜间/发布前），`-race` 至少 200 例。
4. **禁止**：属性测试不得依赖固定时间、真实网络或全局共享状态；时钟、UUID、随机数必须可注入。

### D3 形式化方法分三档，CI 只跑 Go

| 档 | 手段 | 何时用 | 是否进 CI |
| --- | --- | --- | --- |
| A | **Go 有界模型检查器**（状态枚举 + 交错调度，标准库实现） | INV-1/2/5/6 | 是，`-tags=model`，默认 200k 状态上限 |
| B | **静态 AST / 调用图门禁**（`go/parser` + 调用图 + 锁获取偏序图） | INV-1/3/7 与路由树、locales 双射 | 是，随 `go test` 默认执行 |
| C | **TLA+ / TLC 离线参考规范** | INV-2 单写租约、INV-6 生命周期，用于人工评审与反例讲解 | 否（需 JVM）；模型与 A 档保持同构，A 档结果为准 |

选 A 为主的原因：仓库已有 `TestArchitectureGate` 用 `go/parser` 的先例；引入 TLC 到 CI 会带来 JVM 与工具链依赖，违反"不新增依赖"的精神。

### D4 隐含不变量清单（INV-1 ~ INV-7）

| 编号 | 问题（现状仅靠注释/约定） | 验证手段 | 已识别的高嫌疑反例方向 |
| --- | --- | --- | --- |
| INV-1 | 加锁顺序：`writeGate` 要求"先取连接再加锁"；`Registry.mu`、`CatalogSyncer.mu`、`FileSyncer.mu`、`systemdb` 三把 keyedlock 各自成立但无全局偏序 | B 档锁序图 + A 档交错模型 + `-race` | `AcquireBackground`、`Prune`、`EvictIdle` 与 `Sync` 在**连接池耗尽**时形成反转等待环 |
| INV-2 | 单写租约 Fencing：失租写者不得覆盖新纪元 manifest；`(epoch, seq)` 单调；`PutIfAbsent` 冲突即 split-brain | C 档 `SingleWriterLease.tla` + A 档模拟（时钟偏移/暂停/恢复） | 检查与 `PutIfAbsent` 之间的抢占窗口；`WriterEpoch<=0` 时随机 fallback 的跨进程序号冲突 |
| INV-3 | 权限格（`admin ⊃ write,read`，`write ⊅ read`）、委托降权 `P_del ⊆ P_agent ∩ P_caller ∩ ReadOnly`、`:projectID` 全覆盖、403/404 不区分存在性 | B 档路由树门禁 + 集合穷举 + 黑盒差分探测 | `SessionAuthenticator` typed-nil；`IsEndUserCollectionRoute` 白名单漂移；漏挂 `RequireDelegable`；**SQL 通道不受行级规则**被误读为隔离 |
| INV-4 | SQL 守卫与系统库脱敏完备性（只读、单语句、无 NUL、敏感列永不外泄） | 语法差分模糊（CTE / `SELECT * EXCLUDE\|REPLACE` / 别名 / 引号 / 注释拆分 / `PRAGMA` / 表函数）+ 真引擎对照 | 列别名重命名绕过标识符正则；`DESCRIBE`/`SUMMARIZE`/表函数绕过前缀过滤 |
| INV-5 | 写提交→事件→审计因果序；回滚/panic 零残留 | 故障注入点（写前/提交中/提交后/发布前）+ 不变量断言 | `NotifyWrite` 在事务内被调用后外层回滚；KV `Update` panic 后索引/计数残留 |
| INV-6 | run / 群轮次状态机终态吸收；`BeginShutdown` 只取消执行态，不改 `waiting_human` / `awaiting_plan_confirm`；`seq` 单调 | C 档 `AgentLifecycle.tla` + A 档 BFS | `waiting_human` 正恢复为 `running` 时并发停机；瞬时错误重试耗尽与再规划的状态错位 |
| INV-7 | 双端同构：`simplebase dev` ≡ `sbdev.py`；`route_docs.json` ≡ 路由树；`zh-CN.ts` ≡ `en-US.ts` | 差分测试 + AST 双射校验 | `dev` 校验报错顺序；`seed-doc` 幂等冲突；locale 嵌套键非对称 |

### D5 削减策略：T1 硬承诺，T2/T3 走批准

| 档 | 机制 | 目标（对照 `baseline.md` §7） | 验收 |
| --- | --- | --- | --- |
| **T1** | 死符号（52+60，约 0.7–1.1k）；`observability` 别名与薄转发；表驱动化 `systemdb`（−3k）/`config`（−1.4k）/`kv`（−1k）/`proto`（−0.75k）/`kv_cmd_*`（−0.75k）/`httpkit`（−0.8k）；结构合并 `syncx`（−1.2k）、`dev` 双写（−1.5k）、`cli/group_*`（−0.5k）、sandbox 去重（−1k）、`oai_dto`（−0.5k）；前端 −14k | 后端 −14k~−16k，前端 −14k，合计 **≈ −20%** | `scripts/loc.sh --check`（新阈值）+ 全量契约/属性/e2e 绿 |
| **T2** | 整块移除：`sbcli dev` 工具链 −3.5k、`gocloudagent/cli` −2.5k、E2B 兼容层 −2.0k、内置 MCP 桥 −1.2k、`gosandbox/image` −1.7k、单平台驱动 −1.5k | 累计 **≈ −29%** | 额外：受影响 spec 出 REMOVED delta + 迁移说明 + 端到端删除 |
| **T3** | 产品面裁剪：沙盒模块 13.5k、KV 命令层、LLM OpenAI 兼容出口等 | 累计 **≈ −50%** | 需产品负责人签署；届时"不破坏功能"前提已不成立 |

表驱动化的**硬边界**：SQL 文本、wire 帧字节、错误文案、事件顺序、磁盘 JSON 字段都是契约，只能"同字节/同文案"重排，不能"更优雅"改写。每批用金标测试（`objectstore` key 布局、`proto` golden、`kv` 命令语义矩阵）钉住。

### D6 性能：分域量化，乘数必须有上界依据

| 域 | 基准与指标 | 基线来源 | 目标 | 上界/依据 |
| --- | --- | --- | --- | --- |
| 认证与限频热路径 | `perfbench -suite http -c 32`：`HTTP-SELECT1` P99、RPS | P0 实测 + mutex/block profile | **≥10x RPS**（c=32）；P99 ≥5x 改善 | 全局互斥 → 读无锁快照，上界为核数（32x）；按经验取 1/3 |
| 元数据读 | 同上：`HTTP-LISTDB` RPS | P0 实测（含用户库行数回填） | **≥20x** | 请求内 SQL 往返 3→0（命中缓存）；`databases` 计数异步化 |
| KV 单命令 | `perfbench -suite kv`：op/s | P0 实测 | **≥5x** | 事务 + 3 次往返 → 预编译单语句 1 次 |
| KV 批量（N=100） | 同上 | P0 实测 | **≥50x~100x** | 3N 次往返 → 1 次事务 |
| S3 稳态同步 | `godatabase/bench` + 同步周期 CPU | P0 实测 | **≥10x**（无变更周期近零开销） | 无新提交直接跳过；有变更单遍流式摘要 |
| `gofunction` | `BenchmarkExecFib18` ns/op | 1,779,489 ns/op（`bench_report.md`） | **≤0.7ms（≥2.5x）** | 报告明确 tagged union 上限 2–3x；**不承诺 100x** |
| 前端首屏 | `yarn build` 主 chunk KB、LCP | P0 实测 | 主 chunk **≤50%** | Monaco/ECharts 出主包 |

"100x" 只在三条被机制证明存在两个数量级空间的路径上承诺：**锁 convoy（c≥32）、KV 批量往返、S3 无变更周期**。其余路径给保守乘数——把 100x 当全仓统一目标是不可验证的承诺。

必须同时改的验证设施（D7）：`apiKeyCache` 的全局 `sync.Mutex` 换成 `atomic.Pointer` 不可变快照（写时复制 + 代际号），`ratelimit.Store` 换分片原子桶，`projectContext` 复用请求级只读快照；每条都在 INV-3 的属性测试下验证"吊销立即生效"。

### D7 先修性能门禁（否则所有目标不可验证）

1. **自举修复**：`harness.go:96` 改为：初始密码登录 → 命中 `must_change_password` 时调用 `POST /v1/auth/password/initial` 完成改密 → 重新登录。加一条 `TestPerfbenchBootstrap` 防止再次失效。
2. **baseline 对比模式**：`perfbench` 新增 `-baseline <file.json>` 与 `-max-regress <pct>`；输出稳定 JSON（用例 ID、P50/P95/P99、RPS、错误码直方图、阶段占比），非零退出即门禁失败。
3. **口径固定**：`-c 8` 与 `-c 32` 两档；每档先 `warmup` 再采样；报告机器核数与 GOMAXPROCS；同一用例跨版本必须同机对比。
4. **`scripts/loc.sh` 参数化**：目标值从表驱动改为可配置，新增 `gofunction` 与 `ui/src` 两行，`--check` 在 T1 阈值下失败/通过。

### D8 锁无关缓存的正确性契约

任何读无锁缓存必须同时满足四条，缺一不可：
1. **单一发布点**：写路径在事务 `Commit` 成功后调用 `Store.Publish(snapshot)`，其余路径只读 `atomic.Pointer`。
2. **代际号**：快照含 `gen uint64`；吊销/删除递增 `gen`，旧代际在读侧被判定失效（避免 ABA）。
3. **无一等陈旧读**：请求内以 `(gen, snapshot)` 成对读取，跨两次读取必须校验 `gen` 未变。
4. **可测**：`TestCacheWriteThrough` 用 `-race` 与并发读写下断言"提交后下一次读必见新值"。

## Risks / Trade-offs

- **[事实风险] "删一半"在等价前提下不可达** → 用 T1/T2/T3 分档把它变成决策题：T1 硬承诺 ≈ −20%，T2 需批准，T3 需产品签署。不把不可达目标写进验收。
- **[事实风险] "100x" 不是全仓统一乘数** → D6 只对三条路径承诺 100x，其余 2.5x–20x，并逐条给出上界依据与验证命令。
- **[回归风险] 表驱动化改写 SQL 文本 / 帧字节** → 金标测试钉住字节与文案；每批改动必须"契约测试零 diff"。
- **[并发风险] 无锁缓存引入陈旧读或吊销竞态** → D8 四条契约 + INV-3 属性测试 + `-race` 深套件。
- **[语义风险] `gofunction` Tagged Union 破坏 Go 语义边界**（接口 nil、溢出、命名类型、并发闭包）→ 先固化差分测试：同一脚本对原生 `go run` 与解释器结果比对，再重构。
- **[模型漂移] TLA+ 与真实 Go 代码不一致** → C 档只作评审参考，A 档 Go 模型检查器与产品代码共享常量/状态定义，漂移即编译或测试失败。

## Migration Plan

1. P0：修 perfbench + baseline JSON + `loc.sh` 参数化；产出 `baseline.md` 实测表（当前已完成体积部分，性能部分待 perfbench 修复后回填）。
2. P1：`proptest` 框架 → INV-1..7 验证器 → 历史 Bug 属性套件；此阶段发现的反例即回归缺陷。
3. P2：T1 四波次（死资产 / 表驱动 / 结构合并 / 前端），每波独立提交、独立回滚。
4. P3：分域加速，每域"先 profile 后改"，改完用同一基准复核并记录到 `baseline.md`。
5. P4：T2/T3 决策项，批准后单独开 change 实施（不在本变更内默认执行）。

回滚：每波次与每域独立提交；对外协议不变，异常按提交粒度回退即可。

## Open Questions

1. **T2/T3 是否批准？** 涉及删除 `sbcli dev`（本地开发主入口之一）、`gocloudagent/cli`、E2B 兼容层、内置 MCP 桥。默认不执行，需产品负责人逐项签字。
2. **CI 是否允许 TLC/JVM？** 默认否（仅 A/B 档进 CI），C 档模型作为评审附件。
3. **`gofunction/value` 重写幅度**：实测根模块零引用，可将导出类型从接口改为结构体。是否需要为外部（模块外）使用者保留兼容别名层？默认不保留（模块 README 已声明"公共 API 仍不稳定"）。
4. **性能目标是否采用"同机对比"作为唯一口径**？跨机绝对值差异大，默认只认可同机 baseline 差分。
