# Proposal

## Why

云助手在真实使用里暴露出三类同源问题：**预算太紧**、**断了不能接着做**、**简单任务也要先规划**。

1. 模型调用轮数上限 `llm.agent_max_iterations` 默认 12、配置校验上限 20，长任务几乎必然撞上限；群轮次的再规划预算在宿主侧从未接线（`group.Policy.MaxReplans` 永远是 0 → 取默认 2），一次失败就耗尽。
2. run 失败（典型是 `llm_timeout`「模型响应超时，请稍后重试」）后，UI 只有「重试」一个入口，且重试会把被重试 run 的**全部消息（含工具卡片与部分正文）丢弃**重来；群轮次 `failed` 状态无法 `resume`（`Resume` 直接返回），前端也从未调用 `action=resume`，服务重启后的 `interrupted` 同样没有恢复入口。
3. 协作群每条消息都无条件走 Planner 模型决策（只有单成员群短路），「你好」「列一下表」这类简单请求也要付一次规划调用的钱与延迟；单助手的 `plan` 工具又被提示词要求「先 plan 再干活」，白耗一轮预算。

顺带修掉几个确定的实现缺陷：`group.Engine.brokers` 只写不删（每个轮次永久驻留一个 broker）、任务状态每次变化都让轮次 `version+1` 从而导致前端 `expected_version` 失配报 `turn_conflict`、失败/中断态在 UI 上没有任何可执行的下一步。

## What Changes

**预算（A 组）**

- `llm.agent_max_iterations` 默认 12 → **36**，校验范围 1–20 → **1–96**；`cloudagent.Runtime.maxIterations()` 兜底 8 → 36；CLI 默认 12 → 36。三处口径统一。
- 群轮次再规划预算：`group.Policy.MaxReplans` 默认 2 → **4**，并由宿主从标签配置 `max_replans` 接线（缺省 4，负数关闭）；`SaveReplans` 已在，补上「预算用尽」的可读错误码 `replan_budget_exhausted`。
- 栅栏单次决策限时 `FenceTimeout` 20s → 45s，并区分「栅栏超时」与「模型输出非法」（`routing_failed` 不再吞掉原因）。
- **BREAKING**（行为语义）：达到轮数上限时的文案从「已达上限」改为「本轮预算用尽，可继续」；`end.reason=max_iterations` 的 run 落库状态从 `completed` 改为 `completed` 但带 `iteration_limited=true` 标记（供 UI 区分「做完了」与「做了一半」）。

**续跑（B 组）**

- 新增 run 级续跑：`POST /agent-threads/:id/runs` 支持 `continue_of_run_id`（与既有 `retry_of_run_id` 并存，语义不同）。续跑**保留**被续 run 的 tool cards 与部分正文作为历史，并追加一条「继续未完成的剩余步骤」指令，不重跑已成功的工具调用。
- `retry_of_run_id` 保持不变（失败即重来），但重试时保留被重试 run 的**工具结果文本**（丢弃正文，保留 `tool_calls` 摘要）以避免重复副作用。
- 错误分类补 `retryable` / `resumable` 标记：`llm_timeout` / `llm_rate_limited` / `llm_upstream_error` / `max_iterations` 为可续跑；`llm_auth_failed` / `llm_model_not_allowed` / `command_policy_unavailable` 不可续跑（续跑只会再失败）。
- 群轮次：`Resume` 支持 `failed` 与 `blocked` 任务重置（`turnReviveTransitions` 已允许 `failed→running`，但任务重置缺失）；`resume` 动作补 `interrupted` 之外的 `failed` 支持。
- 前端：`action: 'resume'` 接线（当前完全未调用）；失败气泡给「继续」（可续跑时）与「重试」（总是）两个入口；刷新会话后从最近一次 run 恢复可续跑状态。

**简单任务不规划（C 组）**

- 栅栏规则短路扩展：单成员群、显式 `@` 单一成员、文本长度 < 阈值且无多步标记（「然后」「再」「分别」「A 和 B」等）、以及纯寒暄/单一名词短语 → 直接规则派发，不调 Planner。
- Planner 提示词收紧：`complexity=simple` 时禁止填 `steps`，`dispatches` 允许为空（单助手），避免模型为「简单」也造步骤。
- 单助手 `plan` 工具描述改为「多步 / 有依赖 / 需确认时才调用」；平台提示词不再要求「先 plan 再干活」。
- 多成员群的 Plan 卡默认折叠，只在 `complexity=complex` 或需要确认时展开。

**群聊实现优化（D 组）**

- 修复 `Engine.brokers` 无回收：轮次终局后删除 broker；`Converge` 同时清理僵尸 broker。
- 修复任务状态变更让轮次版本膨胀：`TransitionTask` 不再无条件 `updateRoute` 递增 `version`，改为只更新结果列；计划确认的乐观锁改为「轮次版本 + 确认状态」双校验，避免 `turn_conflict` 误报。
- `Progress` 的 `summary` 从英文 `"N/M tasks"` 改为结构化字段（`done` / `total`），文案由前端 i18n。
- `taskJSON` 增补 `error_code` 的可读映射与 `attempt`，并让 `risk` 在 UI 侧映射为中文。

**UI（E 组）**

- 计划卡：`text-[10px]` → `text-xs`（移动端可读）；风险与状态走 i18n；单助手 simple 计划折叠为一行摘要；失败任务行给「重试这一步」与「继续本轮」。
- 轮次级错误（`turn.error_code`）在会话底部渲染为可操作提示条（重试 / 继续 / 新建会话）。
- 子 run 撞轮数上限时也显示「可继续」提示（当前只有单助手会话显示）。
- `interrupted` 轮次在会话底部给「继续本轮」按钮（调用 `action: 'resume'`）。

**测试（F 组）**

- 补充云助手场景用例：预算边界、续跑保历史、简单任务不调 Planner、栅栏超时、轮次版本不再膨胀、broker 回收、失败/中断恢复、UI 三态与按钮可见性。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `agent-collaboration`：模型调用预算默认值与上限、再规划预算与错误码、栅栏规则短路（简单任务不规划）、run 续跑语义、失败/中断恢复、轮次版本与 broker 生命周期、进度摘要结构化。
- `console-ui`：失败与中断的可执行入口（继续 / 重试 / 继续本轮）、迭代上限提示扩展到群轮次、计划卡可读性与 i18n、单助手 simple 计划折叠。

## Impact

- 受影响代码：
  - `gocloudagent/cloudagent/{runtime.go,runtime_wrapup.go,errors.go}`（预算兜底、收尾文案、错误可续跑标记）
  - `gocloudagent/cli/{agent_loop.go,config.go}`（默认轮数）
  - `gocloudagent/plan/{prompt.go,schema.go,tool.go,validate.go}`（simple 不造步骤、工具描述、确认策略）
  - `gocloudagent/group/{engine.go,engine_exec.go,engine_control.go,engine_state.go,state.go,broker.go,scheduler.go,types.go,fence.go}`（broker 回收、版本、Resume、规则短路、进度结构）
  - `internal/config/{config.go,validate.go,config_agent_types.go}`（默认值与校验范围）
  - `internal/agentrun/{run.go,turn.go,group_store.go,group_engine.go,plan_tools.go,errors.go}`（续跑、Resume、标签策略接线）
  - `internal/systemdb/agent_collab.go`（任务状态更新不递增轮次版本）
  - `internal/api/agenthttp/{agent_run_handler.go,collab_handler.go,agent_dto.go}`、`internal/api/route_docs.json`（新字段与动作的描述，路径不变）
  - `ui/src/composables/{useAgentConversation.ts,useAgentSender.ts,useAgentCollaboration.ts,agent-collab-plan.ts}`、`ui/src/components/agent/{ConversationView.vue,AgentPlanCard.vue}`、`ui/src/pages/AgentManager.vue`、`ui/src/locales/{zh-CN,en-US}.ts`
- 不改变：公开 API 路径、错误信封形状、SSE 帧类型集合；`gocloudagent` 四个嵌套模块仍不 import 根模块；系统库只读；不新增第三方依赖。
- 配置：`llm.agent_max_iterations` 默认 36、上限 96（写死在 `config.yaml` 的实例不受默认值影响，但超过 96 会被校验拒绝）；新增标签配置 `max_replans`（缺省 4）。
- 数据：仅 `sys_agent_runs` 增加 `iteration_limited` 语义（复用既有 `error_code` 列存 `max_iterations`，不新增列）；`sys_agent_turns` 版本语义变化会改变前端乐观锁的期望值，需要前后端同版本发布。
