# Proposal

## Why

控制台存在四处体验不一致：云助手标签总览的提示词按钮图标与文字未垂直居中；对话中运行失败只显示「运行失败」四个字，用户无法得知失败原因，且刷新后历史消息只剩错误码映射的笼统文案；API 预览左侧分类（`text-xs`）与 API 条目（继承默认字号）字号不一；云助手「群设置」等弹窗的宽高观感与 Plan 确认弹窗不统一，缺乏全量审计。这些问题都已被用户实际截图反馈，需要一次收敛。

## What Changes

- **提示词按钮垂直居中**：`AgentTagOverview` 的提示词卡片按钮改为图标与文字垂直居中对齐，多行标题仍保持可读。
- **运行失败携带具体错误**：对话中的失败提示统一为「运行失败: <具体错误>」格式。实时 SSE 路径在已知错误码命中映射文案时也保留后端返回的具体错误信息；历史消息路径由后端在 run 收尾时把脱敏、截断的错误详情写入 `sys_agent_runs.error`（既有列，无表结构变更），消息列表查询与 DTO 透传该详情，前端刷新后同样能展示「运行失败: <具体错误>」。无详情时回退现有错误码映射文案。
- **API 预览侧边栏字号统一**：分类行与 API 条目（方法 + 路径）使用同一字号。
- **弹窗尺寸统一与审计**：云助手域弹窗（群设置 `AgentTagModal`、群成员 `AgentGroupMembersModal`、会话重命名 `ThreadRenameModal`、计划确认 `PlanConfirmDialog`）统一复用 `SbModal` 默认 520px 最大宽度，定位并消除实际渲染差异；同时全量审计其余 `SbModal` 调用方的 `maxWidth` / `minWidth` / 固定高度，形成明确的分档结论并修正越规调用。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`: 新增云助手运行失败错误展示、云助手弹窗尺寸统一、列表与控件视觉一致性三条需求。

## Impact

- 前端：`ui/src/components/agent/AgentTagOverview.vue`、`ui/src/pages/ApiPreview.vue`、`ui/src/utils/agent-errors.ts`、`ui/src/utils/chat-messages.ts`、`ui/src/composables/useAgentConversation.ts`（及群协作对应错误路径）、`ui/src/services/types/agent.ts`、`ui/src/locales/{zh-CN,en-US}.ts`、云助手各弹窗组件与其余 `SbModal` 调用方。
- 后端：`internal/agentrun/run.go`（run 收尾写入脱敏错误详情）、`internal/systemdb/agent_runs.go` / `agent_threads.go`（状态更新与消息列表查询补列）、`internal/api/agenthttp/agent_dto.go`（消息 DTO 增加错误详情字段）。只读查询扩展与响应新增可选字段，不改公开 API 路径、错误形状与 SSE 帧格式。
- 错误详情为后端自由文本，前端不翻译；落库前必须脱敏并截断（沿用 cron 错误文本 300 字符口径），不得引入密钥、SQL 参数或 LLM 正文泄漏。
- 不新增依赖；前端补组件与工具测试，后端补消息列表错误详情透传测试。
