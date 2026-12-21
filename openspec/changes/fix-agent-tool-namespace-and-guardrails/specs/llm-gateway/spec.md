# Spec Delta

## MODIFIED Requirements

### Requirement: Responses API 是有状态子集

`/v1/responses` MUST 作为 chat 之上的协议转换实现，不得直接调用供应商专有的 Responses 接口。仅支持无状态子集；`previous_response_id`、`conversation`、`background`、结构化输出与内置工具 MUST 返回 400，不得静默忽略。工具声明中的 `type:"namespace"` 不属内置工具，SHALL 展开为可调用的 chat 函数（见「Responses 命名空间工具往返」）。其流式响应没有 `[DONE]`，MUST 以 `response.completed`、`response.incomplete` 或 `response.failed` 收尾。

#### Scenario: 使用不支持的有状态参数
- **WHEN** 请求携带 `previous_response_id` 或 `background`
- **THEN** 返回 400，不降级为无状态执行

#### Scenario: 流式执行失败
- **WHEN** 流开始后上游报错
- **THEN** 发送 `response.failed` 事件并结束流

## ADDED Requirements

### Requirement: Responses 命名空间工具往返

`type:"namespace"` 的每个子工具 SHALL 展开为 chat 函数，函数名 MUST 为 `<namespace>__<name>` 且只含 `[a-zA-Z0-9_-]`；子工具只能是 `function`，其它类型 MUST 返回 400 并指明是第几个工具的第几个子项。出站 `function_call` 对声明过 namespace 的调用 MUST 还原为请求侧的 `namespace` 与短 `name`（Codex 以 `(namespace, name)` 查工具注册表），不得只回扁平名或把扁平全名写进 `name`；普通 `function` 工具 MUST 保持原名且 MUST NOT 携带空的 `namespace` 字段。输入历史中带 `namespace` 的 `function_call` SHALL 与 `name` 合并还原为扁平名后再转成 chat 工具调用。

#### Scenario: 命名空间工具往返
- **WHEN** 请求声明 `{"type":"namespace","name":"mcp__runtime","tools":[{"type":"function","name":"get_goal"}]}`
- **THEN** 上游收到的函数名为 `mcp__runtime__get_goal`
- **AND** 模型回该函数时，`function_call` 条目带 `namespace:"mcp__runtime"` 与短 `name:"get_goal"`

#### Scenario: 普通函数不带空命名空间
- **WHEN** 模型调用未声明 namespace 的普通 `function` 工具 `shell`（或名字自带 `__` 的 `custom__tool`）
- **THEN** `function_call` 条目保持原名，且序列化结果中不出现 `namespace` 字段

#### Scenario: 历史调用带命名空间
- **WHEN** 输入历史的 `function_call` 形如 `{"namespace":"mcp__runtime","name":"get_goal"}`
- **THEN** 转成 chat 时工具名为 `mcp__runtime__get_goal`，`function_call_output` 仍按 `call_id` 配对

#### Scenario: 未声明过的命名空间
- **WHEN** 模型返回的函数名含 `__`，但请求未声明同名前缀的 `namespace` 工具
- **THEN** 函数名原样保留，不被拆成命名空间与短名

#### Scenario: 非法的子工具类型
- **WHEN** `namespace` 内出现非 `function` 的子工具
- **THEN** 返回 400，错误里指明工具序号与子工具序号

### Requirement: Responses 默认输出上限

请求未指定 `max_output_tokens` 时，网关 SHALL 按配置 `llm.responses_default_max_tokens` 回填上游 `max_tokens`（默认 8192，显式配置 0 表示不回填）。显式传入的值 MUST 优先。回填只作用于 Responses 转换路径，chat 路径 MUST 保持透传。

#### Scenario: 未指定输出上限
- **WHEN** 请求不含 `max_output_tokens` 且配置为默认 8192
- **THEN** 转发给上游的 `max_tokens` 为 8192

#### Scenario: 显式上限优先
- **WHEN** 请求带 `max_output_tokens: 2048`
- **THEN** 转发值仍为 2048，不被默认值覆盖

#### Scenario: 关闭回填
- **WHEN** 配置为 0 且请求未指定上限
- **THEN** 不发送 `max_tokens`，由供应商决定

#### Scenario: chat 路径不受影响
- **WHEN** 客户端调用 `/chat/completions` 且未指定 `max_tokens`
- **THEN** 行为与改动前一致，不注入默认值

### Requirement: 上游调用失败诊断

LLM 网关在供应商调用失败时 SHALL 记录一条结构化日志，含 `project`、`provider`、`base_url`、`model`、`stream` 与上游状态码 / 错误类型 / 上游原话；MUST NOT 记录请求头、密钥或对话正文。日志只用于定位失败来源，不得改变返回给调用方的错误信封。

#### Scenario: 供应商拒绝鉴权
- **WHEN** 上游返回 401 或 403
- **THEN** 日志出现该次失败的 `provider` 与 `base_url`，错误信封仍按统一映射返回，不额外暴露密钥

#### Scenario: 上游限流或过载
- **WHEN** 上游返回 429 或 5xx
- **THEN** 日志记录上游状态码与错误类型，客户端收到的错误码与重试语义不变
