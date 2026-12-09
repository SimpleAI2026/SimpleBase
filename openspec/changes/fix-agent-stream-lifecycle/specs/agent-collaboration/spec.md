# Spec Delta

## MODIFIED Requirements

### Requirement: Run 生命周期与流式协议

每次 Agent run SHALL 有唯一 run 标识与终态（`completed` / `failed` / `canceled`），终态不可被后续更新覆盖。流式响应 MUST 以 `run` 帧开始，按需发送 `token`、`thinking`、`tool_call`、`tool_progress`、`tool_result`、`error`、`end` 帧，并以 `[DONE]` 结束；响应头 MUST 带 `X-Run-Id`（群轮次带 `X-Turn-Id`）。断线重放 MUST 检测游标缺口并下发 `stream_gap`。协作任务的子 run 在 `run_id` 经任务帧发布前 MUST 已可通过事件续接口回放 `run` 帧并订阅后续帧；首个内容帧尚未产生 MUST NOT 被判定为 `stream_gap`。子 run 因超时结束时，`end.reason` MUST 保留 `timeout`，不得被普通 `error` 覆盖。

#### Scenario: 非流式 run 被客户端取消
- **WHEN** 非流式请求的 HTTP 上下文被取消
- **THEN** run 被取消并落 `canceled`，错误码为空

#### Scenario: 流式连接断开
- **WHEN** 流式客户端断开连接
- **THEN** run 继续执行并落库，重连时按最后事件序号补齐或收到 `stream_gap`

#### Scenario: 子 run 首帧前续接
- **WHEN** 协作任务帧已发布运行中子 run 的 `run_id`，但模型尚未产生正文或工具帧
- **THEN** 事件续接口返回该子 run 的 `run` 帧并保持实时订阅，不返回 `stream_gap`

#### Scenario: 子 run 超时结束
- **WHEN** 协作任务的子 run 因模型或运行期限超时结束
- **THEN** 子 run 以 `end(reason=timeout)` 收尾，run 落失败终态并保留 `llm_timeout` 错误码

#### Scenario: 已淘汰事件续接
- **WHEN** 请求的事件游标早于现存缓存起点，或对应缓存已被淘汰
- **THEN** 仍按既有协议返回 `stream_gap`，不得因首帧前续接规则掩盖真实缺口
