# Design

## Context

`collabGroupRunner.RunTask` 当前先经 `OnRunID` 让轮次发布 `task.running + run_id`，随后才向 run 事件环写入首个 `run` 帧。前端 `useAgentCollaboration` 在任务帧到达时同步调用 `attachRun`；若订阅先于首帧，`runEventHub.replay` 对不存在的缓存返回 `gap=true`，前端收到 `stream_gap` 后关闭该子 run，不再为同一任务重连。

同一收尾路径先用 `result.Reason` 得到结束原因，随后在任何 `runErr != nil` 时改写为 `error`，因此丢失 `timeout`。固定助手 `useAgentConversation` 又将除 `canceled` 外的所有 `end` 原因归为 `done`。协作子 run 的 `onEnd` 当前只关闭连接，轮次 `onEnd` 也只刷新和清理，均不收敛未完成的工具卡。历史转换直接采用持久化的 `tool_calls`，若 run 在工具结果前失败，卡片会恢复成执行中。

## Goals / Non-Goals

**Goals:**

- 消除 `run_id` 已发布但事件环尚不可订阅的确定性竞态，并保持真实缓存缺口的 `stream_gap` 语义。
- 让结束原因从后端子 run 到固定助手、协作气泡保持一致。
- 用同一套规则收敛实时与历史的未完成工具卡，且不把续接故障误当成业务终态。
- 为多条子 run 的内容帧保留明确归属，避免迟到的旧连接帧写入新任务。

**Non-Goals:**

- 不改变 SSE 帧结构、公开路由、持久化消息格式或 run 状态机。
- 不为没有收到结果的调用伪造工具输出，也不把中断调用标记为成功。
- 不处理上下文压缩、心跳周期、轮询去重和目录错误等独立治理项。

## Decisions

### D1 发布 run_id 前先写入 run 帧

在 `collabGroupRunner.RunTask` 成功创建 run 行后、调用 `OnRunID` 前，将现有 `AppendEvent(run)` 前移。这样订阅方一旦看到 `run_id`，事件环必已有首帧；`ReplayRunEvents` 和 `replay` 的缺口判定无需放宽。

备选方案是订阅时若 run 行为 running 就自动建空缓存，或在 `stream_gap` 后由前端重试。前者需要把持久化状态引入事件环并区分“尚未初始化”和“已淘汰”，后者会隐藏顺序问题并增加重试风暴，均不采用。

回归测试在 `OnRunID` 回调内同步调用 `ReplayRunEvents`，断言能取得 `run` 帧、`live=true`、`gap=false`，再验证后续 token 可订阅。既有淘汰与游标缺口测试保持通过。

### D2 保留运行层给出的结束原因

`collabGroupRunner` 仅在取消时强制使用 `canceled`；其他错误仅在原因为空或普通 `stop` 时回退为 `error`，不得覆盖 `timeout` 等具体原因。run 落库仍由既有 `finishRun` 分类并保存 `llm_timeout`，不新增持久化状态。

### D3 工具卡收尾集中到共享纯函数

在 `ui/src/utils/tool-cards.ts` 增加纯函数，接收卡片数组和结束原因，仅转换 `generating` / `pending` / `running` / `awaiting_confirm` / 无状态且无结果的卡片：

- `timeout` → `timeout`
- `canceled` → `canceled`
- 其他 run/轮次终止原因 → `interrupted`
- 已有 `success` / `error` 结果及其他终态保持原引用与内容

该函数只处理已确认的业务终态，不接受 `stream_gap` 等传输错误作为输入。固定助手、协作实时流和历史转换都复用它，避免三处状态口径漂移。

### D4 固定助手把 timeout 映射为可恢复失败

`useAgentConversation` 在所有 `end` 上先收敛未完成卡片。`timeout` 时设置 `phase=error`，以现有 `agentRunFailureText({code:'llm_timeout'})` 生成气泡与状态文案，同时记录 `failedRunId`、`errorCode=llm_timeout`、`retryable=true`、`resumable=true`；仍调用既有 `handlers.onEnd` 完成列表刷新。其他原因保持现有 `done` / `canceled` / `max_iterations` 语义。

### D5 协作子 run 按连接显式归属并独立收尾

`contentHandlers` 增加可选的固定 run 作用域；`attachTaskRun` 创建的处理器始终按该连接的 `runId` 找 runtime，不再依赖可被其他连接改写的全局 `currentRunId`。轮次主流仍使用帧上下文。

子 run `onEnd(reason)` 先收尾对应 runtime 的工具卡；`timeout` 同时把对应任务气泡标为 `llm_timeout` 的可重试、可继续失败，然后关闭连接。轮次 `onEnd` 对仍未结束的 runtime 以 `interrupted` 兜底收尾，再关闭连接和刷新历史。子 run `onError` 只处理连接生命周期，不凭 `stream_gap` 改写业务终态。

### D6 历史恢复复用同一终态规则

`toChatMessage` 根据 `run_status` 与 `error_code` 推导 `timeout` / `canceled` / `interrupted`，并调用 D3 的纯函数。该转换只在读取时发生，不回写数据库，因此旧消息无需迁移。

`AgentToolCard` 将 `running` 改为显式枚举非终态，不再用“非 pending/generating/awaiting_confirm”推导执行中；成功、失败、超时、取消和中断均可折叠且默认折叠。新增状态文案同时写入 `zh-CN.ts` 与 `en-US.ts`，沿用语义颜色。

## Risks / Trade-offs

- **首帧前移后，后续任务初始化仍可能失败并留下空事件环** → 既有无 end 空闲 TTL 会清理；只有 `OnRunID` 发布后才需要保证续接可用。
- **轮次兜底可能先于迟到的子 run end 执行** → 先将未完成卡标为中断；后续真实成功结果不得覆盖已经持久化的终态，轮次结束后仍以历史快照为最终事实来源。
- **超时属于失败但可继续，与 max_iterations 的非失败提示不同** → 复用现有错误码映射和恢复入口，不合并两种语义。
- **浏览器测试中的真实工具可能因项目数据或环境失败** → 验收优先使用无副作用的日志工具；即使工具失败，也必须验证卡片进入中断终态，而不是把失败环境当作跳过验收的理由。

## Migration Plan

无数据或配置迁移。按后端定向测试、前端定向测试、全量门禁、真实浏览器长任务的顺序验证；若出现问题，可分别回退事件初始化顺序和前端终态展示，不涉及持久化兼容。
