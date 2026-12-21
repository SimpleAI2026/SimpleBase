# Design

依据：`simplify-code-v2`（v2.2.0）及 `references/{refactoring,assessment,languages,backend,frontend,rules}.md`。全部发现均经 **2026-12-19 工作区实测**：
- Go：`scripts/loc.sh` + 跨模块 `golang.org/x/tools/go/packages` + `go/types` 类型精确引用图 + 结构体未读字段/单实现接口/恒定返回值分析 + AST Type-2 归一化克隆 + McCabe 圈复杂度扫描；
- 前端：`TypeScript 5.9.3` Program + `@vue/compiler-sfc` `<script setup>`/`<template>` 死 props/emits/bindings 分析 + `zh-CN.ts` 全仓死 i18n Key 交叉检索 + 人工源码核验。**不编造任何引用计数与估算。**

## 全局冻结契约（Frozen Surface）

1. **依赖边界（R1–R10）**：`internal/app/arch_gate_test.go` 与 `gocloudagent/dependency_boundary_test.go` 保持通过；四个独立模块不 import 根模块，不新增第三方依赖，不改 `go.mod` / `package.json` / `tsconfig.json` / `vite.config.ts`。
2. **协议与外部格式**：REST `/v1` 路径、错误信封与文案、SSE v4 帧格式、ACP/MCP 线协议、S3 对象键与 manifest、SQL 守卫与系统库只读契约、`simplebase dev` ↔ `sbdev.py` 双端一致性不变。
3. **门禁基线**：`scripts/comment_guard.sh` 禁止删注释凑行数；`TestArchitectureGate` 基线只降不升；不删除测试用例或弱化断言来掩盖回归（仅允许随已删除的生产实现同步清理专属私有测试）。

---

## 第 1 域：`gocloudagent/` 分析

### 1.1 基线与测试状态

- **规模**：69 个生产 Go 文件，15,724 总行（注释 2,844 / 空行 1,164 / **代码 11,716 行**），-20% 目标需削减 **2,343 代码行**。
- **子包分布**：`acp` 3,344 总行、`cli` 3,139+ 总行、`group` 2,815 总行、`plan` 2,141 总行、`cloudagent` 1,994 总行、`mcp` 1,013 总行、`agentcore` 627 总行、`skills` 129 总行。
- **基线测试**：`cd gocloudagent && GOWORK=off go test ./...` 全量通过（`acp` 7.4s、`group` 1.9s、`agentcore` 0.9s，其余 <1s）。
- **跨模块耦合核实**：根模块 `internal/` 对 `gocloudagent` 的引用集中在 `cloudagent`、`group`、`acp`、`agentcore`、`mcp`、`plan`；`gocloudagent/cli` 仅被模块根门面 `gocloudagent/cli_entry.go` 引用（1 处），服务进程完全不依赖 `cli`。

### 1.2 候选清单

分类口径：`apply`（等价安全可直接做）、`propose`（涉及导出符号、架构/接口或功能裁剪，需确认批准）、`skip`（有合理保护契约，保留）。

| ID | P | 位置 | 现状问题 → 优化方案 | 预估净减 | 风险 | 分类 |
| --- | --- | --- | --- | ---: | --- | --- |
| GCA-01 | P2 | `acp/profile_codex.go:603`、`group/engine_state.go:35,46`、`group/registry.go:140`、`group/engine_exec.go:50`、`cli/group_runner.go:70` | 确认死代码清理：删除 `var _ = strconv.Itoa` 及 `strconv` import；删除零引用私有函数/类型 `isTransientRunCode`、`transientRunError`、`registry.activeCount`；`brokerCount`（仅测试1处）改为测试直接查状态或内联；`withExtraEnv`（仅测试1处）在测试中直接设置结构体字段 | ~30 行 | 低 | **apply** |
| GCA-02 | P2 | `acp/profile_codex.go:349-378` (`toolOutput`) | `toolOutput` 返回 `(string, bool)`，5 条返回路径的 `failed` **恒为 `false`**，死返回值污染调用点。改为只返回 `string`，`defaultToolView` 中 `IsError: false` | ~15 行 | 低 | **apply** |
| GCA-03 | P2 | `acp/profile_codex.go:566-600` (`mcpTableKey`/`tomlKey`/`sortedKeys`) | `mcpTableKey` 与 `tomlKey` 实现逐字相同，合并为单一 `tomlKey`（内联 `isBareTOMLKey`）；12 行手写插入排序 `sortedKeys` 替换为 Go 1.25 标准库 `slices.Sorted(maps.Keys(m))` | ~25 行 | 低 | **apply** |
| GCA-04 | P1 | `cloudagent/question.go:91-155` & `confirmation.go` | `AwaitQuestion` 内 4 处重复构造 `EventTypeQuestionResolved` 事件（~50 行重复），抽局部辅助 `emitResolved(resolved bool, answer, msg string)`；提取 `question.go` 与 `confirmation.go` 共用的 `resolveTimeout` / `prepareWaiter` / 事件触发骨架 | ~75 行 | 低 | **apply** |
| GCA-05 | P1 | `group/engine_exec.go:60-181` (`step`) | `step`（122 行）中 5 次重复写 `e.failTurn(ctx, *turn, "turn_store_failed", err); b.finish(EndFailed); return true`；同时合并 `step`/`replan`/`runOne` 中的存储失败收口路径，抽内聚私有 helper `abortTurnOnError` 并用早期返回压平 4 层嵌套 | ~65 行 | 中（需跑 `-race ./group/...`） | **apply** |
| GCA-06 | P1 | `acp/runner.go`（986 行）& `cloudagent/runtime.go`（850 行） | 1) `StartRun`（148 行）拆分为 `setupRunClock` / `buildQuestionHandler` / `buildExecutorInput` / `buildOutcome`，消除闭包装配噪音；2) `acp.Runner.Start` / `openSession`（93 行） / `Prompt`（100 行）拆出 `prepareCapabilities` / `reportHandshakeFailure`；3) `acp.envValue` 与 `cli.envGet` 合并为 `agentcore.EnvValue`；4) `acp.diffBlocks` 与 `cloudagent.diffBlocks` 收敛至 `acp` 或共享转换 | ~120 行 | 中 | **apply** |
| GCA-07 | P1 | `plan/store.go`（490 行）、`plan/tool.go`（482 行）、`cli/group_store.go`（366 行） | 1) `cli/group_store.go:92-119` 与 `plan/store.go:194-217` 重复的「写临时文件 + Chmod 0600 + Rename 原子写」及 `cli/config.go`、`cli/group_config.go:116-131` 重复的 JSON 写盘逻辑，统一抽为 `agentcore.WriteFileAtomic` / `cli.writeJSONFile`；2) `plan/store.go` 中 `MemoryStore` / `FileStore` 的重复 `Append*` 逻辑合并（`appendFindingsLocked` 单行转发内联）；3) `plan/tool.go` 工具调用失败信封与 `Spec()` 样板收敛 | ~140 行 | 中 | **apply** |
| GCA-08 | P2 | `cli/group_config.go:74-89`、`cli/session.go:229,258-270`、`cli/repl.go:250,269`、`cli/command.go` | 清理 `groupsDir`/`groupPath`/`groupStatePath`/`groupPlanDir` 与 `Session.Append*` 等仅转发 1 行的私有/单用包装；合并 `repl.go` 重复 `ListSessions` 分支；`command.go` 参数解析表驱动简化 | ~90 行 | 低 | **apply** |
| GCA-09 | P2 | `group/engine.go:257-265`、`group/state.go:65-85`、`cloudagent/runclock.go:107-112`、`cloudagent/types.go:68-75` | 内联纯内部单行透传（`enterWait`/`exitWait`、`withRunContext`/`WithRunContext` 重复、`CanTurnTransition` 等包内单一调用薄包装）；`cloudagent` 保留导出 API 签名不变 | ~35 行 | 低 | **apply** |
| **GCA-Apply 小计** | — | — | **纯等价重构与死代码清理合计（不改公共契约与功能；同步降维 `RetryTask` CYC=31、`step`/`replan` CYC=27、`Normalize` CYC=24、`StartRun` CYC=21）** | **~630 行（-5.4%）** | — | — |
| GCA-P01 | P1 | `gocloudagent/cli/group_*.go` + `cli/chatclient.go`（或整个 `gocloudagent/cli`） | **T2 边界决策**：`gocloudagent` 刚完成向 `codex-acp` 迁移，生产码极紧凑，纯等价改写上限约 -5% ~ -6%。要达成 **-20%（-2,343 行）**，最大杠杆在 `cli/`（共 3,139 行，占模块 26.8%，根模块仅 `cli_entry.go` 1 处引用，服务镜像不含 CLI）：**方案 A**：裁剪本地 `cli group` 与内置直连 `chatclient`（`group_cmd/config/runner/store` + `chatclient` = **-1,234 行**，+ Apply ≈ **-1,830 行 / -15.6%**）；**方案 B**：将整个 `gocloudagent/cli` 独立剥离或仅保留最小单轮入口（**-3,139 行**，总削减直接达 **-31.9%**，超额完成 -20%） | -1,234 ~ -3,139 行 | 高（需更新 CLI specs 与文档） | **propose** |
| GCA-P02 | P2 | `gocloudagent/acp/profile.go`（191 行）+ `profile_codex.go` 适配层 | `Profile` 接口仅有一个生产实现 `codexProfile`，且 `cloudagent.RunPreparation` 已硬耦合 Codex 字段（`CodexHome`/`SandboxMode`）。若短期不再接入第二家 ACP 内核，可扁平化去除接口间接层与 `toSDKMeta`/`ToolCallUpdate` 中间映射 | ~180–240 行 | 中（改变 `acp` 包导出接口） | **propose** |
| GCA-P03 | P3 | `acp/conn.go:48` `ErrQueueOverflow`、`cloudagent/runtime.go:58` `ErrACPDisabled` & `:374` `ActiveAgents`、`mcp/limits.go` 10 个零引用常量、`mcp.ConnectStdio`、`mcp.IsMCPToolID`、`mcp.GuardDialContext`、`plan.PlanSchemaJSON`、`acp.StopRefusal`、`group.EventQuestionResolved` | 清理全部 16 个零生产引用导出符号（部分被测试引用、部分为预留错误码/常量）。需产品/维护者逐个确认是否属保留扩展契约（如 `mcp/limits.go` 错误码清单） | ~90–130 行 | 中（改导出符号面） | **propose** |
| GCA-SKIP | — | `agentcore/toolcall.go`、`agentcore/callgate.go`、`group/state.go`、`acp/conn.go` (`WithAttrs`/`WithGroup`) | `toolcall.go` 供 `plan.Planner` 与 `llmhttp` 文本工具回退使用；`callgate.go` 供 `agentbridge` 使用；`WithAttrs`/`WithGroup` 实现 `slog.Handler` 接口；`group/state.go` 为唯一状态机权威。全部保留 | 0 | — | **skip** |

### 1.3 `gocloudagent` 结论汇总

- **Apply 可直接落地**：**~595 行（-5.1%）**，零契约变化、零外部影响。
- **达到 `-20%`（-2,343 行）路径**：必须配合 `GCA-P01`（裁剪 `cli/group_*` 或独立剥离 `cli/`）+ `GCA-P02`（扁平化单实现 `acp.Profile`）+ `GCA-P03`（清理未引用导出常量/方法），组合后可实现 **-2,100 ~ -3,900 行（-18% ~ -33%）**。

---

## 第 2 域：`internal/` 分析

### 2.1 基线与样板分布实测

- **规模**：383 个生产 Go 文件，82,452 总行（注释 12,939 / 空行 5,979 / **代码 63,534 行**），-20% 目标需削减 **12,707 代码行**。
- **主要权重包**：`systemdb`（7,614 行）、`api/datahttp`（6,950 行）、`sbcli`（3,495 行）、`agentrun`（3,472 行）、`app`（3,457 行）、`auth`（3,081 行）、`api`（3,063 行）、`agentbridge`（2,816 行）、`api/sandboxhttp`（2,812 行）、`config`（2,651 行）、`api/agenthttp`（2,641 行）、`catalog`（1,954 行）、`api/llmhttp`（1,594 行）、`collection/query`（1,351 行）。
- **样板实测频次（2026-12-19）**：`WriteError` 837 处、`sql.ErrNoRows` 124 处（`catalog/sql_repository.go` 16 处居首）、`s.conn()` 65 处（`systemdb` 各实体仓储）、`rows.Scan`/`row.Scan` 58 处、`c.Bind` 49 处、`httpkit.RequireProject` 29 处。

### 2.2 候选清单

| ID | P | 位置 | 现状问题 → 优化方案 | 预估净减 | 风险 | 分类 |
| --- | --- | --- | --- | ---: | --- | --- |
| INT-01 | P1 | `api/datahttp/data_handler.go:813-896` | `loadDocument` 与 `loadDocumentForWrite` 零生产引用（死代码）；`loadDocumentWithDB`（36 行）与 `loadDocumentWithMode`（36 行）逐字完全重复。删除死方法，统一调用 `loadDocumentWithMode(c, mode)` | ~50 行 | 低 | **apply** |
| INT-02 | P1 | `api/datahttp/collection_aggregate.go:141-193` & `schema_aggregate.go:65-110` | 两文件逐字复制 50 行聚合执行、扫描上限检查、`FoldSeries`、`SerializeRows`、`aggregateTotal` 与响应组装。抽包内共享 `runAggregateQuery(...)` | ~60 行 | 低 | **apply** |
| INT-03 | P1 | `agentbridge/access_llm.go:55-84` & `api/httpkit/audit.go:283-313` | 两处逐字复制 `providers.Message` / `providers.Tool` 组装（仅差 `ToolChoice`）。在 `llmgateway` 或共享参数结构中统一 `BuildMessages` / `BuildTools` 构造，消除 `oai_dto.go` 重复映射 | ~90 行 | 低 | **apply** |
| INT-04 | P1 | `systemdb/{agent_tags,agent_runs,traces,agent_collab,cron_jobs,agents,sandboxes,metrics,logs,gofuncs,mcp_servers,llm,oauth2_repo,datasource_repo}.go` | 65 处 `s.conn()` 与 58 处手写扫描、游标分页、`agent_runs.go` 两份相同过滤条件拼装、`agent_collab/agent_tags` 重复 `IN (?,...)` 占位符生成。全面收敛至 `systemdb/query.go` 的 `queryOne` / `queryList` / `onConn` / `execAffectOne` / `execTx` / `mapNoRows` + 新增通用 `listCursor` 与 `sqlInClause` | ~1,800–2,400 行 | 中（需全跑 `systemdb` 单测与写提交属性测试） | **apply** |
| INT-05 | P1 | `config/{yaml,env,redact,defaults}.go`（1,318 行） | `applyEnv`、`applyYAML`、`Redacted` 手写 200+ 字段映射。保留全部配置键名、env 覆盖优先顺序、密钥拒落 YAML 校验与 `Redacted()` map 输出契约，改用 struct-tag（`env:"..." redact:"..."`）驱动的通用遍历器替换手写按字段赋值 | ~700–1,000 行 | 中（`config_contract_test.go` 锁死） | **apply** |
| INT-06 | P1 | `api/datahttp/kv_cmd_*.go`（6 文件 ~1,160 行）、`data_handler.go`（904 行）、`collection_transfer.go`（578 行）、`sql_handler.go`（399 行） | 1) `kv_cmd_*` 40+ 个命令手写重复参数校验 + `tx.Key().Get` 骨架，抽泛型/工厂构造器表驱动化（−450~−650 行）；2) `data_handler.go` 抽出 `withCollectionLease` 统一 6 处相同的鉴权/拿库/schema/dialect 前置（−180 行）；3) `sql_handler.go` `Query`/`Execute`/`Batch` 统一 `withSQLSession`（−80 行）；4) `collection_transfer.go` Import/Export 扫描统一（−120 行） | ~850–1,050 行 | 中 | **apply** |
| INT-07 | P1 | `catalog/{sql_repository,personal_projects}.go`（844 行） | `sql_repository.go` 16 处 + `personal_projects.go` 4 处 `sql.ErrNoRows` 与 `rows.Scan` 样板。引入包内私有 `queryOne` / `queryList` / `execAffectOne` / `mapNotFound` 收口 | ~300–400 行 | 中 | **apply** |
| INT-08 | P1 | `collection/query/{access_expr,filter}.go`（~700 行） | `accessExprParser` 与 `filterParser` 重复两套词法扫描与 `parseOr`/`parseAnd`/`parseTerm` 递归下降解析器。抽取通用布尔 AST/SQL 解析骨架，以操作/绑定策略参数化 | ~250–350 行 | 中（需过行级表达式与过滤单测） | **apply** |
| INT-09 | P1 | `api/httpkit` + `api/{iamhttp,functionhttp,sandboxhttp,agenthttp,filehttp,opshttp}` | AST 克隆实证：`iamhttp/api_keys_handler`（Create/List/Delete 三连守卫）、`iamhttp/users_handler`（Patch/Delete）、`functionhttp/gofunction_handler`（Patch/CreateVersion）、`e2b_envd_watch`（FsWatchDir/FsCreateWatcher）、`sandbox_snapshot_handler`（Fork/SnapshotFork）、`database_handler`（Get/Delete）与 49 处 `c.Bind` + 29 处 `RequireProject`。在 `httpkit` 补 `BindJSON` / `RequireAuthProject` 并收口各子包前置样板 | ~480–680 行 | 低–中 | **apply** |
| INT-10 | P1 | `api/llmhttp/{oai_responses,oai_dto}.go`（1,234 行） | 梳理 OpenAI Chat 与 Responses 之间的 DTO 转换、流式分片包装与公共校验逻辑，去除无用的 `oai_responses.go:91` `toLLMRequest` 并合并流式事件发射器 | ~250–380 行 | 中（`oai_dto_test.go` 锁路由与错误形状） | **apply** |
| INT-11 | P2 | `agentrun/{run,group_store}.go`、`sandbox/{manager,manager_exec,proc}.go`、`auth/{user_repository,oauth2}.go`、`app/{app,reset,doctor}.go`、`collection/fieldtypes.go` | 1) 拆解高圈复杂度热点：`ValidateField`（CYC=50）、`ValidateSchema`（CYC=41）、`StartDirectRun`（CYC=34, 141 行）；2) `auth/oauth2.go` `Exchange`/`UserInfo` 合并重复 HTTP+JSON 读取；3) `sandbox` 合并 4 处 `withLock + m.Get` 为 `withSandbox`；4) `auth/user_repository` 抽出 `scanStrings`；5) `app/doctor.go`（CYC=29）检查项表驱动化 | ~420–580 行 | 中（需跑 `-race` 与架构门禁） | **apply** |
| INT-12 | P2 | `sbcli/{commands_*,dev_workspace,dev_replay*}.go`（3,495 行） | 1) 折叠 `commands_{backup,collection,object,sandbox}.go` 中大量 3 行单句转发函数为命令元数据表；2) 合并 `sbcli/collection_transfer.go` `cmdDocumentImport`/`Export` 克隆与 `dev_workspace`/`dev_replay` 重复校验；3) 删除 `devSplitSQL`/`devMaskSQL` 单行包装 | ~450–700 行 | 中（须保持 `dev/*/expect.json` 与 `sbdev.py` 逐字一致） | **apply** |
| INT-13 | P2 | 类型精确死符号/字段与恒定返回值清理 | 清理实锤零引用：`agentbridge/mcptool.go` (`MCPToolSet.{Names,Remove}`)、`agentbridge/runtime_provider.go:150` (`mcpServers` 恒 `nil` error 返回值)、`api/httpkit/sse.go:91` (`*SSEWriter.write`)、`auth/user.go:164` (`*UserService.WithClock`)、`audit/service.go:94-95` (`Query.{Kind,Since}` 未读字段)、`objectstore/client.go:78` (`PutOptions.IfNotMatch`)、`testutil/proptest` (`CheckWithShrink`)、`systemdb.runSourceManual` 及无价值单行转发（保留 `projectHost` 反射绑定与 `collabGroupStore` 接口实现） | ~180–240 行 | 低 | **apply** |
| **INT-Apply 小计** | — | — | **等价死代码清理、AST Type-2 去重与表驱动收口合计** | **~5,800–7,900 行（-9.1% ~ -12.4%）** | — | — |
| INT-P01 | P1 | `internal/sbcli/dev_*.go`（1,628 行）或整个 `internal/sbcli`（3,495 行） | **T2 边界决策**：`simplebase dev` 与 `skills/simplebase/scripts/sbdev.py` 维护两套完全一致的校验与重放逻辑（1,628 行）；若统一收口到 `sbdev.py` 或将 `sbcli` 整体拆出服务端核心包，可大幅瘦身 | -1,628 ~ -3,495 行 | 高（影响 CLI 用户面与 `dev-experience` spec） | **propose** |
| INT-P02 | P1 | `internal/api/sandboxhttp/e2b_*.go` + `internal/e2bproto`（~1,800 行） | **T2 边界决策**：评估 E2B 协议兼容面（`e2b_envd_*`/`e2b_process_*`/`e2b_terminal`/`e2bproto`）是否仍作为核心内置入口，或拆为可选适配器/移除 | ~-1,800 行 | 高（影响 `sandbox` E2B spec） | **propose** |
| INT-P03 | P2 | `internal/api/mcp_builtin*.go` / `mcp_dispatch.go` / `mcp_handler.go`（~950 行）或 `llmhttp/oai_responses.go`（754 行） | **T2/T3 边界决策**：评估内置 HTTP MCP 桥（仅经 `subRequest` 转调路由）或 OpenAI `Responses` 协议兼容出口的取舍 | -950 ~ -1,700 行 | 高（影响 `agent-collaboration`/`llm-gateway` spec） | **propose** |
| INT-P04 | P3 | 零生产引用导出符号与仅测试方法（`datasource` 5 处、`e2bproto` 7 处、`collection/access_expr` 3 处、`objectstore` 4 处、`systemdb` 仅测试 10 处、`agentbridge/errors.go` 6 处） | 逐一核对非协议保留清单的零生产引用导出符号，将仅测试方法内联进测试或删除死导出（保留 `TurnStatus*` / `Status*` / `VectorSearchRoutePath` 等协议常量） | ~350–450 行 | 中（改导出符号面） | **propose** |
| INT-SKIP | — | `agentrun/group_{store,engine,runner}.go`、`observability/zaplog.go`、`api` 25 个顶层文件结构 | `group_store`/`group_engine` 是 `gocloudagent/group` 接口的宿主实现，绝非死代码；`api` 25 个顶层文件受 `TestKernelResidueFiles` 锁定，不拆删文件；`oai_dto` 的 `/v1/.../v1/...` 路由与 `writeOAIError` 属冻结契约 | 0 | — | **skip** |

### 2.3 `internal` 结论汇总

- **Apply 可直接落地**：**~5,620–7,660 行（-8.8% ~ -12.1%）**，以 `systemdb` 泛型仓储收敛、`config` struct-tag 表驱动化、`datahttp`（KV 命令表 / `loadDocumentWithMode` / `aggregate` 合并）与 `catalog` / `collection/query` 去重为主力。
- **达到 `-20%`（-12,707 行）路径**：`Apply`（~6,600 行）+ `INT-P01`（`sbcli/dev_*` 或 `sbcli`，-1,628~-3,495 行）+ `INT-P02`（E2B 兼容层，-1,800 行）+ `INT-P03/P04`（-1,300~-2,150 行），总计可达 **-11,300 ~ -14,500 行（-17.8% ~ -22.8%）**。

---

## 第 3 域：`godatabase/` 分析

### 3.1 基线与子包分布

- **规模**：74 个生产 Go 文件，14,597 总行（注释 3,202 / 空行 1,093 / **代码 10,302 行**），-20% 目标需削减 **2,060 代码行**。
- **子包分布**：`ducklake`（2,896 行）、`kv`（2,016 行）、`filedb`（1,242 行）、`cmd`（660 行）、根包（605 行）、`registry`（585 行）、`sqlguard`（431 行）、`cache`（420 行）、`lease`（391 行）、`blob`（345 行）、`internal/testutil`（495 行，含 `proptest` 277 行）。
- **协同说明**：本轮纳入与更新 `add-godatabase-runtime-refactor` 的结构候选，补充基于最新源码实测的死代码与可量化去重。

### 3.2 候选清单

| ID | P | 位置 | 现状问题 → 优化方案 | 预估净减 | 风险 | 分类 |
| --- | --- | --- | --- | ---: | --- | --- |
| GDB-01 | P2 | `ducklake/syncer_schedule.go:76` (`IsSplitBrain`)、`ducklake/gated_conn.go:160,224,247`、`serialize.go:131` (`decodeJSON`)、`lease/lease.go:217` (`Lease.ProjectID`)、`ducklake/instance_format.go:367,372` | 1) 清理死方法 `IsSplitBrain`（保留 `splitIDs` 去重）、未读字段 `Lease.ProjectID`；2) 消除 `gatedConn.acquire` 与 `decodeJSON` 恒 `nil` error 返回值；3) 内联 `deprecatedStmtExec`/`deprecatedStmtQuery`；4) 合并 `mismatchErr`/`unknownErr`；5) 清理根目录遗留编译产物 `godb`/`godb-cli`/`main` | ~55 行 | 低 | **apply** |
| GDB-02 | P1 | `filedb/remote*.go`（711+ 行）& `ducklake/{syncer_schedule,syncer_capture,syncer_publish,syncer_prune,local_state,manifest}.go`（~1,300+ 行） | 两套同步器各自实现同构的 `localState` 读写与原子保存、`randomWriterEpoch`/`SetWriterEpoch`/`CloseNoFlush`/`HasLostLease` 单写纪元与失租状态机、`PutIfAbsent` 条件写链、定期同步循环与保留窗口裁剪。在 `godatabase/internal/syncx` 抽出共享状态机与 Manifest/LocalState 辅助（锁域不合并、各自快照捕获逻辑保留、S3 磁盘 JSON 契约零变更） | ~550–750 行 | 中–高（须跑 `TestLeaseFencing`、`c4_syncer_*` 与 `keys.golden`） | **apply** |
| GDB-03 | P1 | `kv/{core,key,string,hash,list,set,zset,scan}.go`（2,016 行） | 1) 各仓库重复的 `getMetaOf` + `QueryRowContext` + `sql.ErrNoRows → ErrNotFound` 收敛为通用 `queryScalar[T]` / `execCheckAffected`；2) `list.go` / `zset.go` / `hash.go` / `set.go` 重复的成员清理与 `writeCollectionMeta` 后置；3) `PushBack`/`PushFront`、`PopBack`/`PopFront`、`UnionStore`/`InterStore`/`DiffStore` 保留导出方法签名，内部共用单一参数化核心；4) `scan.go` 游标与模式匹配合并 | ~350–450 行 | 中（`kv` 属性测试与根模块 `datahttp` 锁定） | **apply** |
| GDB-04 | P1 | `ducklake/{inspect,factory,local_catalog,instance_format}.go` | 1) `inspect.go:154-190` 重复两遍动态列 `rows.Next() + make([]any, len(cols))` 扫描，抽出共享 `scanRowsToMaps`（−40 行）；2) 拆解 `factory.Open`（155 行）、`EnsureLocalCatalog`（102 行）、`EnsureInstanceFormat`（91 行）中的重复路径构造与连接校验；3) 合并 `local_state.go` / `factory.go` 单用 3 行透传包装（`layoutFor`、`filepathToSlash`、`localStatePath`） | ~160–240 行 | 中 | **apply** |
| GDB-05 | P2 | `cache/evict.go`（420 行）、`registry/{registry,handle}.go`（585 行）、`lease/lease.go`（391 行） | 合并 `cache/evict.go` 中 `evict`（69 行）与 `collectEvictionCandidates`（60 行）的重复目录遍历与 stat 逻辑；简化 `registry/handle.go` 与 `lease.go` 中冗余单行内部包装 | ~80–130 行 | 低–中 | **apply** |
| **GDB-Apply 小计** | — | — | **纯等价重构与共享状态机收敛合计（同期降维 `SerializeValue` CYC=37、`EnsureLocalCatalog` CYC=31、`Flush` CYC=29、`Open` CYC=27、`EnsureInstanceFormat` CYC=26）** | **~1,220–1,650 行（-11.8% ~ -16.0%）** | — | — |
| GDB-P01 | P1 | `godatabase/cmd/`（4 文件，660 行：`godb-cli.go`、`godb-ops.go`、`cli_env.go`、`cli_output.go`） | **T2 边界决策**：`godb` 本地运维 CLI 与根模块、服务端运行完全解耦零引用，若外移至独立工具仓或移除，直接削减 660 代码行，使模块总削减一步突破 20% | -660 行（-6.4%） | 中（影响独立 `godb` 工具使用） | **propose** |
| GDB-P02 | P2 | 零生产引用导出符号：`ducklake.{ListSnapshots,ListTableFiles,DurabilitySyncedS3}`、`dialect.{InternalTablePrefix,DateBucketUnits}`、`registry.Handle.ActiveCount`、`singleflight.InFlight`、`kv.EnsureSchema` | 清理或内部化仅测试/零引用的导出常量与诊断函数（如 `ListSnapshots`/`ListTableFiles` 仅在 `ducklake/*_test.go` 调用，可迁入 `ducklake/inspect_test.go` 测试辅助；`DurabilitySyncedS3`/`InternalTablePrefix` 为死常量） | ~120–180 行 | 中（改导出符号面） | **propose** |
| GDB-P03 | P3 | `godatabase/internal/testutil/`（`recording.go` 未用观测方法 `Lag`/`CatalogBytes`/`LastOutcome` 等） | 清理仅少数测试用或冗余的测试记录器方法与辅助 | ~40–60 行 | 低 | **propose** |
| GDB-SKIP | — | `ducklake/gated_conn.go:90` (`Begin`)、`sqlguard/`、`blob/keys.go`、`godatabase/internal/testutil/proptest` | `gatedConn.Begin` 为满足 `database/sql/driver.Conn` 接口必需；`sqlguard/` 守卫差异未证明可安全合并，且属安全边界；`blob/keys.go` 受 `keys.golden` 锁死；`proptest` 为属性测试底座 | 0 | — | **skip** |

### 3.3 `godatabase` 结论汇总

- **Apply 可直接落地**：**~1,175–1,605 行（-11.4% ~ -15.6%）**，主力是 `internal/syncx` 合并 `filedb`/`ducklake` 同构同步骨架与 `kv` 五类型共有查询/写入核心。
- **达到 `-20%`（-2,060 行）路径**：`Apply`（~1,390 行）+ `GDB-P01`（`godatabase/cmd` 外移/移除，-660 行）+ `GDB-P02/03`（导出/仅测符号清理，~-180 行）= **~2,230 行（-21.6%）**。

---

## 第 4 域：`ui/` 分析

### 4.1 基线与分布实测

- **规模**：`ui/src/` 共 436 个 TS/Vue 文件，54,462 总行（注释 3,192 / 空行 3,838 / **代码 47,432 行**），-20% 目标需削减 **9,486 代码行**。
- **子目录代码行分布**：`components/` 22,018 行（311 文件，其中 `agent/` 4,275、`databases/` 3,881、`ui/` 基础库 3,795、`settings/` 1,589、`(root)` 1,553、`bi/` 1,274、`cronjob/` 1,049）、`pages/` 6,059 行（19 文件）、`services/` 5,737 行（17 文件，含 `types/` 2,404、`converters/` 1,350+、`http-api/` 1,170+）、`locales/` 5,684 行（4 文件）、`composables/` 5,073 行（38 文件）、`utils/` 1,968 行（22 文件）、`test/` 1,582 行。
- **基线门禁**：`cd ui && yarn typecheck` 0 错误；`i18n.test.ts`、`modal-input-layout.test.ts` 与 vitest 90% coverage 阈值均按 `ui/AGENTS.md` 锁定。

### 4.2 候选清单

| ID | P | 位置 | 现状问题 → 优化方案 | 预估净减 | 风险 | 分类 |
| --- | --- | --- | --- | ---: | --- | --- |
| UI-01 | P1 | `components/ui/avatar/`（115 行）+ 14 个零引用 `components/ui/**` 子组件 | 全局实测 `avatar/` 整个目录与 `AlertDialogMedia`、`AlertAction`、`Combobox{ItemIndicator,Separator,Trigger}`、`Command{Separator,Shortcut}`、`InputGroup{Text,Textarea}`、`Select{Label,Separator}` 等在 `ui/src` 与 `ui/tests` 均为 **0 引用**。符合 `ui/AGENTS.md` 规则（删除前确认零引用），予以清理 | ~420–480 行 | 低（`components/ui` 不计入覆盖率但计入 `loc.sh`） | **apply** |
| UI-02 | P2 | 死 i18n 键（127 个）+ 死 SFC Props/Emits（9+1 个）+ 零引用 TS 导出（`LlmMessage`, `LlmTokenUsage`, `DEFAULT_FRAMEWORK`, `ToolDiff`, `toolParentId`, `tourById`, `BiStaleError`, `biQueue`, `BiQueryState`, `describeCategories`, `DrillState`, `BiTable`, `BuildInput`, `useCronJobForm` 未用导出） | 编译器级实锤死资产清理：1) 删除全仓 0 引用且非动态前缀的 **127 个死 i18n Key**（如 `common.{loadingMore,search,filter,add,start,stop,...}`、`pages.models.codex*`、`pages.agentDetail.manualSplit`、`components.agentRun.protocolMismatch*` 等，`zh-CN.ts` + `en-US.ts` 双树同步删 **~260 行**）；2) 删除 **9 个从未被父组件传参的死 Prop**（`BrandLogo.markOnly`、`SbErrorState.retryText`、`SbListCard.headerAttrs`、`SbTabsPanel.contentMaxHeight`、`TrendChart.hideControls`、`AgentQuestionCard.submitting`、`AgentToolCard.depth`、`AgentMcpToolTree.{selected,readonly}`）及 **1 个死 Emit**（`NavMenu.navigate`）；3) 删除零引用 TS 导出 | ~520–620 行 | 低（`i18n.test.ts` + `typecheck` 保护） | **apply** |
| UI-03 | P1 | `services/converters/{platform,agent,data}.ts`（1,350+ 行）、`services/http-api/{platform,agent,data}.ts`（1,170+ 行）、`services/agent-stream.ts:91-125` | 1) `converters/` 抽取通用字段转换原语（`str`, `num`, `bool`, `optStr`）替代数百行手写 `String(raw?.x ?? '')` / `Number(raw?.y ?? 0)` 与重复 `toS3*` 结构（−450~−650 行）；2) `http-api/` 抽取 `get/post/put/del` 统一解包器替代 100+ 处重复 `.then((r) => ...)` 与错误/header 样板，合并 `agent-stream.ts` 重复 POST 头构造（−350~−500 行） | ~800–1,150 行 | 中（须保持 `converters` 输出与 `api.*` 签名不变） | **apply** |
| UI-04 | P1 | `pages/AgentDetail.vue`、`pages/AgentFleet.vue`、`pages/AgentRuns.vue`、`pages/AgentWorkspace.vue`（740 行）、`components/agent/`（4,275 行）、`composables/useAgent*.ts` | 1) 抽取 `AgentLaunchModal.vue` 合并 `AgentDetail` 与 `AgentFleet` 逐字相同的「启动运行」模态框；2) `AgentCapabilityNotice` 支持直接接收 `capsState` 简化 4 页面重复 5 行 props 透传；3) 抽取共享 `AgentRunsTable.vue` 与 `sourceLabel` 合并 `AgentRunsTab`、`AgentRuns.vue`、`AgentRunRail.vue`；4) 合并 `AgentGuardrailsForm` 与 `AgentBuilderModal` 重复身份模式下拉、`StarterLaunchModal` 与 `CreateProjectModal` 重复名称校验；5) 精简 `AgentWorkspace.vue` 与 `useAgentCollaboration`/`useAgentConversation` 中重复状态归并与事件绑定 | ~1,100–1,600 行 | 中（需验证 E2E / `data-*` 测试钩子与 `coverage >= 90%`） | **apply** |
| UI-05 | P1 | `components/databases/`（3,881 行）、`pages/{Databases,DataBrowser,S3Manager,CronJobs,Logs,Sandboxes,Users,GoFunctions,FunctionTriggers}.vue` | 1) `KvHashEditor`/`KvListEditor`/`KvSetEditor`/`KvZSetEditor` 抽取共享 `KvEditorShell` 统一 `SbAsyncRegion` + 增删改操作栏与分页状态；2) 列表页收敛重复筛选工具栏、空态传参（如 `Databases.vue` 两处相同空态）与行操作按钮模板（保留 `useRowAction` 与各页特定提示语义）；3) `CollectionSchemaModal`（415 行）与 `DocumentListModal`（302 行）按表单/表格段抽共享辅助 | ~1,000–1,450 行 | 中 | **apply** |
| UI-06 | P2 | `composables/useTour.ts`（608 行）、`components/bi/`（1,274 行）、`utils/bi-*.ts`（~1,200 行）、`components/settings/StoragePanel.vue`、`components/databases/SchemaPanel.vue` | 1) `useTour.ts` 抽出 `createTourAutoStart` 工厂合并 `useConsoleTourAutoStart` 与 `usePageTourAutoStart`（−70 行）；2) `StoragePanel`/`SchemaPanel`/`AgentRuntimeCard`/`AgentFleet`/`BiWidgetEditor` 等 10+ 处重复手写 `<SelectItem>` 改为选项数组 `v-for` 渲染（−180~−260 行）；3) 精简 `bi-auto`/`bi-compat`/`bi-chart` 中冗余类型判断与重复字段遍历（−250~−400 行） | ~500–730 行 | 低–中 | **apply** |
| UI-07 | P2 | `services/types/`（2,404 行）、`pages/ApiPreview.vue`（511 行）、`components/docs/DocsArticle.vue`（382 行） | 精简 `types/*.ts` 中仅作为直通字段声明的冗余交叉类型与未用可选项；合并 `ApiPreview.vue` 代码示例/参数表单生成重复逻辑；清理 `components/platform/OAuth2ProvidersPanel.vue` 等多处重复 `toast + await load()` 包装 | ~850–1,200 行 | 中 | **apply** |
| **UI-Apply 小计** | — | — | **等价清理、去重与组件/转换层收敛合计（同步降维 `openAgentRunStream` CYC=95、`useAgentCollaboration` CYC=82、`useAgentConversation` CYC=73、`useAgentSender` CYC=63、`useThreadNavigation` CYC=52）** | **~5,200–7,250 行（-11.0% ~ -15.3%）** | — | — |
| UI-P01 | P1 | `services/types/{platform,data,agent}.ts` 中的 `*Wire` 镜像类型（估计 ~900–1,300 行） | 将仅在 `http-api` + `converters` 之间单次使用的 `*Wire` 接口直接收敛（用通用 `WireRecord` 或共享基础接口替代逐字段重复声明的 snake_case 镜像类型），保持对外导出的 camelCase 域类型与 `interface` 契约完全不变 | ~-900–1,300 行 | 中（`converters` 类型检查放宽或改用映射校验） | **propose** |
| UI-P02 | P1 | 与后端 T2/T3 联动的前端模块与 `locales/` 同步精简（E2B 沙盒扩展、低频页面入口合并、陈旧 `locales` 条目清理） | 若后端获批裁剪 E2B / Responses / 边缘能力，前端同步下线对应组件与 `zh-CN.ts`/`en-US.ts` 双树条目（`locales` 共 5,684 行，不可单独删字，必须随功能裁剪等比同步） | ~-1,800–2,500 行 | 高（需产品批准与 `i18n.test.ts` 同步） | **propose** |
| UI-P03 | P2 | `src/test/`（1,582 行）与 `composables/use*` 单用 Options 接口内部化 | 清理/合并测试桩冗余与仅测试调用的导出辅助（`fetchAgentInsights` 等如无生产路由仅保留测试所需最小 mock） | ~-300–500 行 | 低–中 | **propose** |
| UI-SKIP | — | `locales/zh-CN.ts` & `en-US.ts`（正常文案树）、`components/ui/**`（正在使用的基础组件）、`B-02 copyText` / `B-03 cellText` | `locales` 由 `i18n.test.ts` 锁定双树同构，不人为压缩或拆分；正在使用的 `components/ui/**` 视为 fork 库代码不改风格；`cellText` 空值展示语义不同不强行合并 | 0 | — | **skip** |

### 4.3 `ui` 结论汇总

- **Apply 可直接落地**：**~4,870–6,890 行（-10.3% ~ -14.5%）**，在严格保持 `typecheck` 0 错误、`coverage >= 90%`、Tailwind token、reka-ui 状态属性、`i18n` 双树一致的前提下完成。
- **达到 `-20%`（-9,486 行）路径**：`Apply`（~5,900 行）+ `UI-P01`（`*Wire` 镜像类型收敛，~-1,100 行）+ `UI-P02/03`（联动功能与 `locales` 同步精简，~-2,500 行）= **~9,500 行（-20.0%）**。

---

## 实施记录（2026-12-19）

### 批准范围

| 项 | 决策 | 状态 |
| --- | --- | --- |
| GCA-P01 | 方案 A：裁剪 `cli/group_*` + `chatclient` | 已实施 |
| GCA-P02 / GCA-P03 | 未批准 | 保持现状 |
| INT-P01 | `sbcli/dev_*` 收口到 `sbdev.py` | 已实施 |
| INT-P02（E2B 兼容层） | 未批准 | 保持现状 |
| INT-P03 / INT-P04（内置 MCP 桥、`oai_responses.go`、零引用导出） | 未批准 | 保持现状 |
| GDB-P01 | `godatabase/cmd` 外移至 `tools/godb-cli` | 已实施 |
| GDB-P02 / GDB-P03 | 零引用导出符号清理 | 已实施 |
| UI-P01 | `*Wire` 镜像类型收敛 | 已实施 |
| UI-P02 / UI-P03 | 未批准 | 保持现状 |

### 实测削减（`scripts/loc.sh` 口径：非 `_test.go` 生产文件的代码行）

| 区域 | round4 起点 | 实施后 | 净减 | 提案估算的 Apply 可减 |
| --- | ---: | ---: | ---: | ---: |
| `gocloudagent/` | 11,716 | 10,711 | -1,005 | -560 ~ -780 |
| `internal/` | 63,534 | 60,238 | -3,296 | -5,800 ~ -7,900 |
| `godatabase/` | 10,302 | 9,509 | -793 | -1,220 ~ -1,650 |
| `ui/src/` | 47,432 | 45,886 | -1,546 | -5,200 ~ -7,250 |
| **合计** | **132,984** | **126,344** | **-6,640（-5.0%）** | **-12,780 ~ -17,580** |

`godatabase` 另有 660 行生产代码外移至根模块 `tools/godb-cli/`，不再计入该域。

### 与估算的偏差（诚实记录）

1. **`systemdb` 样板收敛**：估算 -1,800~-2,400，实得 -588。剩余手写样板集中在需要保留原始写法的事务扫描、观测循环与 `awaiting_*` 只读查询，泛型助手覆盖不到。
2. **`config` 表驱动化**：估算 -700~-1,000，实得 -232（`yaml.go` -158、`redact.go` -74）。手写映射中相当一部分带语义差异（时长字符串、兼容别名、密钥存在性标记），无法用统一 tag 表达。
3. **`llmhttp` DTO 收敛**：估算 -250~-380，实得约 -7。`toLLMRequest` 核实为**非零引用**（`oai_responses_test.go:793,862` 直接调用），且 `oai_responses.go` 协议结构按约定不重构。
4. **UI-P01 `*Wire` 收敛**：估算 -900~-1,300，实得约 -140。`services/types` 中只有 11 个接口是单次使用的 snake_case 镜像，其余是真实域类型声明。
5. **UI 复杂度拆解是增行的**：`openAgentRunStream` / `useAgentCollaboration` / `useAgentConversation` 拆成 5 个新模块（+572 行）后，第一批 UI 批次**净 +16 行**。圈复杂度下降与代码行削减在本轮相互冲突，后续批次已改为以 `loc.sh` 净减为正为硬指标。

### 结论

第 4 轮的 `-20%`（-26,597 行）目标**未达成**：实际净减 **-6,640 行（-5.0%）**，主要缺口在 `internal`（仍需约 -7.2k）与 `ui`（仍需约 -8.0k）。要继续逼近目标需要新的范围决策（`internal` 的 E2B 兼容层、内置 MCP 桥 / `oai_responses.go`；`ui` 的联动裁剪与 locales 同步），而不是继续在等价重构里找空间——实测已证明等价重构的可减上限远低于提案估算：`ui` 第二批以「净减为硬指标」推进到 -971 行后，范围内 4 行以上重复块扫描已为 0、无死文件，剩余需高风险重写。

