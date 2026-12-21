# Tasks

## 1. 前置核查（先于编码）

- [x] 1.1 记录基线：`git status --short` 存档（工作区含他人未提交改动与在途变更 `fix-console-test-report-defects` 对 `S3Manager.vue` 的修改，只增量修改）；核对 `S3Manager.vue` 中该变更 4.1 的失败原因展示仍在。结论写入 `design.md`「实施记录」。
- [x] 1.2 检索 `packages/go-sdk`、`packages/js-sdk`、`docs/ops/backups.md`、`docs/ops/deployment.md`、`examples/`、`tests/` 对「备份关闭 = 404」的假设，并核查 `agent_crud_handler.go:189` 的 `errors.New("mcp is not enabled; …")` 实际落成的状态码；两项结论写入「实施记录」，如需同步 SDK / 文档则在 2.3 一并处理。
- [x] 1.3 复现 D12：在 SQL 工作台把行数上限设为 2 并执行返回 4 行的查询，记录 `internal error` 前缀的真实来源（接口响应、UI 拼接或二次兜底）；结论写入「实施记录」，决定 4.4 是否需要额外修复点。
- [x] 1.4 复现 D5 步骤 1：用 `gocloudagent/acp/fake_agent_test.go` 的假 Agent 构造「先发告警 `agent_message_chunk` 再发正文」，并用真实 `codex-acp` + 未收录模型抓一次 ACP 流，确认告警经 `agent_message_chunk` 到达；若来源是 stderr 或 `agent_thought_chunk`，先更新 `design.md` D5 与 `specs/agent-collaboration/spec.md` 再继续 3.x。

## 2. 后端：未启用的稳定错误（G-18 / A-17）

- [x] 2.1 `internal/api/backuphttp/backup.go` 新增导出 `DisabledHandler(c echo.Context) error`（复用 `apiError(c, backup.ErrDisabled)`，不新增错误表）；`internal/api/routes_v1.go` 的 `mountBackupRealtimeRoutes` 在 `deps.BackupHandler == nil` 时以 `g.require(auth.ProjectAdmin)` 挂 `GET/POST /backups`、`GET /backups/:id/download`、`DELETE /backups/:id`、`POST /backups/:id/restore`，统一指向它。新增测试：未启用时管理员 → 503 `backup_disabled` 且信封含 `request_id`；非管理员 → 403；写方法不产生副作用；已启用时行为不变。以 `CGO_ENABLED=1 go test ./internal/api ./internal/api/backuphttp` 验证，并为 `route_docs.json` 补齐五条备份接口的中英文 `operations`（此前缺失，占位路由使测试夹具挂载它们后 `TestRouteDocsEveryOperationDocumented` 才暴露），确认 `route_docs_test.go`、`route_docs_bijection_test.go` 通过。
- [x] 2.2 `internal/api/mcp_handler.go` 的 `Test` 在 `testConnect == nil` 分支改用 `httpkit.NewAPIError(503, "mcp_disabled", "mcp is not enabled", httpkit.RequestID(c))`，状态码与文案不变；在 `mcp_handler_test.go` 补：未启用 → 503 `mcp_disabled`；未启用时新增 / 启停 / 删除仍成功；已启用测试行为不变。以 `CGO_ENABLED=1 go test ./internal/api -run MCPServerHandler` 验证。
- [x] 2.3 按 1.2 的结论同步 SDK 错误分类、`docs/ops/backups.md`（备份关闭时的返回说明）与相关示例；若无依赖则在「实施记录」写明「无需同步」。以 `go test ./packages/...` 与 `(cd packages/js-sdk && yarn typecheck && yarn test)` 验证。

## 3. ACP：内核告警不进助手正文（A-08）

- [x] 3.1 `gocloudagent/acp` 新增可选接口 `NoticeClassifier { SplitNotice(text string) (notice, rest string) }`（放在 `profile.go`，不改 `Profile`）；`profile_codex.go` 实现：仅匹配文本开头的完整已知句（`Model metadata for <模型名> not found. Defaulting to fallback metadata…` 句号收尾，模型名反引号可选）。`profile_codex_test.go` 表驱动：命中告警原文（单独成块 / 与正文同块）、含相似字样的普通正文不命中、空串与超长模型名不命中。以 `(cd gocloudagent && GOWORK=off go test ./acp -run Codex)` 验证。
- [x] 3.2 `events.go` 的 `UpdateAgentMessageChunk` 分支：当本轮尚无正文且 Profile 实现了 `NoticeClassifier` 并命中时，经 `cfg.Warn` 记日志后丢弃，不写 `t.text`、不发 `EventToken`；其余路径与帧格式不变。`events_test.go` / `runner_test.go` 补：告警先于正文 → 回复只含正文且无 token 帧含告警；正文中段出现相似文字原样保留；无告警时与现状一致。以 `(cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./...)` 验证，并确认 `dependency_boundary_test.go` 仍通过。

## 4. 前端：错误码本地化与未启用提示（G-18 / A-17 / DB-04）

- [x] 4.1 `utils/api-errors.ts` 新增 `FEATURE_DISABLED_CODES`（`backup_disabled`、`mcp_disabled`）与 `isFeatureDisabled(e, code)`；`locales/{zh-CN,en-US}.ts` 新增 `components.backups.disabledTitle/disabledDesc`、`components.mcpServers.runtimeDisabled`、`components.sqlWork.rowLimitExceeded`（中英同步）。补 `ui/tests` 对 `isFeatureDisabled` 的单测，并以 `cd ui && yarn vitest run tests/i18n.test.ts` 验证 key 集合一致。
- [x] 4.2 `BackupPanel.vue`：`load` 任务内识别 `backup_disabled`，置 `disabled` 并返回 `false`；`disabled` 时渲染 `Alert`（标题 / 说明，指向 `backup.enabled` 与 `docs/ops/backups.md`），隐藏「立即备份」与重试。`BackupPanel.test.ts` 补：`backup_disabled` → 显示未启用说明且无重试；其他错误仍走原失败面板；已启用列表不变。以 `cd ui && yarn vitest run tests/BackupPanel.test.ts` 验证。
- [x] 4.3 `McpServersPanel.vue` 的 `test` 先判 `mcp_disabled`，提示 `runtimeDisabled`，其余失败仍走原文案（`McpBuiltinServers.vue` 的内置测试走另一条后端路径，不会返回该码，不改）；`McpServersPanel.test.ts` 补两条分支且断言 toast 不含英文 `mcp is not enabled`。以 `cd ui && yarn vitest run tests/McpServersPanel.test.ts` 验证。
- [x] 4.4 `SqlWorkModal.vue` 在 `row_limit_exceeded` 时展示 `rowLimitExceeded`（带当前行数上限）；按 1.3 的定位结论处理 `internal error` 前缀。`SqlWorkModal.test.ts` 补：行数超限显示本地化提示且不含 `internal error`；其他 SQL 错误仍显示后端首行。以 `cd ui && yarn vitest run tests/SqlWorkModal.test.ts` 验证。

## 5. 前端：未知路由兜底（G-27）

- [x] 5.1 新增 `pages/NotFound.vue`（`SbEmptyState` + 返回 `/console` 的按钮，沿用文件头注释块）；`router/index.ts` 在 `/console` children 末尾与根级末尾追加通配路由，均 `meta.hidden: true` 并带 `titleKey: 'nav.notFound'`；`locales` 补 `nav.notFound` 与页面文案。`router.test.ts` 补：`/console/does-not-exist` 与 `/no-such-page` 解析到兜底路由；`/gofunctions`、`/runs` 仍重定向；`/docs/x/y` 不进兜底。`simple-components.test.ts` 补「NavMenu 不渲染兜底项」。以 `cd ui && yarn vitest run tests/router.test.ts tests/simple-components.test.ts tests/i18n.test.ts` 验证。

## 6. 前端：对象上传多选与取消（S3-02 / S3-03）

- [x] 6.1 `S3Manager.vue`：抽取 `uploadTargets(targets)`（承接 `uploadFolder` 的进度、`AbortController`、超限 / 键校验 / 失败原因与取消提示），`uploadFolder` 与新的多文件上传共用；单文件 `<input>` 加 `multiple`，`onFileChange` 取全部文件并经 `uploadKey` 生成目标；删除并入新路径后冗余的 `doUpload` / `handleBeforeUpload` 单文件分支。`S3Manager.test.ts` 补：多选依次上传并推进进度；单文件上传中点「取消上传」后请求被中止、不再调用后续目标；多选中某文件超限仅它被拒；目录上传既有断言全部保持。以 `cd ui && yarn vitest run tests/S3Manager.test.ts` 验证。

## 7. 前端：筛选类交互（A-18 / KV-09 / LG-05 / TR-01）

- [x] 7.1 `ModelTraceList.vue`：状态 / 调用方下拉加「全部」选项并映射为 `undefined`；两下拉变更改为 `page=1` 后自动 `load()`，模型名文本保持回车 / 刷新触发。`ModelTraces.test.ts` 补：切换状态自动请求且参数正确、选「全部」复位、连续切换只采用最后一次结果。以 `cd ui && yarn vitest run tests/ModelTraces.test.ts` 验证。
- [x] 7.2 `KvPanel.vue`：新增 `watch(typeFilter, reload)`；`onCreated` 改为先清 `pattern`，仅当 `typeFilter !== 'all'` 时置回 `'all'` 交给 watch，否则显式 `reload()`。`KvPanel.test.ts` 补：切换类型自动按 `TYPE` 重新 SCAN；创建 Key 后只发一轮 SCAN。以 `cd ui && yarn vitest run tests/KvPanel.test.ts` 验证。
- [x] 7.3 `Logs.vue`：新增 `rangeInvalid` 计算属性与提示文案（中英同步），查询 / 导出按钮禁用，自动刷新 tick 在非法区间时跳过；仅填一端不校验。`Logs.test.ts` 补：倒置区间提示出现且不发请求、修正后恢复、只填一端无提示。以 `cd ui && yarn vitest run tests/Logs.test.ts tests/i18n.test.ts` 验证。
- [x] 7.4 `FunctionTriggers.vue`：在 `toolbar` 槽加类型与启停两个 `SelectField`，`filtered` 先于分页、`total` / `pageCount` 读 `filtered`、筛选变化回第 1 页，空结果走带「清除筛选」的空态；文案中英同步。`FunctionTriggers.test.ts` 补：按类型、按启停、组合、无匹配空态与清除；新建 / 编辑 / 启停 / 删除既有断言保持。以 `cd ui && yarn vitest run tests/FunctionTriggers.test.ts tests/i18n.test.ts` 验证。

## 8. 前端：其余交互修正（SB-01 / SB-02 / CR-06 / A-16）

- [x] 8.1 新增 `components/sandbox/` 下的 `pickDefaultImage(caps)` 与 `templateLabel(caps, id)`，`SandboxCreateModal` 的默认值与选项、`Sandboxes.vue` 列表「模板」列共用；提交值不变。`SandboxCreateModal.test.ts` 补：`default_template=base` 且 `images=['host']` → 初始选中 `host`；默认模板在列表内 → 选中它；两者都不在 → 取第一个；列表与弹窗展示名一致。以 `cd ui && yarn vitest run tests/SandboxCreateModal.test.ts` 验证。
- [x] 8.2 `CronJobs.vue`：`runsJob` 改为 `runsJobId` + 快照兜底的 `computed`，弹窗读最新列表项。`CronJobs.test.ts` 补：弹窗内触发执行、列表刷新后副标题次数递增；任务被移出列表时用快照不抛错。以 `cd ui && yarn vitest run tests/CronJobs.test.ts` 验证。
- [x] 8.3 `ModelDefaultsPanel.vue`：新增 `clampMaxTokens` 与本地 `maxTokensInput`，越界 / 非数字钳制并立即回填（含「钳制后与当前值相同」时也重绘）。`ModelDefaultsPanel.test.ts` 补：0 → 1、999999 → 128000、空 → 1024、2048 原样；断言输入框显示值与保存值一致。以 `cd ui && yarn vitest run tests/ModelDefaultsPanel.test.ts` 验证。

## 9. E2E 复测与需求基线

- [x] 9.1 更新 `tests/browser-cli-e2e/REQUIREMENTS.md`：US-01 改为「项目 owner（含个人项目）可见终端用户与 OAuth2；越权访问他人项目返回 404 隐藏存在性」；DB-12 注明 API Key 需经 `Authorization` 而非 `X-API-Key`；DW-05 注明无分组字段时图表类型置灰为预期。只改文档，不改被测产品。以 `git diff tests/browser-cli-e2e/REQUIREMENTS.md` 复核。
- [x] 9.2 在 `tests/browser-cli-e2e/cases/` 新增 `retest-round3-*.py`，覆盖 G-27、G-18、A-17、S3-02/03、A-08、SB-02、A-18、KV-09、LG-05、CR-06、TR-01、A-16、DB-04；G-18 / A-17 的断言只在备份 / MCP 关闭的环境运行（环境已启用则标 SKIP 并说明）。以实际运行并生成新批次报告（0 FAIL，BLOCKED 仅限环境）验证。
- [x] 9.3 若 `ui/AGENTS.md` 的路由说明与 `docs/` 控制台文档提到未知路由或备份关闭行为，同步一行说明；以 `rg -n "pathMatch|NotFound|backup_disabled" ui/AGENTS.md docs` 复核无与实现冲突的描述。

## 10. 集成验证

- [x] 10.1 对改动的 Go 文件运行 `gofmt -l`（须无输出），执行 `CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`CGO_ENABLED=1 go test ./internal/api/... ./internal/backup/...`、`go test ./internal/app -run TestArchitectureGate`、`go test ./internal/api -run TestKernelResidueFiles`，并确认 `internal/api` 顶层生产文件数未增加。
- [x] 10.2 在 `ui/` 依次运行 `yarn lint:fix`、`yarn lint`、`yarn typecheck`、`yarn test`、`yarn build`，确认静态检查、覆盖率与构建通过，并检查自动修复未改动无关文件。
- [x] 10.3 运行 `tests/e2e/run.sh --only 08-s3,07-key-value,10-triggers,11-cron-jobs,12-sandboxes,14-logs --fresh` 验证真实控制台流程；若环境无法启动，保留单测结果并明确记录未完成的 E2E 项。
- [x] 10.4 执行 `openspec validate fix-console-e2e-round2-observations --strict` 并检查 `git status --short`，确认无测试产物、无关修改，也未覆盖在途变更 `fix-console-test-report-defects` 与用户既有首页示例改动。

## Workflow follow-up

- 实施与评审完成后归档变更（`openspec archive fix-console-e2e-round2-observations`），并确认 delta 合入 `console-ui`、`file-sites`、`ops-governance`、`agent-collaboration` 主 specs。
- 若 `fix-console-test-report-defects` 尚未归档，先归档它再归档本变更，避免两者对 `file-sites` / `console-ui` 的 delta 合并顺序冲突。
