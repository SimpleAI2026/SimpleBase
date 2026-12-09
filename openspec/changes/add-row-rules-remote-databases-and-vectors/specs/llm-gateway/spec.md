# Spec Delta

## ADDED Requirements

### Requirement: Embeddings 兼容出口

在 LLM 已启用且供应商声明支持 embeddings 时，兼容出口 SHALL 提供 `POST /v1/projects/:projectID/v1/embeddings`，请求与响应形状对齐 OpenAI embeddings 子集（`model`、`input`；响应含 `data[].embedding` 与用量元数据）。该路由组错误 MUST 使用既有 OpenAI 错误信封。供应商不支持 embeddings 时 MUST 返回 400 明确错误，不得静默改写为 chat 调用。未启用 LLM 时行为与模型列表空配置一致：返回明确的未配置错误。

#### Scenario: 成功生成向量
- **WHEN** 客户端对已配置且支持 embeddings 的项目调用 embeddings 接口并提供合法 `input`
- **THEN** 返回维度与模型一致的向量数组及用量元数据，响应不含 API Key

#### Scenario: 供应商不支持
- **WHEN** 项目仅配置了不支持 embeddings 的供应商
- **THEN** 返回 400，不发起伪装的 chat 请求

### Requirement: Embeddings 追踪与脱敏

Embeddings 调用默认只记录元数据（模型、输入条数或长度、维度、耗时、token 数）。MUST NOT 将输入原文或向量全文写入系统库 logs 表；`agent.trace_log` 开启时，输入文本可经脱敏与截断写入 zap，向量数值 MUST 仍只记维度与哈希或长度。

#### Scenario: 默认追踪
- **WHEN** `agent.trace_log` 未开启
- **THEN** 日志与审计无法还原输入文本或向量数值

#### Scenario: 开启追踪
- **WHEN** `agent.trace_log` 开启且输入含密钥形态字符串
- **THEN** 写入 zap 前被脱敏截断，向量数值不被完整记录
