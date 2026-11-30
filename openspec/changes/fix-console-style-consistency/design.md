# Design

## Context

动机见 proposal.md。代码现状（已逐文件核实）：

- **提示词按钮**：`ui/src/components/agent/AgentTagOverview.vue:45-55` 的提示词卡片按钮用 `items-start` + 图标 `mt-0.5`，单行文字顶对齐，视觉上未垂直居中。
- **运行失败（实时）**：SSE error 帧本身带 `message`（`ui/src/services/agent-stream.ts:342` 构造 `Error(message)` 并附 `code`），但 `ui/src/utils/agent-errors.ts:62` 对已知错误码直接返回映射文案、丢弃 `message`，于是只剩笼统文案。
- **运行失败（历史）**：`internal/agentrun/run.go:504-543` 的 `finishRun` 收尾只写 `error_code`，不写错误详情；`sys_agent_runs.error` 列已存在（`internal/systemdb/schema.go`），仅创建时写入；`ListAgentMessages`（`internal/systemdb/agent_threads.go:316-334`）只 JOIN 出 `status` / `error_code`；`messageDTO`（`internal/api/agenthttp/agent_dto.go:39-51`）无详情字段；前端 `toChatMessage`（`ui/src/utils/chat-messages.ts:20`）只能按码映射。
- **API 预览**：分类行 `text-xs`（`ui/src/pages/ApiPreview.vue:11`），API 条目的方法 / 路径未设字号（`:29-30`），继承默认字号，两者不一致。
- **弹窗**：`SbModal` 默认 `maxWidth: 520`，云助手四个弹窗（`AgentTagModal` / `AgentGroupMembersModal` / `ThreadRenameModal` / `PlanConfirmDialog`）源码均未传私有宽度，已符合 `ui/AGENTS.md`「云助手弹窗尺寸」约定。用户感知到的差异需要在实施时先复现定位（候选来源：内嵌构建产物 `internal/web/dist` 未同步最新源码、内容最小宽度撑开、私有 class），不能凭猜修改。其余域弹窗宽度现状：420（LoginModal）、480（DocumentKvModal）、520 默认、640（CollectionImportModal / McpBuiltinServers）、720（SettingsModal / FunctionTriggerModal / CronJobModal / CronJobRunsModal / TraceDetailModal）、760（BiWidgetEditor）、880（S3PreviewModal / SqlWorkModal）、900（SandboxDrawer / ViewCollectionModal）、920（CollectionSchemaModal）、960（GoFunctionModal / GoFuncTestModal / SchemaRowsModal / DocumentListModal）。

约束：不改公开 API 路径、错误形状、SSE 帧格式；`UpdateAgentRunStatus` 只能经 `internal/agentrun`（架构门禁 R10）；落库错误文本必须脱敏截断，cron 已有 `strutil.Truncate(err.Error(), 300)` 先例（`internal/agentbridge/cron_agent.go:52-53,98`）。

## Goals / Non-Goals

**Goals:**

- 四处问题一次收敛，实时与历史失败提示同口径。
- 云助手弹窗尺寸约定由测试或源码断言固化，防止回退。
- 全量弹窗审计产出明确分档结论，只修正越规项。

**Non-Goals:**

- 不重设计弹窗组件、不调整各业务域既有宽度数值（除审计认定的越规项）。
- 不改错误码分类体系、不改 SSE 帧结构、不做表结构迁移。
- 不翻译后端自由文本错误详情。

## Decisions

### D1 提示词按钮：行内容垂直居中

按钮 `items-start` 改为 `items-center`，图标去掉 `mt-0.5`；文字容器保留 `min-w-0`，标题允许换行（`leading-relaxed` 不变）。多行时图标随首行居中于整个按钮块是可接受的（按钮高度由内容决定）；不采用「单行居中、多行顶对齐」的条件 class，避免无必要的复杂度。

### D2 失败提示：统一格式化函数 + 详情优先

- 新增统一格式化入口（放在 `ui/src/utils/agent-errors.ts`）：输出 `t('pages.agents.runFailedWithDetail', { detail })`，文案为 `运行失败: {detail}` / `Run failed: {detail}`（命名插值，不手写拼接）。`detail` 取服务端错误 `message`；无 `message` 时回退既有错误码映射文案；两者皆无回退 `pages.agents.runFailed`。已知错误码不再吞掉 `message`——映射文案只作兜底，因为用户要的是具体原因（如上游 401 原文）。
- 实时路径：`useAgentConversation.onError` 与群协作（`useAgentCollaboration`）的任务失败路径都改走该函数；`statusText` 的 error 分支复用同一结果，气泡与状态栏自然一致。
- 历史路径（后端）：
  1. `finishRun` 失败时生成详情：与 SSE error 帧同源的分类结果 `agentbridge.ClassifyError(runErr)`，取 `Message`（无则 `err.Error()`），经 `strutil.Truncate(..., 300)` 截断；与实时帧同口径即满足脱敏要求（实时帧本就面向同一用户发送该文案）。取消（`context.Canceled`）不写详情。
  2. 详情随 run 收尾落库到 `sys_agent_runs.error`：扩展 `agentrun` 内部的状态 / 指标更新调用与其端口实现（`internal/systemdb/agent_runs.go`），不改门禁允许的调用方范围。
  3. `ListAgentMessages` 增取 `COALESCE(r.error, '')`，`systemdb.AgentMessage` 与 `messageDTO` 增加 `error_message`（`omitempty`），前端 `AgentMessage` 类型同步。
  4. `toChatMessage` 用 `error_message` 走 D2 同一格式化函数；旧数据无详情自然回退到错误码映射文案，兼容历史记录。
- 备选方案「前端把映射文案与 message 拼接展示」被否决：两段文案语义重复且长度不可控；「只在实时路径修」被否决：刷新后退化，用户截图场景正是历史消息。

### D3 API 预览：条目行显式 `text-xs`

条目按钮（方法 + 路径行）补 `text-xs`，与分类行一致；摘要行本就 `text-xs` 不动。只改字号，不动 `font-mono`、颜色与布局。

### D4 弹窗：先复现定位，再审计固化

1. 复现群设置与计划确认弹窗的实际渲染宽度：以最新源码构建（`./build.sh`）后实测；若源码已一致而旧构建不一致，重新构建同步 `internal/web/dist` 即为修复，不捏造代码改动。
2. 全量审计 `SbModal` 调用方与任何绕过 `SbModal` 的 `DialogContent` 使用：列出每个弹窗的宽度档位、是否传 `minWidth`、是否固定高度。分档结论：云助手域一律默认 520；其余域保留现有数值，仅修正「同域同用途不同档」「私有 `Dialog` 外壳」「固定高度不写滚动」三类越规。
3. 用源码断言测试固化云助手弹窗约定（参照既有 `ui/tests/modal-input-layout.test.ts` 的按源码断言方式）：四个弹窗不得传 `maxWidth` / `minWidth`、不得出现固定高度类。

## Risks / Trade-offs

- [错误详情落库引入敏感信息] → 详情与实时 SSE error 帧同文案、同分类出口，截断 300；实时帧已面向同一用户暴露该文案，不扩大可见范围；不写审计、不写 logs 表。
- [旧 run 无详情，刷新后仍是笼统文案] → 属预期回退行为，spec 已覆盖；不做历史回填。
- [群任务失败路径与固定助手路径口径漂移] → 两条路径共用同一格式化函数，测试各补一条。
- [弹窗宽度实测与源码一致，无法复现用户截图] → 以最新构建实测为准并在实施记录说明；审计与防回退测试仍交付。

## 实施记录

### 与设计的偏差

- **D2 群协作路径**：`useAgentCollaboration` 源码中不存在独立的任务失败错误文本路径（无 `agentErrorText` / `errorMessage` 使用），群任务失败气泡同样经 `toChatMessage`（历史）与 `useAgentConversation`（实时）覆盖，无需额外改动。
- **D2 详情口径**：SSE error 帧的 `message` 来自 `agentbridge.ClassifyError(runErr).Message`（`agent_run_handler.go:145-148`），落库详情取同一分类结果的 `Message`（空则 `runErr.Error()`），与实时帧严格同源。截断用 `strutil.TruncateRunes(..., 300)` 而非字节截断，避免中文详情尾部乱码；`sys_agent_runs.error` 列语义由「分类码」变为「分类详情文案」，错误码仍写 `error_code` 列，`agentbridge` 全部测试保持通过（cron 测试用 fake finalizer，不经此路径）。
- **D2 前端格式化**：`agentRunFailureText` 对「与笼统运行失败同文的占位 message」做去重，避免输出「运行失败: 运行失败」；`toChatMessage` 的失败判定由 `error_code` 扩展为 `error_code || error_message`。

### 弹窗审计清单（3.2）

云助手域：`AgentTagModal` / `AgentGroupMembersModal` / `ThreadRenameModal` / `PlanConfirmDialog` 均复用 `SbModal` 且未传 `maxWidth` / `minWidth`，继承默认 520px，无 `h-[` 固定高度，无私有 Dialog 外壳——源码层面四者已一致，由 `ui/tests/agent-modal-size.test.ts` 固化。

其余域 `SbModal` 宽度（均为 `maxWidth` 唯一通道，无 `minWidth` 使用）：420 LoginModal；440 KvTtlModal；480 DocumentKvModal；520 显式 GoFuncVersionsModal，默认含 Databases、StarterLaunchModal、UserFormModal、McpServerModal、CreateProjectModal、CreateCollectionModal、SandboxCreateModal；640 CollectionImportModal、McpBuiltinServers；720 SettingsModal、FunctionTriggerModal、CronJobModal、CronJobRunsModal、TraceDetailModal、DocumentListModal 内层；760 BiWidgetEditor；880 S3PreviewModal、SqlWorkModal；900 SandboxDrawer、ViewCollectionModal；920 CollectionSchemaModal；960 GoFunctionModal、GoFuncTestModal、SchemaRowsModal、DocumentListModal。同域同用途档位一致（cronjob 全 720、gofunction 编辑器与试跑全 960），未修正任何数值。

高度：所有 `max-h-*` 使用均配 `overflow` 滚动（GoFuncVersionsModal 420px、CronJobModal 70vh、CronJobRunsModal / KvDetailModal 60vh、S3PreviewModal 56/58vh、SettingsModal 720px 上限）；`GoFuncTestModal` 的 `min-h-[520px]` 与 `S3PreviewModal` 的 `min-h-[240px]` 为内容最小高度而非固定高度。无「固定高度不写滚动」越规。

绕过 `SbModal` 的 `DialogContent` 仅 `DocsSearch.vue`（文档站 DocsLayout 的搜索框，`sm:max-w-2xl`，非控制台业务弹窗），保留现状。观察项（不在本变更修正）：`SettingsModal.vue:14` 传入的 `content-class` 不是 `SbModal` 已声明 prop，其生效路径存疑，建议后续单独核实。

### 实测结果（4.3，隔离实例 :18088，最新构建）

- **A 提示词按钮**：tag 总览 `[data-tag-prompt-index]` 按钮 computed `align-items=center`、图标 `marginTop=0px`，PASS。
- **B API 预览**：分类按钮与 API 条目按钮 computed `fontSize` 均为 `12px`，PASS。
- **C 弹窗**：群设置弹窗 `--sb-modal-max-w=520px`、computed `max-width=520px`，与 PlanConfirmDialog 同一 SbModal 默认档一致，PASS。当前源码与 `internal/web/dist` 构建产物一致（构建后 git 无 diff），未复现用户截图的宽度差异；防回退由 `agent-modal-size.test.ts` 固化。
- **D 运行失败**：无可用模型的实测项目触发真实 run 失败，SSE error 帧 `message=模型服务暂时不可用 / code=llm_upstream_error`；`messages` API 返回 `run_status=failed` + `error_code` + `error_message=模型服务暂时不可用`（落库透传成功）；浏览器消息流实际渲染「运行失败: 模型服务暂时不可用，请稍后重试」，PASS。另发现前置失败路径 `failRun` 原写入错误码字符串，已统一为可读详情「模型服务未配置」。
- **E2E 回归**：`tests/e2e/run.sh --only 02-agents,13-api-preview` 15/15 PASS（最新构建）。
- 范围说明：群协作 Plan 卡的任务「失败」标签不属于「运行失败」文案路径，未改动；`useAgentCollaboration` 无独立错误文本路径，实时与历史均经 `agentRunFailureText` / `toChatMessage` 覆盖。
- 环境清理：实测项目删除请求返回 404（隔离目录 `.session_tmps/sbui` 内残留一个测试项目，下次 `--fresh` 清除）；fixtures 已 down。
