# Proposal

## Why

真实浏览器验收发现，协作任务的子 run 续接存在首帧前竞争：前端收到 `task.running + run_id` 后立即订阅，但事件环可能尚未建立，续接被误判为 `stream_gap` 并关闭，导致正文和工具卡只在轮次结束后批量刷新。与此同时，子 run 的 `timeout` 会被覆盖为普通 `error`，固定助手前端又把 `end(timeout)` 显示为完成；未收到 `tool_result` 的工具卡在实时与历史路径都可能永久停留在执行中，误导用户判断任务状态。

## What Changes

- 在发布子 run 的 `run_id` 之前初始化其事件环，保证前端立即续接时能回放首帧并继续订阅；已有事件被淘汰或游标缺口仍按原规则返回 `stream_gap`。
- 保留子 run 的 `timeout` 结束原因，不再被普通 `error` 覆盖；固定助手与协作会话均把超时显示为可重试、可继续的失败，而不是完成。
- 为工具卡增加明确的超时、取消和中断收尾：run 或轮次结束时，仍未收到结果的生成中、待执行、执行中、待确认卡必须脱离执行态；历史消息按 run 终态做同样收敛。
- 工具卡的终态展示与折叠只覆盖成功、失败、超时、取消和中断；`stream_gap` 等续接错误不得被误当成 run 的业务终态。
- 补充首帧前续接、超时透传、实时/历史工具卡收尾和浏览器长任务回归。

不在本次范围：上下文压缩、生成期心跳策略调整、事件请求轮询去重、目录错误治理、run start 日志字段补全、自动滚动算法调整。`fix-agent-conversation-auto-scroll` 保持独立，待本变更恢复真实流式链路后再完成其浏览器验收。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `agent-collaboration`：明确子 run 首帧前续接、超时原因透传与工具事件终态的服务端契约。
- `console-ui`：明确云助手超时提示及实时/历史工具卡的终态展示契约。

## Impact

- 后端：`internal/agentrun/group_runner.go` 及相关事件环、协作测试；不改变公开路由、API 错误形状或 SSE 帧结构。
- 前端：`useAgentConversation`、`useAgentCollaboration`、`utils/tool-cards.ts`、`utils/chat-messages.ts`、`AgentToolCard.vue`、中英文语言包及相关测试。
- 验收：后端定向测试、前端测试与构建、真实浏览器长任务，以及原自动滚动变更的剩余验收。
- 不新增依赖，不修改数据格式与配置结构。
