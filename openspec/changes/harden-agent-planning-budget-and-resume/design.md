# Design

## Context

动机见 `proposal.md`。这里只记影响实现的事实与约束。

**预算链路**

- `internal/config/config.go:270` `defaultAgentMaxIterations = 12`，`validate.go:51` 限制 1–20；`EffectiveAgentMaxIterations()` 零值取 12。
- `internal/app/assemble_agent.go:83` 把该值塞进 `cloudagent.Runtime.MaxIterations`；`runtime.go:204` 兜底 8；CLI `cli/agent_loop.go:139` 兜底 12。
- 群侧预算是完全独立的一层：`group.Policy.MaxReplans`（0 → 2）、`engine_state.go:181 maxReplans()`、`SaveReplans` 已持久化。宿主 `internal/agentrun/group_engine.go` 构造 `group.Policy` 时**只填了 Confirm 与 FallbackAgent**，`MaxReplans` 从未赋值，所以永远走默认 2。
- `label 配置`（`systemdb.AgentTagConfig`）目前没有 replan 字段。

**续跑链路**

- `StartDirectRun`（`run.go:112`）只有 `RetryOfRunID`：`loadRetry` 强制目标 run 必须是 `failed`/`canceled` 且是 thread 最新 run；`historyWithoutUserTurn` 会把被重试 run 的**所有**消息（`m.RunID == retryOfRunID`）整体剔除，包括工具卡与部分正文。
- 前端 `retryLast`（`useAgentSender.ts:160`）清掉失败气泡后发 `retry_of_run_id`；`canRetry` 要求 `failedRunId` 非空，而 `failedRunId` 只在实时 `onError` 里赋值（`useAgentConversation.ts:219`），刷新后不会恢复。
- 群侧 `Resume`（`engine_control.go:243`）只在 `TurnInterrupted` 时复活轮次，`failed` 轮次直接 `return turn, nil`；任务层面只重置 `interrupted`/`blocked`。前端从未发送 `action: 'resume'`。
- 错误分类 `cloudagent/errors.go:ClassifyError` 输出 `Code`/`Message`，没有「是否可重试/可续跑」维度；`httpkit` 的 `sentinelErrorMappings` 也没有。

**群聊实现**

- `fence.decide`（`fence.go`）只在 `len(g.MemberIDs)==1 && 未 @人` 时规则短路，其余一律 `planner.Decide`。
- `Engine.brokerOf`（`engine.go:58`）用 `sync.Map` 缓存 broker，**全仓没有任何删除**；`Converge` 也不清理，长跑进程按轮次数线性泄漏。
- `collabGroupStore.TransitionTask`（`group_store.go:247`）每次任务状态变化都会 `updateRoute(...)` → `UpdateAgentTurnStatus(... version=version+1 ...)`，任务越多轮次版本涨得越快；前端 `confirmPlan` 用 `current.version` 做 `expectedVersion`，长轮次里几乎必然 `turn_conflict`。
- `Progress(tasks)` 返回 `summary = "N/M tasks"` 英文串，前端 `progressNote` 直接展示。
- `Monitor`：子 run 撞 `max_iterations` 时 `group_runner.go:162` 置 `NeedReplan`，但 `Policy.MaxReplans` 恒 2 且 `replan` 失败路径 `failTurn(ctx, turn, "replan_failed", err)` 把 `errReplanLimit` 的文本拼进 error_code 列。

**测试基础设施**

- `internal/testutil/fakellm` 支持按序号/关键字选剧本（`Script`/`Step`），可模拟超时（返回错误）、`max_iterations`（连续 tool_call）、非法 plan 输出。
- `internal/api/agenthttp/collab_e2e_test.go` 已有真实链路夹具（`newCollabEnvWithScripts`）与 `waitCollabTurnStatus`；`agent_e2e_usage_retry_test.go` 已覆盖 `retry_of_run_id`。

## Goals / Non-Goals

**Goals:**

- 让「长任务」在一次 run 内跑完的比例显著提升：预算按「轮数」而不是「工具数」计，且默认值与上限留出余量。
- 任何失败/中断都能在 UI 上一步继续，且续跑不重复副作用、不丢上下文。
- 简单消息不付规划成本；复杂消息仍然拿到依赖图。
- 修掉 broker 泄漏与轮次版本膨胀这两个会随使用时间恶化的缺陷。
- 新增的每条行为都有可执行的 Go / Vitest 用例。

**Non-Goals:**

- 不改变 `plan` 工具的 schema 形状与 `Decision` 字段（只加校验与提示）。
- 不做群任务并发（`Policy.Concurrency` 仍固定 1）。
- 不做 run 级断点续传（不持久化模型 token 流；续跑以落库的消息与工具卡为界）。
- 不改 `gocloudagent` 的四个嵌套模块边界，不引入新依赖。
- 不做「自动无限重试」：续跑必须是用户显式动作，cron 路径不自动续跑。

## Decisions

### D1 预算：三处口径统一到 36，上限放到 96

`defaultAgentMaxIterations` 12 → 36，`validateLLMAgent` 上限 20 → 96，`cloudagent.maxIterations()` 兜底 8 → 36，CLI 默认 12 → 36。

- 为什么是 36：典型多库多表排查一次 8–15 轮工具调用，加上失败重试与收尾，20 轮仍不够；36 给到约 2.5 倍余量，同时把最坏单 run 成本控在可接受区间（36 × 单轮 token）。
- 为什么上限 96 而不是不限：`agent_run_timeout` 默认 300s 是另一道闸；轮数无上限会让「模型空转」变成成本事故。96 ≈ 300s / 3s 合理调用间隔。
- 替代方案：按任务类型动态给预算（复杂任务给更多）。放弃，因为预算在 run 创建时就固定进 `ChatModelAgent`，动态调整需要改 eino 配置且难以解释。
- 达到上限仍是 `completed` + `error_code=max_iterations`，不改成 `failed`：语义是「做了一部分」，改成 failed 会让 cron 与统计误判。

### D2 群再规划预算由标签配置驱动，默认 4

`AgentTagConfig` 增加 `max_replans int`（`json:"max_replans,omitempty"`，0 视为默认）。`collabGroupMembers.Group` 组装 `group.Policy.MaxReplans` 时透传该值；负数为「关闭再规划」。`maxReplans()` 默认 2 → 4。

- 为什么放标签而不是全局配置：不同群的任务强度差异大（告警群一轮一条，研发群多步），按群配置更贴近实际；全局配置加一项会扩大 `config.yaml` 面。
- 为什么默认 4：一次 replan 通常因为「模型把任务拆错」或「工具失败换了路径」，试错 2 次偏少；4 次仍能被 `agent_run_timeout` 与总成本兜住。
- 预算耗尽不再塞进 `error_code` 文本：`replan(ctx,...)` 返回 `errReplanLimit` 时走新的 `replan_budget_exhausted` 错误码，人类可读原因放轮次 `error` 列或人工待办文案。

### D3 栅栏规则短路扩展

在 `fence.decide` 的模型分支之前插入 `ruleShortcut(in, g)`，命中即返回 `source=rule` 的决策：

1. 单成员群且未点名 → 现状保留；
2. 显式点名且去重后只有 1 个成员、未点名他人 → 直接派给该成员（现状是走模型，模型再产出同一条 dispatch，纯浪费一次调用）；
3. 只点名了当前人 → 直接派给该人；
4. 纯寒暄（`你好`/`您好`/`hi`/`hello`/`谢谢`/`在吗` 等前缀，且 ≤12 字）且群配置了可用兜底助手 → 派给兜底助手。

**短业务请求不短路**（这是相对初稿的修正）：第一版按「≤40 字 + 无多步词」把「统计对象文件」「列一下有哪些数据库」也交给兜底助手，实测在 `TestBuiltinTagScenarioReplies` 等内置场景 E2E 里直接路由错人（本该给 stats/object 助手的请求落到 database）。规则没有成员职责信息，无法判断「这个短语该谁做」，因此只有寒暄这种不含业务意图的句子才允许规则选人。

- 为什么用确定性条件而不是让模型判断「是否简单」：模型判断本身要一次调用，与目标矛盾；条件可测试、可解释。
- 为什么保留 `FallbackAgent` 作为寒暄的必要条件：没有兜底时「派给谁」仍是猜测，交给规划模型或澄清路径更安全。
- 替代方案：用小模型做二分类。放弃：多一条模型链路、多一份延迟与成本，且不可离线测试。

### D4 续跑用独立字段 `continue_of_run_id`，不重载 `retry_of_run_id`

新增 `DirectRunInput.ContinueOfRunID`；`StartDirectRun` 的校验：

- 目标 run 必须属于本 thread；状态 ∈ {`failed`, `canceled`, `completed`}；
- 不要求「必须是最近一次 run」（与 retry 不同：用户可能在失败后先重试过一次又失败，仍可对更早的 run 续跑）；
- `error_code` 属于不可续跑集合（`llm_auth_failed` / `llm_model_not_allowed` / `llm_not_configured` / `command_policy_unavailable`）时返回 `invalid_continue`。

历史装配：`historyWithoutUserTurn` 增加模式参数。`continue` 模式下**保留**目标 run 的 assistant 消息（正文 + `tool_calls_json`），并在末尾追加一条 system 语气的 user 指令（不是落库消息，只进 `RunRequest.UserText` 前缀）：

```
以下是上一轮中断前的进度。请从中断处继续，不要重复已经成功的工具调用。
已完成：<tool cards 摘要，单条 ≤300 字，总量 ≤4000 字>
```

- 为什么不用 `retry_of_run_id` 加 `mode`：两个字段的校验规则不同（最近一次 vs 任意一次），塞进一个字段会让 `loadRetry` 分叉成两套语义，错误码也难区分。
- 为什么不把工具卡重新注入成 `tool` role 消息：`RunRequest.History` 只承载 user/assistant，注入 tool 消息需要模型协议支持对应的 `tool_call_id` 配对，跨 run 不可靠；文本摘要更稳且可截断。
- 副作用风险：模型可能重复调用写工具。缓解：摘要里显式列出「已成功执行的写操作」，提示词要求不要重复；同时 `CommandPolicy` 的破坏性确认仍然生效（真正写操作要人工放行）。

### D5 错误增加 `retryable` / `resumable`

在 `cloudagent.RunError` 增加两个 `bool` 字段，`ClassifyError` 按类别填充：

| Code | retryable | resumable |
| --- | --- | --- |
| `llm_timeout` / `llm_rate_limited` / `llm_upstream_error` | true | true |
| `max_iterations` | true | true |
| `agent_thread_busy` | true | false |
| `llm_auth_failed` / `llm_model_not_allowed` / `llm_not_configured` | false | false |
| `command_policy_unavailable` | false | false |
| 其余 | false | false |

SSE `error` 帧增加 `retryable` / `resumable`（新增字段，不改既有字段）。前端据此决定按钮集合。

- 为什么放在 `RunError` 而不是前端硬编码错误码表：分类逻辑已经在后端（`ClassifyError` 是唯一出口），前端再维护一份必然漂移。
- 兼容性：新增字段属于向后兼容的加法，旧客户端忽略即可。

### D6 轮次版本只随轮次自身变化

`collabGroupStore.TransitionTask` 改为：

- 任务行：`UpdateAgentTask(status, error_code, result)`（仓库已有 `UpdateAgentTask`，带版本 CAS）；
- 结果文本：写 `sys_agent_tasks.reply_text` / `route.Results`，但**不**调用 `UpdateAgentTurnStatus`，因此不递增轮次 `version`。

`route.Results` 目前存在 `route_json` 里，单独改它也要写 `route_json` 列。方案：`UpdateAgentTurnResult(ctx, projectID, turnID, taskID, result)` 新增方法，只 `UPDATE sys_agent_turns SET route_json=?, updated_at=?`（不碰 `version`）。

- 为什么不在任务行里存结果：`sys_agent_tasks` 没有 result 列（现有 `reply_text` 只给人工任务）。加列要迁移，且 result 是展示数据。
- 版本不涨的副作用：并发 `SaveDecision` 与 `TransitionTask` 同时写 `route_json` 会丢更新。缓解：`collabGroupStore` 已有 `s.mu` 串行化全部写操作；单进程单写实例是该项目的既有前提（AGENTS.md §1）。

### D7 broker 生命周期

- `Engine.execute` 的 `defer` 里，在 `reg.release` 之后判断轮次是否终态，终态则 `e.brokers.Delete(turn.ID)`；
- `Convoked`/`Converge` 清理：对 `brokers` 中不在 registry 且已终态的轮次执行 `Delete`；
- `broker.finish` 之后允许被重新创建（`brokerOf` 惰性建），订阅者重新连到已终态轮次时由 `subscribe` 从库里读 end 帧。

- 风险：删除后仍有 SSE 订阅者。`broker.finish` 已把 `end` 推给所有订阅并清空 `subs`，删除对象只是释放内存；活着的订阅持有自己的 `subscription` 指针，不受影响。

### D8 简单计划不造步骤 / 单助手不强制规划

- `Normalize`：`complexity=simple` 时清空 `Steps`（现有 `validateComplexSteps` 只校验 complex）。这样模型多写了步骤也不会被拒。
- `plan` 工具描述改为「多步、有依赖、或需要用户确认执行方案时才调用；单步查询不要调用」，平台提示词（`internal/agentbridge/modules.go` 的 `platformBasePrompt`）删掉任何「每次先 plan」的暗示（当前没有显式要求，但 `planDescription` 的 "BEFORE doing the work" 需要软化）。
- 群 Planner 提示词：`simple` 时明确「不要填 steps、不要编造分工」。

### D9 UI 三态与折叠

- `ConversationView` 的失败块：把单一「重试」按钮换成按 `retryable`/`resumable` 渲染的按钮组；错误对象需要在 `ChatMsg` 上传 `code`/`retryable`/`resumable`（新增可选字段，历史消息从 `error_code` 推断）。
- `AgentPlanCard`：新增 `collapsed` 计算 — `complexity !== 'complex' && !confirmState` 时默认折叠；折叠态只留目标 + 进度条 + 计数；展开状态存组件内 `ref`，不持久化。
- 字号：`text-[10px]` → `text-xs`（12px）；`text-[11px]` → `text-xs`。风险徽标走 `t('components.agentWorkspace.risk.*')`。
- 「继续本轮」按钮放在 `AgentManager` 的会话底部（与 `iterationLimited` 提示同一容器），点击 `collab.resume()`。
- `syncTasks` 之后若 `turn.status ∈ {failed, interrupted}`，恢复底部入口；`useThreadNavigation.resumeActiveRun` 的 `running` 列表加入 `failed`/`interrupted` 用于触发快照刷新（但不自动 resume）。

### D10 测试矩阵

Go（`gocloudagent` 内，`GOWORK=off`）：

- `cloudagent`：预算默认 36、`max_iterations` 落 `completed` + code、`retryable`/`resumable` 表驱动。
- `plan`：simple 带步骤被清空；工具描述文本断言。
- `group`：`ruleShortcut` 四种命中 + 不命中；`MaxReplans` 从 Policy 生效；预算耗尽错误码；broker 终态后被删除；`TransitionTask` 不让轮次版本增长。

Go（根模块）：

- `internal/config`：默认 36、上限 96 边界。
- `internal/agentrun`：`continue_of_run_id` 校验矩阵、历史保留、不可续跑错误码；`Resume` 支持 `failed`。
- `internal/api/agenthttp`（fakellm）：超时 → 续跑成功；简单消息不产生规划请求（断言 `fakellm.RequestCount()`）；轮次版本在任务推进后不变；`resume` 恢复 failed 轮次。

前端（Vitest）：

- `useAgentConversation`：`onEnd('max_iterations')` + 新 run 帧语义；错误对象带可续跑标记。
- `useAgentSender`：`continueLast` 发 `continue_of_run_id`；无 `resumable` 时不显示继续。
- `AgentPlanCard`：simple 折叠 / complex 展开 / 风险中文。
- `AgentManager`：failed 轮次显示「继续本轮」，点击调用 `act({action:'resume'})`。

E2E（`tests/e2e/cases/02-agents`）：新增 `09-continue-after-failure.sh`、`10-plan-collapsed.sh`。

## Risks / Trade-offs

- [续跑重复副作用] → 提示词要求不重复已成功写操作 + 破坏性命令仍需人工确认；续跑入口只对可续跑错误开放。
- [规则短路误判「简单」] → 词表 + 40 字阈值 + 只在高置信条件（单成员/单点名/有兜底）下生效；误判由再规划兜底。
- [轮次版本不再随任务递增，可能丢结果写] → 单写实例 + `collabGroupStore.s.mu` 串行化；新增 `UpdateAgentTurnResult` 只改 `route_json`。
- [预算提到 36 抬升单 run 成本] → 96 硬上限 + `agent_run_timeout` 300s 双闸；文档与 `config.example.yaml` 注释说明成本口径。
- [新增 SSE 字段破坏旧客户端] → 纯加法字段，旧客户端忽略；`route_docs.json` 同步说明。
- [broker 删除后并发订阅] → `finish` 先推 end 再清 subs，删除只影响已无订阅的对象；重新订阅走库里 end 帧。
- [标签新增 `max_replans` 与旧配置不兼容] → 缺省 0 视为默认 4，旧数据无需迁移。

## Migration Plan

1. 先合后端默认值与校验范围（配置兼容：已有 `config.yaml` 写了 12 的实例仍按 12 跑，但可调高到 96）。
2. 再合群侧（`MaxReplans` 接线、规则短路、broker、版本语义）。轮次版本语义变化需要前后端同版本发布；单独升级后端会让旧前端在长轮次里更频繁 `turn_conflict`（可刷新恢复，不阻塞）。
3. 最后合前端入口与折叠。前端旧版本对新 SSE 字段无感。
4. 回滚：所有改动都是加法（新字段、新错误码、新动作取值的扩展），回滚只需回退二进制与前端包；`sys_agent_turns` 不需回滚数据。

## Open Questions

- 单 run 成本上限是否需要在项目配额里按「轮数」单独计量（当前按 token）。可后续用 `usage` 数据评估，不阻塞本次。
- `agent_run_timeout` 默认 300s 是否要随预算 36 一起放宽到 600s。暂不放宽：300s 已覆盖绝大多数 36 轮调用；放宽会拉长失败反馈时间。若真实现场频繁出现 `timeout`，再单独评估。
