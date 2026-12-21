# Spec Delta

## ADDED Requirements

### Requirement: 运行错误事件必须驱动 run 终态

执行内核返回的 `error` 事件、`end` 帧中的错误终止原因、JSON-RPC 错误、会话握手失败与进程退出 MUST 被归一化为已登记的稳定错误码，并写入 run 的 `error_code` 与 SSE 错误帧。任何错误路径 MUST NOT 让 run 落为 `completed`；`Prompt` 返回的运行错误 MUST 按错误分类映射，而不是退化为通用上游错误。

#### Scenario: 模型供应商鉴权失败
- **WHEN** 适配器通过会话更新报告 401 未授权
- **THEN** run 落失败并记录 `llm_auth_failed`，SSE 下发对应 `error` 帧，不显示完成态

#### Scenario: 供应商不支持 Responses
- **WHEN** 适配器通过会话更新报告 404 兼容性错误
- **THEN** run 落失败并记录 `llm_provider_incompatible`，错误提示指向 `agent.acp.llm_mode`

#### Scenario: 执行进程异常退出
- **WHEN** 子进程在 prompt 期间退出或连接被关闭
- **THEN** run 落失败并记录 `subprocess_exit`，前端收到明确的错误终态

#### Scenario: 握手失败
- **WHEN** `initialize` 或 `session/new` 失败或超时
- **THEN** run 落失败并记录 `acp_handshake_failed`，不误报为通用模型错误

#### Scenario: 连接或输出过载
- **WHEN** ACP 连接因通知队列溢出而关闭
- **THEN** run 落失败并记录 `queue_overflow`，而不是只落一个空正文

#### Scenario: 输出长度终止
- **WHEN** 模型因输出长度上限停止
- **THEN** 该轮不得被当作正常完成，错误按已登记的可观测原因落库
