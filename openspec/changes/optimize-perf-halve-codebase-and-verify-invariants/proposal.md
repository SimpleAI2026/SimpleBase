# Proposal

## Why

SimpleBase 已完成多轮功能迭代与执行内核迁移（`codex-acp`），能力闭环完整，但工程债已到临界点，且四项债务相互锁死：

1. **性能门禁当前不可用**：`go run ./cmd/perfbench -suite http` 实测直接失败（引导账号 `423 must_change_password`），仓库无 `output/perf/` 历史产物，`perfbench` 也没有 baseline 对比模式。任何"快了多少"目前都无法被第三方复核。
2. **性能瓶颈有数量级空间**：认证路径全局 `sync.Mutex`、`ratelimit.Store` 单锁、`/databases` 同步回填行数、KV 每命令 3 次串行往返、`filedb`/`ducklake` 每周期全量拷贝 + 整库 SHA-256，都是可被 profile 证实的争用/往返/全量成本。
3. **代码体积膨胀但"删一半"不成立**：实测后端生产代码 **103,880 行**、前端 `ui/src` **46,843 行**；而真正零引用的顶层符号只有 **52 个**（另 60 个仅测试引用）。等价削减的可行上限约 **−20%**（T1），要靠整块功能移除才到 −29%（T2），要到 −50% 必须裁剪产品面（T3）。把"删一半"当无条件目标会在验收时崩掉。
4. **历史缺陷与不变量没有防线**：全仓零属性测试（无 `rapid`/`gopter`/`testing/quick`）；`writeGate` 锁序、单写租约 Fencing、权限格与委托降权、DuckDB 敏感列脱敏、提交-事件因果序、群状态机与停机保持律，全部只靠注释与人工自觉维持。此时做激进优化或大幅删码，等于在无护栏状态下改地基。

本变更的顺序因此是**先造护栏（不变量证明/反例 + 历史缺陷属性化）→ 再做等价瘦身 → 最后分域加速**，并把不可达的目标改成需要显式批准的决策项。

## What Changes

1. **先修验证基础设施（P0）**
   - 修复 `perfbench` 自举（初始密码 → `must_change_password` → 改密 → 重登），新增 `-baseline`/`-max-regress` 对比模式与稳定 JSON 报告；`scripts/loc.sh` 参数化并覆盖 `gofunction`、`ui/src`。
   - 产出 `baseline.md`：体积、样板计数、零引用符号、跨模块耦合与性能基线的可重放实测。

2. **隐含不变量形式化验证与反例挖掘（P1，INV-1 ~ INV-7）**
   - 锁序 DAG 与死锁自由度、单写租约 Fencing/防脑裂、权限格与委托降权/跨租户不可区分、SQL 守卫与系统库脱敏完备性、写提交-事件-审计因果序、run/群状态机与停机保持律、双端契约同构。
   - 手段分三档：Go 有界模型检查器（进 CI）、静态 AST/调用图门禁（进 CI）、TLA+ 离线参考模型（评测用，不进 CI，避免 JVM 依赖）。能证明的给证明，不能的给**最小反例**并修复。

3. **历史已修复缺陷全量属性测试化（P1）**
   - 零依赖 `proptest` 框架（确定性 PRNG + 序列/整数/切片收缩 + 有状态模型对照），`PROPTEST_SEED` 一键复现；快套件进 `go test`，10,000 例深套件进发布前。
   - 覆盖 KV（panic 回滚、TTL 边界、重复输入、`EXISTS` 计数）、SQL 守卫（前导零、多语句/NUL、语法变异）、DuckLake/FileDB 同步与租约、Auth/RLS/路由、ACP/群聊/脱敏、`gofunction` 并发取消、`dev` 双端与 locale 同构。

4. **等价瘦身 T1（P2，硬承诺）**
   - 死符号与别名/薄转发清理；`systemdb`/`config`/`kv`/`proto`/`kv_cmd_*`/`httpkit` 表驱动化；`filedb`+`ducklake` 同步核心合并、`dev` 双写收敛、`cli/group_*` 折叠、sandbox 去重；前端通用表格/抽屉收敛与直通转换器精简。
   - 目标：后端 **−14k ~ −16k**、前端 **−14k**，合计 **≈ −20%**；契约、属性测试与 e2e 全绿。

5. **需批准的决策项（P4，默认不执行）**
   - **T2（≈ −29%）**：移除 `sbcli dev` 工具链、`gocloudagent/cli`、E2B 兼容层、内置 MCP 桥、`gosandbox/image`、单平台驱动。
   - **T3（≈ −50%）**：进一步裁剪沙盒模块、KV 命令层、LLM OpenAI 兼容出口。**BREAKING**（产品面），需产品负责人签署，且届时"不破坏功能"前提不再成立。

6. **分域加速（P3，目标可量化）**
   - **只在三条路径承诺 100x**：高并发锁 convoy（`c=32` 下 RPS ≥10x、P99 ≥5x）、KV 批量（N=100 时 ≥50x）、S3 无变更周期（≥10x 近零开销）。
   - 其余给保守乘数：元数据读 ≥20x、KV 单命令 ≥5x、前端主 chunk ≤50%。
   - **`gofunction` 不承诺 100x**：当前 `ExecFib18` 1,779,489 ns/op，报告自证 tagged-union 上限 2–3x，目标 ≤0.7ms。

## Capabilities

### New Capabilities
- `verification-and-invariants`: 历史缺陷属性测试、隐含不变量形式化验证、性能目标可量化/可复现与规模-注释-测试保护门禁。

### Modified Capabilities
- `platform-architecture`: 架构门禁增加锁序无环、状态机/停机保持律与模块级代码规模预算；明确薄转发与死代码禁令及 T1 削减后的单一核心边界。
- `data-service`: 读路径缓存与增量远端同步的写后读一致性、守卫/脱敏缓存隔离与语义等价。
- `identity-access`: 无锁认证快照下吊销即时生效、权限格单调性、全路由项目归属覆盖与存在性不可区分。

## Impact

- **后端**：`internal/{api,auth,systemdb,app,agentrun,agentbridge,config,ratelimit,observability,objectstore,sbcli}`、`godatabase/{ducklake,filedb,kv,registry,lease,sqlguard,cache}`、`gofunction/{value,internal/interp}`、`gosandbox/{proto,box,host,vm}`、`gocloudagent/{group,acp,cli,cloudagent}`。
- **前端与工具**：`ui/src/{pages,components,services,composables}`、`bench/perfbench/{harness,runner}.go`、`cmd/perfbench/main.go`、`scripts/{loc.sh,test.sh,smoke.sh}`。
- **新增资产**：`internal/testutil/proptest`、`godatabase/internal/testutil/proptest`、INV-1..7 验证器与 `specs/formal/*.tla`、`baseline.md`。
- **兼容性**：`/v1` 路由、错误信封、SSE v4 帧、S3 键/manifest 契约、CLI 信封不变；不新增生产依赖；`TestArchitectureGate` 与 `TestKernelResidueFiles` 不放宽。
