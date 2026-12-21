# Tasks

## 0. 全局基线（实施前核对）

- [x] 0.1 记录当前工作区 `./scripts/loc.sh` 输出、全量测试基线（`gocloudagent`、`internal`、`godatabase`、`ui`）与 `scripts/comment_guard.sh` 基线（基线白名单记录于 `.session_tmps/1a9bd673-3866-4a22-a16e-06c83a415f64/guard-baseline.txt`）。

## 1. 第 1 域：`gocloudagent/`（起点 11,716 → 现 10,711 / -1,005 代码行）

### 1A. 等价清理与重构（Apply）

- [x] 1.1 [GCA-01] 删除编译器级实锤死代码：`acp/process.go` 的 `(*proc).signal`、`acp/profile.go` 的 `(*ToolCall).StartedAt`、`plan/tool.go` 的 `(*Tools).Invoke`、`acp/profile_codex.go` 的 `var _ = strconv.Itoa` 与 `strconv` import、`group/engine_state.go` 的 `isTransientRunCode`/`transientRunError`、`group/registry.go` 的 `activeCount`、`group/types.go` 的未读占位字段 `Policy.Concurrency`。
- [x] 1.2 [GCA-02/03] 清理 `acp/profile_codex.go` 与 `acp/runner.go` 恒定返回值及重复：`toolOutput` 去除永假 `bool` 返回值、`(*Runner).answerPermissionQuestion` 去除恒 `nil` 的 `*rpcError` 返回值；合并 `mcpTableKey` 与 `tomlKey`；用 `slices.Sorted(maps.Keys(m))` 替换手写 `sortedKeys`。
- [x] 1.3 [GCA-04] 合并 `cloudagent/question.go` 4 处重复的 `EventTypeQuestionResolved` 事件构造，并与 `confirmation.go` 提取共用 `resolveTimeout`。
- [x] 1.4 [GCA-05] 收敛 `group/engine_exec.go` `step` 内 5 处重复的 `turn_store_failed` 错误收口为内聚 `failStore` 并跑 `go test -race ./group/...`。
- [x] 1.5 [GCA-06] 拆解 `cloudagent/runtime.go` `StartRun` 为 `questionHandler` 与 `resolveRunError`；合并 `acp.envValue` 与 `cli.envGet` 到 `agentcore.EnvValue`。
- [x] 1.6 [GCA-07/08/09] 抽取 `agentcore.WriteFileAtomic` 与 `cli.writeJSONFile` 替换重复写盘骨架；内联 `plan/store.go` `appendFindingsLocked` 与收敛 `cli/group_config.go` 路径中转。
- [x] 1.7 验证：`cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race ./...` 全绿；根模块 `go test -race ./internal/agentrun/ ./internal/agentbridge/` 全绿。

### 1B. 需批准的结构/范围决策项（Propose）

- [x] 1.8 [GCA-P01 — 已批准方案 A 并实施] 删除本地群模式与内置直连 chat client：`cli/group_cmd.go`、`group_config.go`、`group_runner.go`、`group_store.go`、`chatclient.go` 及专属测试，同步清理 `command.go` 注册、帮助文案与 `gocloudagent/README.md`。`cli/*.go` 5025 → 3426（-1,599；生产非测试 -1,203 / -36%）。单轮 CLI 行为、退出码与配置键名不变。
- [ ] 1.9 [GCA-P02 — 未批准] 扁平化单实现 `acp.Profile` 接口（8 方法仅 `codexProfile` 1 实现，~-200 行）。
- [ ] 1.10 [GCA-P03 — 未批准] 清理 `mcp/limits.go` 零引用常量、`cloudagent.ErrACPDisabled`、`Runtime.ActiveAgents`、`acp.ErrQueueOverflow`、`mcp.ConnectStdio`、`mcp.IsMCPToolID`、`mcp.GuardDialContext`、`plan.PlanSchemaJSON`、`acp.StopRefusal`、`group.EventQuestionResolved`（~-100 行）。

## 2. 第 2 域：`internal/`（起点 63,534 → 现 60,231 / -3,303 代码行）

### 2A. 等价清理与重构（Apply）

- [x] 2.1 [INT-01/02/13] 清理实锤死代码与局部复制：`data_handler.go` 的 `loadDocument`/`loadDocumentForWrite` 与 `loadDocumentWithDB`/`loadDocumentWithMode` 合并；`collection_aggregate.go` 与 `schema_aggregate.go` 合并为 `executeAggregateQuery`；删除 `agentbridge/mcptool.go` `MCPToolSet.{Names,Remove}`、`api/httpkit/sse.go` `(*SSEWriter).write`、`auth/user.go` `(*UserService).WithClock`、`objectstore/client.go` `PutOptions.IfNotMatch`、`systemdb.runSourceManual`；去除 `agentbridge/runtime_provider.go` `mcpServers` 恒 `nil` error 返回值。
- [x] 2.2 [INT-03] 合并 `agentbridge/access_llm.go` 与 `httpkit/audit.go` 重复的 `providers.Message`/`Tool` 请求组装至 `llmgateway.{BuildProviderMessage,BuildProviderTool}`。
- [x] 2.3 [INT-04 — 已完成] `systemdb/query.go` 新增 `queryIndexMap` 收敛 `agent_collab`/`agent_events`/`agent_tags` 的 `IN (?,...)` 批量扫描，合并 `agent_runs.go` 双重过滤为 `agentRunFilterWhere`；第二批补 `queryOneDB`/`queryListDB`/`queryScalarDB`/`execRowsDB`/`execAffectOneDB`/`Store.exec`/`execAffectRows`/`cursorRowExists`/`observeList`/`sqlPlaceholders`/`insertBatch`/`insertTuples`，把剩余 20+ 实体仓储与 3 个独立仓储的手写 `s.conn()` + `Scan` 全部迁移（生产 9914 → 9326 / -588）。nil Store 契约、`sql.ErrNoRows` 透传与 `notifyWrite` 次数保持不变。
- [x] 2.4 [INT-05 — 已完成] `internal/config/env.go` 收敛为声明式 `envBinding` 表驱动；`yaml.go`（730 → 572）改为按 `yaml`/`secret` tag 的反射通用映射，`redact.go`（193 → 119）改为 `redact` tag 驱动反射遍历。全部 YAML 键名、env 覆盖顺序、密钥拒落 YAML 校验与 `Redacted()` 输出契约不变，`config_contract_test.go` 等未改断言。
- [x] 2.5 [INT-06 — 已完成] `kv_cmd_{string,hash,set,list,zset}.go` 用 `kvKey1Spec`/`kvKey2Spec`/`kvKeyTailSpec`/`kvKeyLenSpec`/`kvBytesReply`/`kvOptBytesReply` 重构；`sql_handler.go` 抽出 `startSQLSession` 与 `acquireSemLease`；`database_handler.go` 抽出 `requireDatabaseRequest`。
- [x] 2.6 [INT-07/08 — 已完成] `catalog/sql_repository.go` 引入 `catalogQueryList` 收敛列表扫描；`collection/query/{access_expr,filter}.go` 抽出共享 `tokenStream` 与 `jsonExtractFieldSQL` 合并两套重复布尔递归下降解析器。
- [x] 2.7 [INT-09/11 — 已完成] 合并 `iamhttp/api_keys_handler.go` 三连守卫（`requireScope`）、`functionhttp/gofunction_handler.go` 三连查函（`getFuncOrNotFound`）、`sandbox_snapshot_handler.go` 双重 `prepareFork`、`auth/oauth2.go` 双重 HTTP JSON（`doJSON`）、`sandbox/manager_exec.go` 4 处 `withActiveSandbox` 及拆解 `agentrun/run.go` `StartDirectRun`（`prepareDirectRun`）。
- [x] 2.8 [INT-10 — 已完成] `api/llmhttp` 合并 SSE 帧发射器、SSE 响应头、流式分发包、usage 汇总与 JSON 存在性判断（`oai_responses.go` 912 → 869，`llm_handler.go` -31，`oai_dto.go` +67）。`toLLMRequest` 经核实**非零引用**（`oai_responses_test.go:793,862`），保留。路由、`writeOAIError` 信封与流式收尾帧不变。
- [x] 2.9 [INT-12 — 已完成] `sbcli/commands_*.go` 折叠为命令元数据表：`commands.go` 新增 `noArgsResult`/`itemsResult` 承接 backup/function/cron/project/apikey/settings/quota/sandbox/site/document 共 17 个转发函数，`commands_backup.go` 并入；`collection_transfer.go` 用 `parseDocumentTransfer` 合并 import/export 的 flag 解析。命令名、flag、usage 文案、输出 JSON 与只读判定不变。
- [x] 2.10 验证（已改动域）：`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、`TestArchitectureGate`、`TestKernelResidueFiles`、所有改动子包单测与 `comment_guard.sh` 全绿。

### 2B. 需批准的结构/范围决策项（Propose）

- [x] 2.11 [INT-P01 — 已批准并实施] 删除 Go 端 `simplebase dev` 实现（`dev.go`、`dev_workspace.go`、`dev_replay.go`、`dev_replay_runtime.go`、`dev_replay_collections.go`、`dev_lock.go`、`dev_test.go` 与 `internal/sbcli/testdata/dev/**`），本地重放统一由 `skills/simplebase/scripts/sbdev.py` 承担；fixture 迁至 `skills/simplebase/scripts/testdata/dev/` 供 `test_sbdev.py` 继续逐字对账（39 项全绿）。同步改写 `scripts/examples-verify/verify.sh`、`examples/**`、`skills/simplebase/**`、`AGENTS.md` 硬性约束 11、根 `README.md`、`docs/{cli,getting-started/local-cloud-collab,blog/simplebase-open-source}.md`、`ui/src/{pages/Home.vue,components/home/HomeDemo.vue}` 与 `ui/tests/Home.test.ts`。`internal/sbcli + cmd/simplebase` 生产 Go 4178 → 2094（**-2,084**）。
  - 已知能力缺口（未擅自补写 Python）：`sbdev.py` 无 Go 端独有的 `--manifest`、`--token`/`--endpoint` 与 JSON 信封输出；仓库内脚本与样例均未使用。
- [ ] 2.12 [INT-P02 — 未批准] 剥离或移除 E2B 兼容协议层（`api/sandboxhttp/e2b_*.go` + `internal/e2bproto`，~-1,800 行）。
- [ ] 2.13 [INT-P03/04 — 未批准] 内置 HTTP MCP 桥 / `oai_responses.go` 取舍（-950~-1,700 行），以及非 `ports` 边界的冗余单实现内部接口与零生产引用导出符号清理（~-450 行）。

## 3. 第 3 域：`godatabase/`（起点 10,302 → 现 9,509 / -793 代码行，另有 660 行生产代码外移至 `tools/`）

### 3A. 等价清理与重构（Apply）

- [x] 3.1 [GDB-01] 删除 `ducklake.CatalogSyncer.IsSplitBrain`（保留 `splitIDs` 去重）；消除 `gatedConn.acquire` 与 `serialize.decodeJSON` 恒 `nil` error 返回值；内联 `gated_conn.go` 的 `deprecatedStmtExec`/`deprecatedStmtQuery`（保留 `Lease.ProjectID` 字段以兼容结构体构造；`godb`/`godb-cli`/`main` 未追踪构建物仍待用户自行清理）。
- [x] 3.2 [GDB-02] 创建内部共享包 `godatabase/internal/syncx`，统一 `filedb/remote.go` 与 `ducklake/{local_state,syncer_schedule}.go` 的 `RandomWriterEpoch`、`ReadJSONFile`、`WriteJSONAtomic` 与 `RunPeriodic`；S3 磁盘 JSON 契约与 `keys.golden` 不变。
- [x] 3.3 [GDB-03 — 已完成] `kv/core.go` 新增 `queryScalar`/`scanOne`/`execCheckAffected`，收敛 `key.go`/`string.go`/`hash.go`/`set.go`/`list.go`/`zset.go`/`ttl.go` 的重复查询与写执行模式；`set.go` 的 `Union`/`Inter`/`Diff` 参数化为 `combine(setOp)`，`UnionStore`/`InterStore`/`DiffStore` 共用 `storeResult`；`list.go` 的 `push`/`pop(front bool)` 此前已共用参数化核心。`getMany` 的 B18 重复 key/field 按下标全量回填语义保持原实现。
- [x] 3.4 [GDB-04 — 已完成] 收敛 `ducklake/inspect.go` `ListSettings` 重复动态列扫描为 `scanDynamicRows`。
- [x] 3.5 验证：`(cd godatabase && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race ./... -timeout 900s)` 全 20 个包条目通过，`comment_guard.sh` 通过。

### 3B. 需批准的结构/范围决策项（Propose）

- [x] 3.6 [GDB-P01 — 已批准并实施] `godatabase/cmd/`（5 文件 1002 行）外移为根模块 `tools/godb-cli/`，命令名、flag、输出格式与退出码不变；`CGO_ENABLED=1 go build ./tools/... && go vet ./tools/... && go test ./tools/...` 通过。同步更新 `AGENTS.md` 目录清单与 `.github/workflows/build1.25.yml` 的 gofmt 路径列表。
- [x] 3.7 [GDB-P02/03 — 已批准并实施] 逐项核查后处理：`DurabilitySyncedS3`、`InternalTablePrefix` 零引用删除；`ListSnapshots`/`ListTableFiles`（含 `Snapshot`/`TableFile` 类型）、`DateBucketUnits`、`Handle.ActiveCount`、`singleflight.InFlight`、`testutil.CatalogBytes` 仅测试引用，迁入对应测试文件；`testutil.Lag`/`LastOutcome`（跨包测试引用）与 `kv.EnsureSchema`（`internal/api/datahttp/kv_init.go` 生产引用）保留。

## 4. 第 4 域：`ui/`（起点 47,432，实测见 5.1）

### 4A. 等价清理与重构（Apply）

- [x] 4.1 [UI-01/02] 删除零引用 `components/ui/avatar/` 目录（6 文件）及 10 个零引用未导出 shadcn 子组件；删除 **127 个全仓零引用死 i18n Key**（`zh-CN.ts` 与 `en-US.ts` 各 -141 行，15/15 `i18n.test.ts` 通过）；删除无单测消费的死 Props/Emits（`NavMenu.navigate`、`SbListCard.headerAttrs`、`AgentQuestionCard.submitting`，保留有单测覆盖的 `BrandLogo.markOnly`、`SbErrorState.retryText`、`TrendChart.hideControls`、`SbTabsPanel.contentMaxHeight`、`AgentMcpToolTree`）；删除 `services/types/agent.ts` 死类型 `LlmMessage`/`LlmTokenUsage` 与 `useTour.ts` 死函数 `tourById`。
- [x] 4.2 [UI-03 — 已完成] `services/wire.ts` 补统一字段转换原语，`converters/{platform,data,agent}.ts` 与 `http-api/{platform,data,agent}.ts` 批量收口；新增 `http-api/request.ts` 统一解包器；`agent-stream.ts` 合并重复 POST 请求头构造。
- [x] 4.3 [UI-04 — 已完成] 抽取 `AgentLaunchModal.vue` 合并 `AgentDetail`/`AgentFleet` 启动弹窗；抽取 `runSourceLabel` 合并 `AgentRuns`/`AgentRunRail`；抽取 `validateProjectName` 合并 `StarterLaunchModal`/`CreateProjectModal`。
- [x] 4.4 [UI-05/06/07 — 部分完成] `useTour.ts` 抽出 `useTourAutoStartBase` 合并双自动启动器；`StoragePanel.vue` 改用 `modeFields` 数组 `v-for` 渲染。
- [x] 4.5 [UI-P01 — 已批准并实施] 删除 `services/types/**` 中仅单次使用的 11 个 `*Wire` 镜像接口（约 140 行），对外 camelCase 域类型与导出签名不变。**实测远低于提案估算的 -900~-1,300 行**——其余 `types` 声明是真实域类型而非单次镜像。
- [x] 4.6 验证：`cd ui && yarn lint && yarn typecheck && yarn test && yarn build` 全绿（192 test files / 1,945 tests；Statements 96.51% / Branches 90.13% / Functions 90.44% / Lines 96.51%）。
- [x] 4.7 [UI-05/06/07 剩余项 — 已实施，净减 971 行，未达 1,500 目标] 新增共享 `components/SelectField.vue`、`components/TextField.vue`、`utils/action.ts`；约 60 处 `Field/Select` 样板改为共享字段组件；55 处 `try/catch` 错误 toast 收敛为 `runAction`；`useCronJobForm.ts` 合并 4 个内部工厂（415 → 约 330 行）并删除无外部引用的接口；护栏/概览等改数据驱动、复用 `runSourceLabel`。`ui/src` 46,857 → **45,886（-971）**；`yarn lint && yarn typecheck && yarn test && yarn build` 全绿（192 文件 / 1,945 用例；Statements 96.5% / Branches 90.03% / Functions 90.39% / Lines 96.5%）。
  - 放弃项及原因：`DocsArticle.vue` 223 行 scoped CSS 迁 Tailwind（视觉与测试风险）、KV 编辑器合并（受源码静态断言约束且已紧凑）、`bi-chart.ts` 重写（重复率低且覆盖率余量极小）。范围内 4 行以上重复块扫描为 0，无未用导出或死文件；剩余 529 行需高风险重写，未做。

### 4B. 需批准的结构/范围决策项（Propose）

- [ ] 4.8 [UI-P02/03 — 未批准] 联动后端裁剪同步精简前端页面/组件与 `zh-CN.ts`/`en-US.ts` 双树条目（~-2,100~-3,000 行），同步更新 `ui/AGENTS.md` 与 `openspec/specs/console-ui`。

## 5. 全仓整体验收（第 4 轮收口）

- [x] 5.1 `comment_guard.sh`（带基线）零违规；`TestArchitectureGate` 通过且基线无需 `-update`。
- [x] 5.2 全仓后端回归 `./scripts/test.sh -race` 通过（根模块云 Agent 包、proptest fast 套件、`TestSQLGuardFuzz`、四站 `sbdev.py validate`、`gocloudagent`、`gosandbox`、`godatabase`）。
- [x] 5.3 `openspec validate simplify-codebase-round4 --strict` 通过（已移除 `skip_specs: true`，并补充 `specs/automation` REMOVED+ADDED 与 `specs/dev-experience` MODIFIED delta）。
- [x] 5.4 修复 `simplebase function invoke` 输出层级（回归验证中发现，与本轮简化无关的既有缺陷）：SDK 的 `InvokeFunction` 把原始函数结果包进 `FunctionRunResult.Data`，使 CLI `data` 多一层（真实路径 `.data.data.<字段>`），与 `docs/cli.md:36`、`docs/automation/gofunction-invoke.md`、`examples/capabilities/06-functions/run.sh` 与 `scripts/examples-verify/verify.sh` 的 S7 断言不一致。已在 `internal/sbcli/commands_function.go` 的 `cmdFunctionInvoke` 解包 `raw.Data`；SDK 契约由 `packages/go-sdk/resources_test.go` 锁定，未改 SDK。修复后 `verify.sh --only shop,ops-assistant,community` 为 `fail=0`（两站 PARTIAL 仅因 LLM/沙盒 SKIP）。
- [x] 5.5 `./scripts/smoke.sh` 全链路冒烟通过（gofmt 门禁 + `go build ./...` + 架构门禁 + 三嵌套模块 build/vet + 云 Agent 包 vet + gocloudagent 全量测试 + 根模块 Agent 包测试 + `TestAgentSkillsE2E` + 前端构建，`SMOKE_EXIT=0`）。
  - 顺带修复 `scripts/smoke.sh` 的 gofmt 步骤缺陷：它用 `git ls-files '*.go' | xargs gofmt -l`，工作区已删除但仍在索引中的 `.go` 会让 `gofmt` 报 `lstat` 失败并在 `set -e` 下中止整个冒烟；已加存在性过滤。
- [x] 5.6 `scripts/examples-verify/verify.sh`：单站隔离 shop / jd / iot-telemetry / wechat / x-feeds 全 PASS，ops-assistant / community 为 PARTIAL（仅 LLM/沙盒 SKIP）；7 站连跑仅 jd 因共享实例登录限频（`429 rate_limited`）FAIL，隔离复跑即 PASS。
- [ ] 5.7 归档：`openspec archive simplify-codebase-round4`（delta 合入 `specs/`）。
