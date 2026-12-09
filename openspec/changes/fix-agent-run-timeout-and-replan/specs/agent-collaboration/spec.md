# Spec Delta

## ADDED Requirements

### Requirement: run 空闲超时与硬上限

每次 Agent run SHALL 同时受两个时限约束：空闲超时（连续多久没有进展）与硬上限（run 的总时长）。进展 SHALL 包含模型输出（token / thinking）与工具调用事件；工具执行期间空闲计时 MUST 暂停，工具自身的超时继续独立生效。两个时限 MUST 来自配置（`llm.agent_run_timeout` 与 `llm.agent_run_timeout_max`），硬上限 MUST NOT 小于空闲超时。

#### Scenario: 长期无进展
- **WHEN** 一个 run 在空闲超时窗口内没有收到任何模型输出或工具事件
- **THEN** run 被中断，状态为 `failed`，`error_code=run_timeout`，界面提示「任务运行超时，可继续」

#### Scenario: 持续有进展但超过硬上限
- **WHEN** 一个 run 一直在产生输出，但总时长达到硬上限
- **THEN** run 被中断并同样落 `error_code=run_timeout`

#### Scenario: 工具执行不触发空闲超时
- **WHEN** 一个工具调用持续执行时间超过空闲超时窗口，但未超过工具自身超时
- **THEN** run 不被判为空闲超时；工具返回后重新开始计时

### Requirement: 超时错误码与结束帧

run 级中断 SHALL 使用错误码 `run_timeout`，`error` 帧 MUST 携带 `retryable=true` 与 `resumable=true`，`end` 帧的 `reason` 仍为 `timeout`。`llm_timeout` MUST 只表示上游模型或网络调用自身的超时，不得再表示 run 达到总时长。失败的 `end` 帧 MUST 携带 `code`（与 `error` 帧同一错误码；无错误时为空），供订阅子 run 的客户端渲染失败原因。

#### Scenario: 上游模型调用超时
- **WHEN** 单次模型请求超过供应商请求超时，而 run 的空闲计时尚未到期
- **THEN** run 的 `error_code` 为 `llm_timeout`，与 run 级超时区分

#### Scenario: 失败的结束帧带错误码
- **WHEN** 一个子 run 以 `run_timeout` 结束
- **THEN** `end` 帧的 `reason` 为 `timeout` 且 `code` 为 `run_timeout`

### Requirement: 瞬时错误不自动再规划

群轮次内子 run 因瞬时错误（`run_timeout` / `llm_timeout` / `llm_rate_limited` / `llm_upstream_error`）失败时，轮次 SHALL 直接落 `failed` 并携带该错误码，MUST NOT 自动回到栅栏再规划或重新派发任务。轮次失败后用户可经「继续本轮」或「重试」恢复；已完成任务在恢复时 MUST 保持完成，不被重跑。

非瞬时失败（工具业务失败、助手主动请求再规划、计划不可执行）SHALL 保持既有再规划预算语义。

#### Scenario: 子 run 超时
- **WHEN** 群轮次中某个任务以 `run_timeout` 失败
- **THEN** 轮次立即落 `failed`，`error_code=run_timeout`，不再调用栅栏规划，也不再派发新任务

#### Scenario: 子 run 业务失败
- **WHEN** 任务因工具返回业务错误而失败，且在再规划预算内
- **THEN** 轮次照旧回到栅栏重新规划，不落 `failed`

#### Scenario: 失败轮次继续
- **WHEN** 用户对以 `run_timeout` 失败的轮次选择「继续本轮」
- **THEN** 未完成任务重新排队执行，已完成任务保持不动
