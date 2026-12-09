# 追加分析：线程 `b41c8596` 执行日志（2026-12-07）

> 本文件是**追加**材料，只做记录与分析，不修改 `proposal.md` / `design.md` / `tasks.md` 以及 `specs/console-ui/spec.md` 的既有内容。
> 既有变更的根因是读源码推断的（当时没有日志）；本文件用真实运行日志做验证，并记录源码未覆盖的新问题。

## 1. 数据来源

- 线程：`b41c8596-eeea-4c18-a593-8a54745cac8d`（云助手 `general` 模块，agent `36651e84…`）
- 日志：`gocloudagent` / `llmgateway` / `systemdb` / `perf_stage` 服务端结构化日志，覆盖 10:54–11:08（UTC+8）
- 模型：`provider_default` → `deepseek-ai/DeepSeek-V4.1-Flash`
- 日志本身没有任何 `WARN` / `ERROR` 级别记录；问题全部出现在**运行生命周期**与**结束态**上

## 2. 运行时间线（三次 run 全部以 `timeout` 结束）

| run | 开始 | 结束原因 | 时长 | tool_calls | prompt_tokens | completion_tokens |
| --- | --- | --- | --- | --- | --- | --- |
| `59f560b8` | 10:54:37 | `timeout` | 300002ms | 27 | 346381 | 16398 |
| `4053cc67` | 11:05:18 | `timeout` | 99323ms | 13 | 58783 | 2664 |
| `061ef410` | 11:07:18 | `timeout` | 300002ms | 24 | 589773 | 22418 |

- 300s 是默认上限：`internal/config/config.go` 的 `defaultAgentRunTimeout = 300 * time.Second`，`EffectiveAgentRunTimeout()` 零值兜底 300s。
- `4053cc67` 的 99.3s 说明该环境显式配置了更短的 `llm.agent_run_timeout`（约 100s），不是代码默认值。
- 三次都在**仍在工作时**被掐断：`finishRun` 的 `assistant` 字段保存了半截回答（内容以引用形式落库，如 `520:c832e25da3a85d15`）。

## 3. 对既有根因的日志验证

既有 proposal 的主因是「`stick` 被程序化滚动误判为 false」。日志侧可以解释这类页面为什么频繁触发：

- 单次 run 内 27 次工具调用、连续 token 流与多张工具卡交替出现，内容高度在很短时间内连续跳变，远超 80px 阈值；
- 工具卡完成后的自动折叠、`details` 自动展开、`AgentMarkdown` 异步渲染代码块，都在 `followKey` 不变的情况下改变高度（对应既有 proposal 第 3 条）；
- 运行被 `timeout` 掐断时，最后一次数据变化之后页面再无新内容，若此时 `stick` 已被误置为 false，「跳到最新」就成了唯一出口——这与用户反馈的「agent 在跑但页面不滚动」现象一致。

## 4. 新发现（既有 openspec 未覆盖）

### N1 超时被当成「正常结束」，用户看不到任何提示

- 后端 `gocloudagent/cloudagent/runtime.go` 的 `finishRun`：只有 `max_iterations` 与 `length` 会往 `result.Content` 追加提示；`timeout` 分支只设置 `Reason = "timeout"` 并返回 `context.DeadlineExceeded`，**不追加任何说明**。
- 前端 `ui/src/composables/useAgentConversation.ts` 的 `onEnd`：仅对 `canceled`（置 `canceled`）和 `max_iterations`（置 `iterationLimited` + `resumable` + `retryable`）特判；`timeout` 直接走 `phase = 'done'`。
- 结果：回答半截中断，气泡无错误标识、无「继续/重试」按钮，用户只会认为「模型答到一半不说话了」。日志里三次 run 全是这个状态。

### N2 工具卡会永久停在「运行中 Ns」

- 状态机 `ui/src/utils/tool-cards.ts` 只有 `generating / pending / running / success / error / awaiting_confirm`，**没有「中断/超时」终态**。
- `ui/src/components/agent/AgentToolCard.vue` 的 `running = !tool.content && status ∉ {awaiting_confirm, pending, generating}`，因此只要没有结果内容就一直算运行中，且 `progressSecs` 取 `duration_ms`（由心跳更新），流断后定格。
- 日志可对账：`Xs48ZIBd.txt` 中「tool call」29 条 vs「tool result」27 条 → 有 2 个调用在超时时刻没有结果；`4053cc67` 的 `tool_calls: 13` 也小于实际出现的调用数。
- 用户的直观感受就是「工具一直在跑」，与 N1 叠加。

### N3 上下文膨胀 + 重试正反馈，导致必然再次超时

- 连续两次 run 的 `prompt_tokens`：346381 → 589773（+70%），`completion_tokens` 也在上涨。
- 超时后用户重发，历史里又多了半截回答与全部工具结果，下一轮 prompt 更大、耗时更长，再次撞 300s 上限。日志里 11:06:58 超时 → 11:07:18 立刻重发即为该循环。
- 目前没有历史裁剪/摘要压缩的有意识策略，`reason` 也不是 `max_iterations`，所以连 `WrapUpNotice` 兜底都不会触发。

### N4 长静默期完全没有日志/心跳证据

- 11:05:58 最后一个 tool result → 11:06:42 下一次事件，中间 **44 秒无任何日志行**；这 44s 正是 LLM 生成长回答的时段。
- 工具有 `onToolProgress` 心跳，模型生成阶段没有等价心跳日志，导致：① 前端只能显示 thinking 计时，用户无法区分「在生成」与「卡死」；② 排障时无法从日志判断流是否存活。

### N5 事件轮询存在重复查询

- 单次 `GET /v1/projects/:projectID/agent-runs/:runID/events` 请求内出现 **4 次 `systemdb read list_cloud_agents`（每次 rows=8）**，间隔仅几毫秒。
- `GET /v1/projects/:projectID/agent-runs/active` 的 `auth` 阶段耗时 19.454ms（`auth_flight_load` 19.311ms），说明鉴权缓存未命中时轮询代价明显。
- 多标签页/多组件同时轮询时这些成本会成倍放大，属于「页面越开越卡」的隐性来源。

### N6 后台行数刷新失败被静默吞掉

- 日志：`row count background refresh failed {"database_id":"a0833ea3…","error":"catalog: invalid name: invalid database path"}`，级别仅 `DEBUG`，无告警、无用户可见反馈。
- `database_id` 对应的库在 `database list` 里可见，说明目录/路径解析与列表口径不一致，属于独立后端缺陷（与滚动无关，但同一次会话里被观察到）。

### N7 `run start` 记录的 `model` 为空

- 每条 `gocloudagent: run start` 都是 `"model": ""`，真实模型只在 `llmgateway: model resolved` 里出现（`provider_default` → `deepseek-ai/DeepSeek-V4.1-Flash`）。
- 后果：按 run 落库/展示时拿不到实际模型，排查「这条回答是哪个模型产的」必须跨日志类型关联。

## 5. 追加修复建议（作为新需求候选，本文件不落地到 spec）

按优先级排序，与既有 `console-ui` 自动滚动需求解耦，可独立成新变更：

1. **运行结束态可辨识（前端 + 后端）**
   - 后端 `finishRun` 对 `timeout` 追加统一提示（例如「本次运行超过时限被中断，内容可能不完整」），并置 `retryable = true`（`resumable` 视续接能力决定）。
   - 前端 `onEnd` 增加 `timeout` 分支：气泡显示超时提示 + 「继续」按钮，`phase` 不要简单归为 `done`。
2. **工具卡终态收敛**
   - `AgentToolCallCard` 增加 `aborted`（或 `interrupted`）状态；`onEnd` / `onError` / `stream_gap` 时把仍为 `running` 的卡统一置为该终态并停止计时。
   - `AgentToolCard.vue` 的 `running` 判定排除 `aborted`，文案显示「已中断」而不是「运行中」。
3. **上下文预算与压缩**
   - 记录每轮 prompt 组成，设置压缩阈值（例如 > 200k 触发历史摘要/工具结果截断），并记录压缩事件到日志。
   - 避免「超时 → 重发 → prompt 更大 → 再超时」的正反馈；必要时在超时重试时提示用户新开会话或缩减上下文。
4. **生成阶段心跳**
   - 模型生成期间按固定间隔（如 5s）输出 `llmgateway: stream progress`（含已生成 token 数/耗时），前端据此显示「生成中」进度，替换 44s 静默。
5. **轮询去重与鉴权缓存**
   - `list_cloud_agents` 在同一请求内只查一次并在调用方复用；`agent-runs/active` 与 `events` 轮询共用鉴权结果。
6. **目录错误修正**
   - 定位 `catalog: invalid name: invalid database path` 的来源（`database_id` 与列表口径不一致），修复后把该错误从 `DEBUG` 提升为 `WARN` 并带可追溯字段。

## 6. 建议验收用例（供后续变更引用）

- 人为把 `llm.agent_run_timeout` 调成 10s，触发超时：气泡必须出现超时提示与「继续」，`phase` 不显示为正常完成。
- 超时瞬间存在未完成的工具调用：对应卡片必须变为「已中断」，计时停止，不再显示「运行中」。
- 超时后点「继续」：prompt_tokens 不应超过上一轮（或触发压缩日志），且不应立刻再次超时。
- 生成阶段静默 > 10s：日志中必须出现进度心跳，前端显示生成进度。
- 同一页面同时打开两个会话页签：`list_cloud_agents` 查询次数不随页签数线性增长。

## 7. 涉及文件（供实施参考）

- 后端：`gocloudagent/cloudagent/runtime.go`（`finishRun` 的 reason 分支）、`internal/api/agenthttp/agent_run_handler.go`（`end` 帧 Reason）、`internal/config/config.go`（超时默认值）
- 前端：`ui/src/composables/useAgentConversation.ts`（`onEnd`）、`ui/src/utils/tool-cards.ts`（卡片状态机）、`ui/src/components/agent/AgentToolCard.vue`（运行态判定）
- 观测：`internal/api` 的 `perf_stage` 与 `systemdb read` 埋点（N5/N6）
