# Design

## Context

动机与范围见 `proposal.md`。本变更把 browser-cli E2E 报告 `tests/browser-cli-e2e/report/run-20261220-2232/` 的 4 条 BLOCKED 与 83 条 observation 逐条对照**当前工作区**源码复核，只收口仍成立的问题。工作区有大量未提交改动，且在途变更 `fix-console-test-report-defects` 同样触碰 `S3Manager.vue`（其任务 4.1 已完成，目录上传失败原因展示）；实施时只在现有内容上增量修改，不回退他人改动，并以该变更落地后的 `S3Manager.vue` 为基线。

约束：不新增依赖；不改 `go.mod` / `package.json` / `tsconfig.json` / `vite.config.ts` / 锁文件；错误走 `WriteError` + 领域错误；不新增公开路由，但备份五条接口此前缺 `route_docs.json` 的 `operations` 条目，需补齐（见 D2）；`internal/api` 顶层生产文件数不增加（`TestKernelResidueFiles` 锁定 25 个）；样式只用 Tailwind，文案同补 `zh-CN.ts` 与 `en-US.ts` 且 key 集合一致；组件外用 `@/locales` 的 `t()`。

### 复核结论（报告归因 vs 源码）

| 项 | 结论 | 依据 |
| --- | --- | --- |
| G-27 未知路由空白 | **成立** | `router/index.ts` 无 `pathMatch` 兜底；全仓无 `NotFound` 页 |
| G-18 备份关闭显示 Not Found | **成立，且根因在后端** | `routes_v1.go:212` 仅 `BackupHandler != nil` 才挂 `/backups*`，关闭时 Echo 返回裸 404。`backuphttp.apiError` 与 `backup.ErrDisabled → 503 backup_disabled` 早已存在，但路由没挂时到不了。前端 `BackupPanel` 也没有识别该码的分支 |
| A-17 英文 `mcp is not enabled` | **成立** | `mcp_handler.go:281` 用 `echo.NewHTTPError(503, …)`，码落到通用 `service_unavailable`；`McpServersPanel.test` 经 `runAction` → `errorMessage` 直接透出后端英文 |
| S3-02 / S3-03 上传 | **成立（违背 REQUIREMENTS）** | `S3Manager.vue:12` 单文件 `<input type=file>` 无 `multiple`；`uploadAbort` 只在 `uploadFolder` 内创建，`doUpload` 无取消。需求写明「含多文件」「上传取消…取消后无残留对象」 |
| A-08 告警拼入助手回复 | **成立，来源待定位** | 70-agents.log 中 assistant 为 `Model metadata for deepseek-flash not found… cause issues.OK`。该字样不在本仓库源码；`acp/events.go:228` 把所有 `agent_message_chunk` 无条件当作 `EventToken` 并写入 `t.text`，所以内核一旦以消息块发出告警就进入正文。报告称「属上游输出，非站点缺陷」只对一半：内容确实来自内核，但把它写进用户可见回复与持久化内容是我们的映射层决定的 |
| SB-02 默认模板为空 | **成立** | `SandboxCreateModal.vue` 取 `defaultTemplate`（`base`）赋给 `image`，而选项来自 `capabilities.images`（`host`）。后端 `sandbox_handler.go:207` 两个值都接受，所以提交没问题，只是下拉无选中项 |
| SB-01 模板别名展示 | **成立（与 SB-02 同源）** | `sandbox_e2b_dto.go:140` 的 `alias()` 把默认镜像显示为 `base`，列表读它；弹窗读 `images` |
| A-18 Trace 筛选 | **成立** | `ModelTraceList.vue:207` 的 `watch` 只置 `page=1`，不调 `load()`；`statusOptions` / `callerOptions` 没有「全部」项，`onStatusChange` 虽能处理非法值却没有入口 |
| KV-09 KV 类型筛选 | **成立（REQUIREMENTS 要求记录现状，不判缺陷；此处按体验修）** | `KvPanel.vue` 的 `typeFilter` 只在 `scanPage` 里读，无 `watch`；文本 `pattern` 已有回车触发 |
| LG-05 时间倒置 | **成立** | `Logs.vue` `queryParams()` 直接发送 `from` / `to`，无比较 |
| CR-06 次数不刷新 | **成立** | `CronJobs.vue:139` 弹窗读 `runsJob`（打开时的记录快照），`@triggered="load"` 只刷新列表 |
| TR-01 触发器筛选 | **成立（违背 REQUIREMENTS）** | `FunctionTriggers.vue` 只有刷新与新建，无任何筛选 |
| A-16 Max Tokens | **成立（轻微）** | `ModelDefaultsPanel.vue:142` 输入 0 → `patchDefaults({maxTokens: 1024})`，若原值已是 1024 则响应式不变，输入框保持显示 0 |
| DB-04 行数上限文案 | **部分成立** | 后端已是 422 `row_limit_exceeded`（`httpkit/errors.go:294`）；UI 展示英文原文。报告里的 `internal error` 前缀在 `ui/src` 与 `httpkit` 中找不到生成点，需在实施第一步复现定位 |

### 复核后不改的项

| 项 | 判定 | 理由 / 去向 |
| --- | --- | --- |
| US-01 项目 owner 可见终端用户页；越权返回 404 | 设计差异 | `add-user-myspace-and-project-quota` 让每个用户拥有自己的 `myspace`，owner 理应管理其终端用户；跨项目 404 是有意隐藏项目存在性。更新 `REQUIREMENTS.md` 的 US-01 表述即可，见任务 |
| G-04 未触发强制改密 | 环境 | 引导账号创建时 `MustChangePassword=true`（`auth/user.go:486`），登录返回 423；E2E 实例的标志位已被 G-20 改密用例清除 |
| DW-05 图表类型全禁用 | 设计 | `bi-compat.ts:224` 无分组字段时返回 `chart_needs_group_by`，选了维度即可用 |
| DB-12 的 401 | 脚本 | 用例用 `X-API-Key` 头调 GET `execute`，该头与方法都不被接受，并非只读 Key 的真实行为 |
| S3-07 开发代理未转发 `/files` | 仅开发环境 | 需改 `vite.config.ts`，仓库约束未经用户明确要求不得改；生产同源不受影响 |
| FN-09、FN-04、KV-04、DOC-06、DW-03 复制、H-04/H-06/H-07、DB-06/08/09/10/13 等 | 设计呈现或脚本断言 | 现状与源码设计一致，无用户可见错误 |

## Goals / Non-Goals

**Goals:**

- 12 项复核成立的问题在控制台 / API 层可复测通过，每项有回归测试。
- 「能力未启用」统一为「稳定错误码 → 前端按码本地化」，不做英文文本匹配。
- 最小改动：复用 `SbEmptyState`、`SbAsyncRegion`、`useLoadState`、`runAction`、`errorCode()` 等现有部件。

**Non-Goals:**

- 不启用备份 / MCP 运行时来补测 BLOCKED 用例，不构造 plan 帧或待审批项。
- 不改 `useLoadState` 公共行为、不做全站筛选框架、不做服务端触发器筛选。
- 不迁移 `tests/browser-cli-e2e/lib/ui.py` 到新版 browser-cli 能力，不清理 `bcli_` 遗留数据。
- 不处理 S3-07 的 Vite 代理（需授权改 `vite.config.ts`）。

## Decisions

### D1 未知路由兜底（G-27）

新增 `pages/NotFound.vue`，用现有 `SbEmptyState`（标题「页面不存在」、说明、「返回首页」按钮跳 `/console`）。路由注册两处：

- `/console` 的 `children` 末尾追加 `{ path: ':pathMatch(.*)*', name: 'console-not-found', component: NotFound, meta: { titleKey: 'nav.notFound', hidden: true } }`，留在 `DefaultLayout` 内，保持侧栏与顶栏。
- 根级最末追加 `{ path: '/:pathMatch(.*)*', name: 'not-found', … hidden: true }`，不带布局。它必须排在 `/docs` 与全部旧路径重定向之后（vue-router 4 按特异度而非顺序匹配，通配永远最低，但仍写在表尾便于阅读）。

`NavMenu.vue:89` 已对 `meta.hidden` 与未登记 `iconMap` 的路由返回 `false`，故兜底路由不会进菜单。`DocsWiki` 对未知模块 / slug 已有回退，通配不覆盖 `/docs/*`。

备选：未知路径统一重定向首页。否决：用户输错地址时静默跳转会掩盖问题，也与 REQUIREMENTS G-27「空态/404/重定向」中更明确的空态相比信息更少。

### D2 备份未启用（G-18）：后端挂占位，前端按码呈现

后端：`backuphttp` 新增导出 `func DisabledHandler(c echo.Context) error { return apiError(c, backup.ErrDisabled) }`（复用既有 503 `backup_disabled` 映射，不新增错误表）。`routes_v1.go` 的 `mountBackupRealtimeRoutes` 在 `deps.BackupHandler == nil` 分支以同样的 `g.require(auth.ProjectAdmin)` 挂五条路径，处理器统一指向 `DisabledHandler`。鉴权在前：无权限者得 403，不泄露开关状态。该分支不放 `writeGate`（503 先于只读判断，且不产生副作用）。

前端：`BackupPanel.load` 的任务函数内 `try/catch`，`errorCode(e) === 'backup_disabled'` 时置 `disabled = true` 并返回 `false`；模板在 `disabled` 时渲染一个 `Alert`（标题「备份未启用」、说明指向 `backup.enabled` 配置与 `docs/ops/backups.md`），隐藏「立即备份」与重试。不改 `useLoadState`，不扩 `EMPTY_RESOURCE_CODES`（那是「空」而非「功能关闭」）。

路由文档：这五条接口此前在 `route_docs.json` 只有 `ops` 模块归类、没有 `operations` 条目（启用备份的测试夹具不存在，故无测试覆盖），占位路由让夹具挂载它们后 `TestRouteDocsEveryOperationDocumented` 失败。按 AGENTS.md 第 14 条补齐中英文 summary / description，并在描述中注明「备份未启用时返回 503 `backup_disabled`」。

状态码选 503 而非保留 404：与 `backup.ErrDisabled` 既有映射及 `sandbox_unavailable` 等同类一致；404 正是当前被混淆的来源。代价见「风险」。

备选：只改前端，把 `GET /backups` 的裸 404（`code=not_found`）当作未启用。否决：靠「路由缺失」推断功能开关，脆弱且对 SDK 用户仍是裸 404。

### D3 MCP 运行时未启用（A-17）

`mcp_handler.go` 的 `Test` 在 `testConnect == nil` 分支改为 `httpkit.WriteError(c, httpkit.NewAPIError(http.StatusServiceUnavailable, "mcp_disabled", "mcp is not enabled", httpkit.RequestID(c)))`，状态码与英文文案不变，仅码稳定。沿用 `middleware_ratelimit.go` 同款 `NewAPIError` 写法，不新建哨兵与映射项。

前端：`McpServersPanel.test` 与 `McpBuiltinServers` 的失败分支先判 `errorCode(e) === 'mcp_disabled'`，用 `components.mcpServers.runtimeDisabled`（「MCP 运行时未启用，请在服务配置中开启后再测试」）；其余失败仍走 `testFailed`。新增的码→文案映射集中放 `utils/api-errors.ts`（`FEATURE_DISABLED_CODES`），与 D2、D8 共用。

范围注意：`agent_crud_handler.go:189` 的 `errors.New("mcp is not enabled; remove mcp: tool ids…")` 是另一条路径（保存助手时），不在本变更；若其落成 500 属于独立缺陷，记入任务 1.2 的核查而不顺手改。

### D4 上传多选与取消（S3-02 / S3-03）

把 `uploadFolder` 的循环抽成 `uploadTargets(targets: UploadTarget[])`（`{ file, key }[]`），目录上传与新的多文件上传共用：进度、`AbortController`、超限 / 键校验 / 失败原因（承接在途变更 4.1 的结果文案）、取消提示全部沿用。`onFileChange` 改为取 `input.files` 全部，逐个用 `uploadKey(file.name)` 生成目标后交给 `uploadTargets`；单文件输入加 `multiple`。`doUpload` 与 `handleBeforeUpload` 的单文件分支并入新路径后删除，避免两套上传逻辑并存。取消按钮的 `v-if="uploading && uploadAbort"` 无需改动，因为所有路径现在都创建 `uploadAbort`。

「无残留」由 `api.s3.upload(…, signal)` 的中止语义保证（请求被取消，服务端未收到完整体不落对象）；任务里用单测断言 `abort()` 后后续目标未被调用，并用控制台 E2E 的真实大文件取消复核。

备选：给 `doUpload` 单独补取消。否决：两条上传路径继续分叉，且多选仍需循环。

### D5 内核告警不进正文（A-08）

先定位再修，分两步：

1. **复现并抓流**：在 `gocloudagent/acp/fake_agent_test.go` 的假 Agent 里构造「先发一个 `agent_message_chunk`（告警文本），再发正文」；并用真实 `codex-acp` + 一个未收录模型抓一次 ACP 流，确认告警确实经 `agent_message_chunk` 而非 `agent_thought_chunk` 或 stderr 到达。仓库内 `codex-acp` 二进制 `strings` 查不到该字样，说明它在 `codex` 核心里，来源以抓流为准。
2. **分流**：新增可选接口 `type NoticeClassifier interface { SplitNotice(text string) (notice, rest string) }`，`codex` Profile 实现（正则只认文本**开头**的完整句：`Model metadata for <模型名，反引号可选> not found. Defaulting to fallback metadata…` 并以句号收尾）；`events.go` 在 `UpdateAgentMessageChunk` 分支对**本轮尚未产生任何正文**的块调用它，命中则把 `notice` 经 translator 的 `warn`（由 runner 注入 `cfg.Warn`）记日志，只把 `rest` 当正文——告警与正文落在同一块时保留正文；`rest` 为空则不写 `t.text`、不发 `EventToken`。用类型断言而非给 `Profile` 加方法，避免改动其他 Profile 与假实现。

只在本轮正文起点匹配、且要求完整已知模式，是为满足「正文恰好含相似文字不得误删」；告警文本只含模型名，不含密钥，日志侧仍走 `Warn`（受既有脱敏约束）。不新增事件类型，SSE 帧格式不变。

备选 A：在 `codex-acp` 的 codex 配置里补该模型的元数据以让告警根本不产生。可在步骤 1 顺带评估，若可行则作为第二层缓解；但依赖外部内核行为，不能替代映射层的防护。备选 B：前端渲染时过滤。否决：持久化内容、`/v1` 接口与 SDK 仍带告警。

### D6 沙盒默认模板（SB-01 / SB-02）

抽出纯函数 `pickDefaultImage(caps)`（放 `components/sandbox/` 下，便于单测）：`defaultTemplate ∈ images` → 它；否则 `defaultImage ∈ images` → 它；否则 `images[0] ?? ''`。`SandboxCreateModal` 的 `watch(open)` 改用它。展示统一用 `templateLabel(caps, id)`：`id === defaultImage && defaultTemplate` 时显示 `host（base）`，否则原值；列表「模板」列与弹窗选项共用。提交值不变（后端两种取值都接受），不改后端。

### D7 筛选联动与「全部」（A-18 / KV-09）

- `ModelTraceList`：`watch([statusFilter, callerFilter])` 改为 `page = 1` 后 `void load()`；`modelFilter` 文本保持回车 / 刷新触发，只重置页码。`statusOptions` / `callerOptions` 头部加 `{ value: 'all', label: 全部 }`，`onStatusChange` 把 `'all'` 映射为 `undefined`；下拉绑定值用 `statusFilter ?? 'all'`。`useLoadState.run` 的 `generation` 已保证只采用最后一次响应，不另做序号。
- `KvPanel`：新增 `watch(typeFilter, () => reload())`；`pattern` 保持回车触发。`onCreated` 当前会同时重置 `pattern`、`typeFilter` 并显式 `reload()`，加 watch 后会重复请求：改为先清 `pattern`，仅当 `typeFilter !== 'all'` 时置回 `'all'` 并交给 watch 刷新，否则才显式 `reload()`，保证一次创建只发一轮 SCAN。

### D8 日志时间范围（LG-05）

`Logs.vue` 增加 `rangeInvalid = computed(() => from && to && new Date(from) > new Date(to))`，在时间输入下展示 `text-destructive` 提示，查询 / 导出按钮 `:disabled="pending || rangeInvalid"`，自动刷新 tick 在 `rangeInvalid` 时跳过。`from`、`to` 任一为空不校验。

### D9 运行记录弹窗数据实时（CR-06）

`CronJobs.vue` 把 `runsJob` 改为 `runsJobId` + `computed`：`items.value.find(j => j.id === runsJobId) ?? runsJobSnapshot`，其中快照在 `openRuns` 时存入、列表缺失该任务时兜底。弹窗 `@triggered="load"` 不变，列表刷新后 `job.runCount` 自然更新。

### D10 触发器筛选（TR-01）

`FunctionTriggers.vue` 在 `SbListCard` 的 `toolbar` 槽（沿用其他列表的位置）加两个 `SelectField`：类型（全部 / `kind` 取值，来自已加载列表去重）与状态（全部 / 启用 / 停用）。过滤发生在 `paged` 之前：`filtered = items.filter(...)`，`total` 与 `pageCount` 改读 `filtered`，筛选变化 `page = 1`；空结果走带「清除筛选」的空态，复用上一轮 A-13 的空态模式。不碰后端分页（当前为客户端分页）。

### D11 Max Tokens（A-16）

`ModelDefaultsPanel` 增加本地 `maxTokensInput` ref 与 `clampMaxTokens(v)`（非有限数 → 1024，小于 1 → 1，大于 128000 → 128000）。`@update:model-value` 里先钳制再 `patchDefaults`，并把钳制值写回 `maxTokensInput`，用 `:key` 或 `nextTick` 保证「钳制后与当前值相同」时输入框也重绘。保存值的语义不变。

### D12 行数上限文案（DB-04）

`SqlWorkModal` 的错误展示在 `errorCode(e) === 'row_limit_exceeded'` 时用 `components.sqlWork.rowLimitExceeded`（带当前行数上限参数）。实施第一步先用 `row_limit_exceeded` 的真实请求在 UI 复现，定位报告里「`internal error` 前缀」来自哪里（若来自第二次兜底渲染则一并修）；定位结论写入本文件末尾「实施记录」。

## Risks / Trade-offs

- [备份关闭时 `/backups*` 由 404 变 503] → 依赖 404 判断「未启用」的客户端会变；实施时核查 `packages/go-sdk`、`packages/js-sdk`、`docs/ops/backups.md` 与 `tests/` 对 404 的假设，必要时同步 SDK 的错误分类与文档。信封不变，仅 `status` 与 `code`。
- [A-08 告警匹配过窄漏掉新告警 / 过宽误删正文] → 只认完整已知模式并限定在本轮正文起点；未知告警保持原样（宁可漏过滤，不误删）；`NoticeClassifier` 作为扩展点，后续按需补模式。
- [内核告警来源与假设不符（例如经 stderr）] → 步骤 1 抓流先于编码；若来源是 stderr，则改为在 `process.go` 的 stderr 汇集处记日志，不影响本设计的 spec。
- [上传改造回归 S3 目录上传] → `uploadTargets` 抽取后目录上传与新路径共用，保留 `S3Manager.test.ts` 的全部既有断言，新增多选、取消、部分失败用例；目录上传文案不改。
- [KV watch 与 `onCreated` 双触发] → 以单测断言一次创建只发一轮 SCAN。
- [在途变更同改 `S3Manager.vue`] → 基于其已完成的 4.1 增量修改，提交前对照 `git diff` 确认其失败原因展示未被覆盖。
- [触发器客户端筛选在超大列表下不精确] → 当前列表为一次性加载 + 客户端分页，与既有行为同口径；若后端改服务端分页再另行处理。

## Migration Plan

无数据迁移。前后端同批发布即可：前端识别 `backup_disabled` / `mcp_disabled` 与后端挂占位互不依赖顺序（旧前端遇到 503 仅显示通用失败，新前端遇到旧后端裸 404 仍显示原有失败面板）。回滚为回退本变更提交。

## 已确认的决策

以下三项已于规划阶段向用户确认，均采用推荐方案：

1. **A-08 修复层级**：ACP 映射层按已知模式分流（D5）；codex 模型元数据配置仅作步骤 1 的顺带评估，不单独作为修复。
2. **G-18 状态码**：503 `backup_disabled`（D2）。
3. **TR-01**：纳入本变更（D10）。

仍保持推荐默认、无需决策的一项：**S3-07**（Vite 不代理 `/files`）不处理；若日后授权改 `ui/vite.config.ts`，把 `'/files'` 加入开发代理即可，不影响本变更其余部分。

## 实施记录

**1.1 基线**：实施前 `git status --short` 共 710 行（存档于 `/tmp/round2-baseline-status.txt`，工作区含大量他人改动）；`S3Manager.vue` 已含在途变更 `fix-console-test-report-defects` 4.1 的失败原因展示（`FolderUploadFailure.reason`、`folderUploadFailed` 汇总），本变更在其上增量修改。

**1.2 备份 404 假设**：`docs/ops/backups.md:30` 早已写明「关闭时接口返回 503 `backup_disabled`」，实现与文档不符，本变更落地后文档才成立，无需改文档正文；`packages/go-sdk/backups.go`、`packages/js-sdk/src/backups.ts` 不含对 404 的判断；`examples/capabilities/11-backup/run.sh` 同时接受 `backup_disabled` 与 `not_found` 两种「未启用」，无需改。`agent_crud_handler.go:189` 的 `errors.New("mcp is not enabled; …")` 经调用方包成 `echo.NewHTTPError(400, …)`，实际是 400 而非 500，不属于缺陷，不动。

**1.3 DB-04「internal error」前缀**：对运行中的开发后端做只读复现（`max_rows=2` 查询 4 行），响应为干净的 `422 {"code":"row_limit_exceeded","message":"query row limit exceeded"}`；`ui/src` 与 `httpkit` 中不存在生成 `internal error` 前缀的位置。该字样来自 `tests/browser-cli-e2e/cases/20-dashboard-db.py:268` 里写死的 `c.obs(...)` 常量，并非页面读数。结论：只需把 `row_limit_exceeded` 本地化（任务 4.4），无其他修复点。

**1.4 A-08 来源**：对同一开发后端读取 E2E 线程 `e7ed52fd-…` 已持久化的助手消息，`content` 为 ``Model metadata for `deepseek-flash` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.OK``（模型名带反引号，告警与正文无分隔）。`acp` 包内助手正文 `t.text` 只在 `events.go:233`（`UpdateAgentMessageChunk` 分支）写入，因此告警必然经 `agent_message_chunk` 到达，设计假设成立；匹配模式需容忍模型名两侧的反引号。未再对真实 `codex-acp` 发起新一轮对话（会消耗用户的模型额度），以持久化证据加假 Agent 单测代替。

**2.1 路由文档**：备份五条接口此前在 `route_docs.json` 只有 `ops` 模块归类、没有 `operations` 条目；占位路由让测试夹具挂载它们后 `TestRouteDocsEveryOperationDocumented` 失败，已补齐中英文说明（见 D2）。`examples/capabilities/11-backup` 的 README 与 `run.sh` 注释同步为「关闭时 503 `backup_disabled`，旧版服务为 404，脚本两种都认」。

**2.3 SDK**：`go test ./packages/...` 通过；`packages/js-sdk` 未改动且本机未装依赖，未重跑其测试。

**3.x 接口形态与包装陷阱**：实施时把 `NoticeClassifier` 定为 `SplitNotice(text) (notice, rest)`（比 `IsNotice` 能处理「告警与正文同块」）。端到端用例 `TestRunnerKernelNoticeStaysOutOfReply` 首次失败，暴露可选接口的一个陷阱：内嵌 `Profile` 接口的包装类型不会带上 `SplitNotice`，类型断言失败后告警会静默回到正文。生产路径（`cloudagent/runtime.go`、`cli/acp.go`）直接传 `NewCodexProfile` 的返回值，没有包装层；测试里的 `scriptProfile` 已显式转发，并在 `NoticeClassifier` 的注释里写明「包装 Profile 需显式转发」。

**6.1 S3 上传**：单文件与目录上传现共用 `uploadTargets(targets, mode)`；单文件（`mode='files'` 且只有一个目标）沿用旧提示口径（超限 / 键非法 → warning，上传失败 → error，成功 → `uploadSuccess`），多文件与目录走汇总提示。取消提示的「已完成」个数按 `done - failures.length` 计，取消发生在第一个文件时为 0。

**7.1 / 7.2 下拉自动请求带来的竞态**：`useLoadState.run` 的 generation 只丢弃过期响应对**加载状态**的写入，约定是「由 task 自己写入列表」，因此旧请求后到时仍会覆盖列表。此前这两处只有回车 / 刷新才请求，竞态罕见；下拉改为自动请求后，连续切换即可触发（变异检查已确认：去掉守卫则「只采用最后一次结果」用例变红）。`ModelTraceList.vue` 的 `load()` 与 `KvPanel.vue` 的 `scanPage()` 各加了与 `ApprovalsPanel.vue` 同款的请求序号守卫（`listRequest` / `scanSeq`）。这是 7.1 / 7.2 验收口径（「连续切换只采用最后一次」）的组成部分，未新增范围。

**7.2 watch 与同 tick 复位**：`watch(typeFilter)` 对「同一 tick 内改成别的值又改回原值」不会触发。`KvPanel.test.ts` 里原有的 `onCreated` 用例在同一 tick 里先设 `typeFilter='hash'` 再调 `onCreated`，因此改为先 `flushPromises()` 再调用，贴近真实顺序（用户先选类型，之后才创建 Key）；产品逻辑未为这种不可能的顺序再加兜底。

**7.3 / 7.4 文案**：7.3 新增 `pages.logs.rangeInvalid`（中英同步）；7.4 的筛选栏标签与选项复用既有 `pages.functionTriggers.kind`、`common.enabledSw / all / enabled / disabled / noMatchFilter / clearFilter`，没有新增 key。7.3 里「重试」（`SbAsyncRegion @retry`）与「查询」共用 `search()`，区间倒置时同样不发请求；保留策略保存后的刷新仍直接走 `load()`，避免倒置区间让「更新于」不刷新。

**8.1 沙盒模板展示名**：`templateLabel` 的后缀用 ASCII 括号（`host (base)`），不用 D6 示例里的全角括号，以便中英文界面一致且等宽字体下不错位；其余按 D6。`SandboxDrawer.vue` 详情里的模板仍显示存储的镜像 id（原始值，便于排查），不在本任务范围内。

**8.2 运行记录弹窗**：`CronJobRunsModal` 只 watch `props.open`，不 watch `job` 引用，所以 `runsJob` 改为 `computed` 后列表重载产生的新对象不会重复触发加载或自动执行。测试用真实的 `CronJobRunsModal` 验证副标题次数递增；对「只用快照」与「去掉快照兜底」两个方向分别做了变异检查，各自只让对应用例变红。

**8.3 Max Tokens**：每次输入即钳制并保存（沿用此前「每次输入即保存」的行为），因此清空输入框会立即回到 1024。取整用 `Math.round`（`1.6 → 2`）。回填手法：越界时先把键入值写入 `maxTokensInput` 并 `nextTick`，再写钳制值——两次取值不同，才能在「钳制后与当前保存值相同」时让输入框被改写（去掉这一步，对应用例会变红）。`api-mock` 的 `llmSettings.put` 默认固定回 `maxTokens: 1024`，会掩盖保存值与显示值的差异，所以新用例让 `put` 回显请求体。

**10.2 对既有用例的两处调整**：①`template-inline-handlers.test.ts` 的 `SandboxCreateModal 模板与超时` 原先把 `default_template='base'` 且 `images=['python:3.12-slim']` 的情形断言为提交 `templateId: 'base'`，这恰是 SB-02 要修的场景（别名不在可选项里、下拉初始为空）；按「初始值取真实可选项」改为断言 `vm.image` 与提交值都是 `python:3.12-slim`，其余（名称、超时写入表单）不变。后端同时接受别名与镜像 id，提交值变化不影响创建。②`router.test.ts` 新增的兜底路由用例会真实导航到多个懒加载页面，全量并发 + 覆盖率下超过默认 5s，沿用相邻用例的做法放宽到 `{ timeout: 15000 }`。`ui` 全量：`lint` / `typecheck` 0 错误，`yarn test` 194 个文件 / 2056 条通过、覆盖率 97.26 / 91.82 / 90.67（语句 / 分支 / 函数，阈值 90），`yarn build` 通过。

**9.2 round3 实跑**：用例在 `tests/browser-cli-e2e/cases/retest-round3.py`（沿用该目录 `retest-<主题>.py` 的命名，任务里的 `retest-round3-*.py` 只是示意）。运行环境是本次从当前源码编译的一次性实例（备份关闭、MCP 未启用、沙盒启用，数据与二进制都在 `/tmp`，与开发后端互不影响），先 `seed.py` 造数再跑；每个用例自行造数并清理，A-16 结束后用完整载荷还原设置。最终结果 **13 条：12 PASS、1 BLOCKED、0 FAIL**。BLOCKED 仅 A-08：它需要真实 `codex-acp` 与未收录模型才能产生带元数据告警的回复，本环境没有；该修复由 `gocloudagent/acp` 的 `TestCodexSplitNotice`、`TestTranslatorKernelNoticeNeverEntersReply`、`TestRunnerKernelNoticeStaysOutOfReply` 覆盖，有真实环境时设 `BCLI_ACP_READY=1` 与 `BCLI_A08_THREAD` 即可复测。G-18、A-17 在该实例上真实执行并通过（503 `backup_disabled`、503 `mcp_disabled`）。

首次实跑 3 条 FAIL，核实后 **2 条是真实产品缺陷（此前的单测没有覆盖到），1 条是脚本断言写错**：

- **SB-02（产品缺陷，已修）**：控制台列表的 `templateId` 来自后端 `alias` 字段（`converters/platform.ts` 优先读 `alias`），而 `alias()` 对默认镜像返回的是别名 `base`，不是镜像 id `host`。`templateLabel` 当时只认镜像 id，于是列表仍显示 `base`，弹窗显示 `host (base)`，「同一镜像两处一致」并没有做到。原单测喂给列表的 `templateId` 是 `host`，与真实接口不符，所以没发现。修复：`templateLabel` 同时接受镜像 id 与默认别名（别名本身也是可选镜像时它指向另一个镜像，不改写）；`SandboxCreateModal.test.ts` 与 `Sandboxes.test.ts` 改用真实接口形状（`base`）并保留 `host` 用例。
- **CR-06（产品缺陷，已修）**：`CronJobRunsModal.trigger()` 在触发接口返回后立刻 `emit('triggered')`，但 `Trigger` 是异步的，`run_count` 要等执行结束（`updateJobSnapshot`）才回写，页面那次刷新读到的必然是旧次数；之后弹窗里的轮询只重载运行记录，不再通知页面，于是「已执行 N 次」停在旧值。修复：轮询收敛后补发一次 `triggered`（触发失败不发）。不改成「先看最新记录是否已完成再决定」，因为刚触发时记录可能尚未插入，会把上一次的旧记录误判为已收敛。原 `CronJobs.test.ts` 用例让 mock 的列表在触发后立即返回新次数，等于假设了不存在的时序；改为「触发后仍是旧次数、执行收敛后变新次数」，并在 `CronJobRunsModal.test.ts` 补 `triggered` 发两次的用例。对「去掉补发」做变异检查，两条用例都变红。已知的极小窗口：执行收敛与 `run_count` 回写之间相隔毫秒级，轮询恰好落在这个窗口里时页面仍读到旧次数，手动刷新即可恢复，不为此加延时。
- **TR-01（脚本断言错误，产品行为正确）**：种子里本来就有一个已停用的 `record_change` 触发器，「已停用」筛选结果因此是 `record_change` + `http` 两行，是对的；脚本曾断言「已停用的都是 http」。改为对照后端已停用数量，并断言本用例造的已启用 `object_event` 不出现。

修正后重新构建前端、重编二进制、重启该实例，整套重跑得到上述结果。前端 `lint` / `typecheck` 0 错误，`yarn test` 194 个文件 / 2057 条通过、覆盖率 97.26 / 91.83 / 90.67。

## Open Questions

无。
