# Tasks

## 1. P0 基线与验证基础设施（先让目标可验证）

- [x] 1.1 修复 `perfbench` 自举：`bench/perfbench/harness.go` 在初始密码登录返回 `must_change_password` 时调用 `POST /v1/auth/password/initial` 改密并重登；新增 `TestPerfbenchBootstrap`，验证 `go run ./cmd/perfbench -suite http -c 4 -n 40` 退出码为 0。
- [x] 1.2 为 `perfbench` 增加 `-baseline <json>` 与 `-max-regress <pct>` 对比模式及稳定 JSON 报告（用例 ID、P50/P95/P99、RPS、错误码直方图、阶段占比）；新增 `TestPerfbenchCompare` 验证超容差时非零退出（`go test ./bench/perfbench`）。
- [x] 1.3 参数化 `scripts/loc.sh`：目标表可配置并新增 `gofunction` 与 `ui/src` 两行，`--check` 在 T1 阈值（后端 −14k、前端 −14k）下判定；验证 `./scripts/loc.sh` 打印与 `baseline.md` §1 一致（±1%）。
- [x] 1.4 用修好的 `perfbench` 跑 `-suite http|db|kv -c 8` 与 `-c 32`、`gofunction` 基准与 `ui` 构建，把实测值回填 `baseline.md` §6 并保存 JSON 到 `openspec/changes/optimize-perf-halve-codebase-and-verify-invariants/perf-baseline/`；验证同机重跑 RPS 波动 ≤10%。
- [x] 1.5 在 `internal/testutil/proptest` 与 `godatabase/internal/testutil/proptest`（R9 互不 import）实现确定性 PRNG、`PROPTEST_SEED` 复现、序列/整数/切片收缩器与 `RunModel` 有状态驱动器，并附框架自测（收缩到最小反例、种子稳定）；验证两包 `go test` 通过且无外部依赖（`go list -deps` 仅标准库）。

## 2. P1 隐含不变量形式化验证与反例挖掘（INV-1 ~ INV-7）

- [x] 2.1 **INV-1 锁序 DAG**：实现锁获取偏序静态分析（`go/parser` + 调用图）与并发交错模型，覆盖 `writeGate`、连接池、`Registry.mu`、`CatalogSyncer.mu`、`FileSyncer.mu`、`systemdb` 三把 keyedlock；输出 DAG 并验证零环；`go test ./internal/app -run TestLockOrderDAG` 与 `cd godatabase && GOWORK=off go test -race ./ducklake ./registry ./lease` 通过。
- [x] 2.2 **INV-2 单写租约 Fencing**：编写 `specs/formal/SingleWriterLease.tla` 与同构 Go 模型检查器（租约续期/抢占/时钟偏移/暂停恢复/`WriterEpoch<=0`），证明旧纪元永不覆盖新快照；反例即修复并加回归；`GOWORK=off go test ./filedb ./ducklake -run TestLeaseFencing` 通过。
- [x] 2.3 **INV-3 权限格与路由覆盖**：实现权限集合穷举验证器（`admin ⊃ write,read`、`write ⊅ read`、委托子集公式）与 Echo 路由树门禁（`:projectID` 中间件、`RequireDelegable`、typed-nil 免疫、403/404 不可区分）；`go test ./internal/auth ./internal/api -run 'TestPermissionLattice|TestRouteTreeCoverage'` 通过。
- [x] 2.4 **INV-4 SQL 守卫与脱敏完备性**：实现 DuckDB 语法差分模糊器（CTE、`SELECT * EXCLUDE|REPLACE`、别名、引号标识符、注释拆分、`PRAGMA`/`COPY`/表函数），对照真实引擎结果验证守卫与 `system_redact`；修复绕过反例；`go test ./internal/api/datahttp -run TestSQLGuardFuzz` 与 `GOWORK=off go test ./sqlguard` 通过。
- [x] 2.5 **INV-5 写提交-事件-审计因果序**：在 `kv`、`datahttp`、`systemdb` 注入写前/提交中/提交后/发布前故障与 panic，断言零未提交事件、零缓存污染、零水位推进；`go test -race ./internal/api/datahttp ./internal/systemdb` 与 `GOWORK=off go test ./kv` 通过。
- [x] 2.6 **INV-6 状态机与停机保持律**：编写 `specs/formal/AgentLifecycle.tla` 与 Go BFS 状态探索器，证明终态吸收、`seq` 单调、停机不改 `waiting_human`/`awaiting_plan_confirm`；`go test -race ./internal/agentrun ./internal/app` 与 `cd gocloudagent && GOWORK=off go test -race ./group` 通过。
- [x] 2.7 **INV-7 双端与多语言同构**：实现 AST/JSON 静态双射校验（`route_docs.json` ≡ 路由表、`zh-CN.ts` ≡ `en-US.ts` 零重复键）与 `simplebase dev` ↔ `sbdev.py` 差分测试；验证对应测试与 `test_sbdev.py` 通过。

## 3. P1 历史已修复缺陷属性测试化

- [x] 3.1 `godatabase/kv` 有状态属性测试：内存参考模型对照随机 `Set/SetEX/Get/MGet/Del/Exists/HSet/HDel/SDiff/TTL/Scan/AdvanceClock/PanicTx`，验证 `EXISTS` 精确计数、`-1/-2` 语义、游标收敛、panic 零残留、主副表行数一致；`GOWORK=off go test -race ./kv` 快套件 200 例、`-tags=proptest_deep` 10,000 例全绿。
- [x] 3.2 存储与守卫属性测试：`sqlguard`（前导零、多语句、NUL、变体）、`ducklake`/`filedb`（flush 与并发写交错、seed 前延迟同步、失租停传）、`cache`（LRU 容量硬上限、淘汰不泄漏句柄）；`-race` 全绿。
- [x] 3.3 应用与运行时属性测试：`auth`（委托降权、吊销并发）、`datahttp`（RLS `total` 一致）、`agentrun`/`gocloudagent`（ACP 分块流、脱敏、慢首字节超时、群状态跃迁）、`gofunction`（并发 `RunJSON` 随机取消、init 取消不污染后续）、`sbcli`/`ui`（清单重放、locale 同构）；各包 `-race` 全绿。
- [x] 3.4 建立属性测试分层运行口径：默认快套件并入 `go test`，深套件由 `-tags=proptest_deep` 触发并接入 `scripts/test.sh`；验证 `./scripts/test.sh -race` 与深套件两条命令均可独立运行且失败可复现。

## 4. P2 等价瘦身 T1（硬承诺，逐波次可回滚）

- [x] 4.1 Wave 1 死资产清理：删除 52 个零引用符号中已确认非协议值的部分、60 个仅测试引用符号对应实现、`observability` 未使用别名、`objectstore` 薄转发、`gocloudagent` 空桩与已淘汰引擎文档；保留协议值常量清单；`TestArchitectureGate`、`TestKernelResidueFiles`、`./scripts/smoke.sh` 通过，`./scripts/comment_guard.sh` 无孤儿注释删除。
- [ ] 4.2 Wave 2 表驱动化：`systemdb` 泛型 `onConn/queryOne/execTx`（−3k）、`config` struct-tag 加载（−1.4k）、`kv` 共享泛型引擎（−1k）、`proto` 表驱动编解码（−0.75k，golden 字节零 diff）、`kv_cmd_*` 命令表（−0.75k）、`httpkit` 守卫与参数绑定（−0.8k）；所有契约测试与金标测试零 diff 通过。
- [ ] 4.3 Wave 3 结构合并：抽出 `godatabase/syncx` 统一 `filedb`/`ducklake` 远端快照与水位状态机（−1.2k）、`simplebase dev` 与 `sbdev.py` 共用单一校验内核（−1.5k，两端 expect.json 仍逐字一致）、`gocloudagent/cli/group_*` 折叠到 `group` 端口（−0.5k）、`gosandbox` 重复进程/日志/文件辅助去重（−1k）、`oai_dto` 表驱动（−0.5k）；`verify.sh`、`test_sbdev.py`、`objectstore` 金标与 e2e 通过。
- [ ] 4.4 Wave 4 前端收敛：抽取配置驱动的表格/抽屉/三态/确认弹窗复用体，精简直通转换器与重复页面骨架（`components` 23.9k、`pages` 6.4k、`services` 6.1k、`composables` 5.6k 共 −14k）；`cd ui && yarn typecheck && yarn test && yarn build` 0 错误、覆盖率 ≥90%。
- [ ] 4.5 测试套件随删随减：删除已删实现的专属测试，保留行为断言不弱化；核对测试覆盖的保留符号集合无遗漏；`go test ./...`、`cd ui && yarn test` 与属性快套件全绿，并记录「删除生产行 / 连带测试行」双列数字到 `baseline.md`。
- [ ] 4.6 T1 验收：`./scripts/loc.sh --check` 通过（后端 −14k±2k、前端 −14k±2k，合计 ≈ −20%），`./scripts/comment_guard.sh` 通过，架构门禁基线只降不升；把结果写入 `baseline.md` §7 实测列。

## 5. P3 分域加速（先 profile 后改，同机基准复核）

- [ ] 5.1 认证与限频无锁化：`apiKeyCache` 改 `atomic.Pointer` 不可变快照（写时复制 + 代际号 + 提交后单一发布点），`ratelimit.Store` 改分片原子桶，`projectContext` 复用请求级只读快照；满足设计 D8 四条契约，`-race` 下 `TestCacheWriteThrough` 与吊销即时生效测试通过。
- [ ] 5.2 网关热路径分配归零：默认关闭的 stage timing/access log 零堆分配（移除逐请求 `zap.Field` 与 context 构造），预编译中间件链；`go test -bench=BenchmarkMiddleware -benchmem` 显示 0 allocs/op。
- [ ] 5.3 SystemDB 写穿目录缓存与统计异步化：覆盖 `projects/databases/collections/sites/rate_limits/llm_settings`，`databases.list` 行数增量维护、审计与指标零拷贝批缓冲；写后读属性测试通过，`perfbench -suite http -c 32` 的 `HTTP-LISTDB` RPS 相对基线 ≥20x。
- [ ] 5.4 KV 预编译流水线与 SQL 守卫缓存：连接级 `*sql.Stmt` 缓存、热键元信息缓存、批量命令单事务流水线；`sqlguard` 与敏感列扫描按 `(规范化语句哈希, 系统库标记, 只读标记)` 建分片 LRU；INV-4/INV-5 测试通过，`perfbench -suite kv` 单命令 ≥5x、批量 N=100 ≥50x。
- [ ] 5.5 S3 增量同步：脏提交检测 + 无变更直接跳过 + 增量导出与流式单遍 SHA-256；INV-2 与恢复属性测试通过，稳态周期 CPU 相对基线 ≥10x 降低。
- [ ] 5.6 `gofunction` 值层重构：`value` 改 Tagged Union（标量零堆分配），`compilefast.go` 落地循环/切片/映射/`append` 超指令融合；先固化"同脚本对照原生 Go 输出"的差分测试，再重构；`BenchmarkExecFib18` ≤0.7ms（≥2.5x，不宣称 100x），全部语义/并发属性测试通过。
- [ ] 5.7 前端包体积与轮询收敛：Monaco/ECharts 严格异步分块、列表与日志虚拟滚动、`AgentFleet`/`AgentRuns`/`Dashboard` 合并为共享退避推送；`yarn build` 主 chunk ≤50% 基线，首屏 LCP 与列表帧时间达到 `baseline.md` 记录的目标。
- [ ] 5.8 性能汇总复核：用 §1.2 的对比模式跑 `-suite all -c 8` 与 `-c 32`，产出"基线 → 目标 → 实测 → 是否达标"对照表写入 `baseline.md` §6；未达标项标注原因而非调低目标。

## 6. P4 需批准的决策项（默认不执行）

- [ ] 6.1 T2 影响评估报告：列出移除 `sbcli dev`、`gocloudagent/cli`、E2B 兼容层、内置 MCP 桥、`gosandbox/image`、单平台驱动的代码量、受影响 spec 与用户场景、替代路径，供产品负责人逐项批准（未批准则本任务标记为「不执行」，不影响 T1 验收）。
- [ ] 6.2 若 T2 获批：出对应的 REMOVED 增量规范与迁移说明，删除实现与专属测试，重跑全量门禁。
- [ ] 6.3 T3 产品面裁剪的可行性说明（沙盒模块、KV 命令层、LLM 兼容出口），明确"届时不再保证功能完整"，仅作决策输入。

## 7. 整合验收与门禁固化

- [ ] 7.1 全量矩阵：`./scripts/smoke.sh`、`./scripts/test.sh -race`、`GOWORK=off go test ./... -timeout 900s`（`godatabase`）、`go test -race ./...`（`gofunction`、`gosandbox`、`gocloudagent`）、`scripts/examples-verify/verify.sh`、`tests/e2e/run.sh` 全部 0 FAIL。
- [ ] 7.2 门禁固化：新增 `TestLockOrderDAG`、`TestRouteTreeCoverage`、`TestSQLGuardFuzz`、`TestLeaseFencing`、`TestProptestFast` 与 perfbench 对比门禁接入 `scripts/test.sh`；验证一次故意引入反向依赖/环状加锁/零引用符号/性能退化时各门禁均失败。
- [ ] 7.3 文档同步：更新 `internal/README.md` 依赖清单、`AGENTS.md` 的规模与验证口径、`openspec/README.md` 能力表；`go test ./internal/app -run TestArchitectureGate -update` 只接受下降；`openspec validate optimize-perf-halve-codebase-and-verify-invariants --strict` 通过。

## Workflow follow-up

- 待 T1 与 P3 全部验收后执行 `openspec archive optimize-perf-halve-codebase-and-verify-invariants`，增量合入 `openspec/specs/`。
- T2/T3 若获批准，另开独立 change 实施，不复用本变更的验收口径。
