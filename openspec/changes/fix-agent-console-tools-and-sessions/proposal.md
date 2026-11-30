# Proposal

## Why

控制台云助手目前有三条会直接阻断任务的断链：Logs 技能引导模型调用了 CLI 不存在的 `log stats`，日志检索又不接受常用的 `--since`；协作会话切换后残留前一会话的运行状态，使新会话无法恢复订阅或继续发送；空会话快捷入口没有按群职责区分，统计入口也没有落到已经具备图表能力的数据浏览页。

## What Changes

- 补齐只读 `simplebase log stats`，复用现有 `GET /logs/stats`，支持按级别等维度统计；为 `log search` 增加 `--since` 时间下界并透传到现有 `from` 查询参数，同步更新 Logs 技能示例、命令清单与只读判定。
- 修正协作会话的前台状态隔离：切换会话只断开旧订阅、不取消后台轮次，同时清理旧会话对 `sending`、任务、确认和幂等键的占用；进入新会话后可独立发送或恢复自己的轮次，旧事件不得写入新会话。
- 让空会话欢迎页按当前内置群和固定助手展示不同快捷入口：定时群覆盖创建任务、现有任务与运行记录，告警群覆盖日志检索与统计；统计群提供打开数据浏览页生成统计图表的入口，而不是让 Agent 宣称能直接操作前端图表。
- 保持提示词点击只填草稿、不自动发送；数据浏览动作只进行控制台内路由跳转。沿用进行中的群上下文欢迎页改造，不重复实现群成员解析或另建一套标签映射。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `dev-experience`: 扩展只读日志 CLI 契约，要求检索时间参数与统计命令和现有 HTTP API 语义一致，并保持统一输出信封、退出码及技能文档一致。
- `agent-collaboration`: 明确多个协作会话后台并行时的前台隔离与恢复要求，会话切换不得取消后台轮次、复用错误幂等键或阻塞其他会话。
- `console-ui`: 扩展云助手空会话引导契约，要求快捷入口随群职责变化，并将统计图表动作对接到现有数据浏览工具。

## Impact

- 影响 `internal/sbcli`、`packages/go-sdk` 的日志只读方法、`internal/agentbridge/agentskills/simplebase` 的 Logs 文档及相关测试；不新增 HTTP 路由、不改变错误信封或权限边界。
- 影响 `ui/src/composables/useAgentCollaboration.ts`、会话导航与流式状态测试；后端轮次状态机、SSE 帧格式和会话内幂等规则保持不变。
- 影响 `AgentWelcome`、`AgentManager`、必要时 `AgentTagOverview`、中英文语言包和欢迎页测试；复用现有 `/console/data` 路由及数据看板，不新增依赖或图表后端。
