# Spec Delta

## MODIFIED Requirements

### Requirement: Responses API 是有状态子集

`/v1/responses` MUST 作为 chat 之上的协议转换实现，不得直接调用供应商专有的 Responses 接口。仅支持无状态子集；`previous_response_id`、`conversation`、`background`、结构化输出与内置工具 MUST 返回 400，不得静默忽略。Codex 客户端会携带的无状态字段（`store`、`metadata`、`include`、`prompt_cache_key`、`parallel_tool_calls`、`reasoning`）MUST 被接受并忽略，不得因此返回 400，因为该端点是 ACP 运行时的兜底模型出口。其流式响应没有 `[DONE]`，MUST 以 `response.completed`、`response.incomplete` 或 `response.failed` 收尾。

#### Scenario: 使用不支持的有状态参数
- **WHEN** 请求携带 `previous_response_id` 或 `background`
- **THEN** 返回 400，不降级为无状态执行

#### Scenario: 流式执行失败
- **WHEN** 流开始后上游报错
- **THEN** 发送 `response.failed` 事件并结束流

#### Scenario: Codex 客户端的无害字段
- **WHEN** ACP 运行时以 `gateway` 模式发起 Responses 请求，携带 `store=false`、`include`、`prompt_cache_key` 等无状态字段
- **THEN** 请求正常执行并返回结果，不产生参数错误；语义上真正有状态的字段仍按上一条拒绝

## ADDED Requirements

### Requirement: 项目模型凭据作为 ACP 模型出口

ACP 运行时的模型凭据 MUST 只来自项目模型设置（`sys_llm_settings` 的 `default_provider` / `default_model` / `base_url` / `api_key`，由控制台 `/console/models` 维护），MUST NOT 另建配置来源，MUST NOT 通过任何 API 响应返回凭据原文。供应商原生支持 Responses API 时 SHALL 直连该 `base_url`；仅支持 Chat Completions 时 SHALL 经本实例的 `/v1/responses` 兼容出口转发，且仍使用同一项目凭据。run 结束时，两种模式都 MUST 把 prompt / completion / cached / reasoning token 写入 run 记录并计入项目用量与配额；直连模式 MUST 写入一条不含正文的合成追踪记录，用于与网关模式区分。

#### Scenario: 直连复用项目凭据
- **WHEN** 项目配置的供应商支持 Responses API
- **THEN** ACP 子进程使用该项目的 `base_url` 与密钥直连，凭据不出现在任何 API 响应、日志或审计中

#### Scenario: 网关兜底使用同一凭据
- **WHEN** 项目配置的供应商只支持 Chat Completions
- **THEN** 请求经本实例 `/v1/responses` 转发，凭据解析仍来自同一项目设置，run 记录与用量统计与直连模式同口径

#### Scenario: 缺少项目模型凭据
- **WHEN** 项目未配置模型或密钥
- **THEN** 发起 run 返回 `llm_not_configured`，不创建子进程、不产生用量记录
