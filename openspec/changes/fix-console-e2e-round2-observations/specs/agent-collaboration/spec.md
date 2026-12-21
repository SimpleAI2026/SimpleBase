# Spec Delta

## ADDED Requirements

### Requirement: MCP 运行时未启用的稳定错误码

项目 MCP Server 的连通性测试在宿主未装配 MCP 运行时时 MUST 返回 503 与稳定错误码 `mcp_disabled`，状态码与英文说明文案保持不变，MUST NOT 再落入通用的 `service_unavailable`。该错误码 SHALL 登记在 HTTP 错误映射表中，供控制台按码本地化；其他 MCP 接口（新增、修改、启停、删除、复制接入信息）在运行时未启用时的行为 MUST 不变。

#### Scenario: 未启用时测试自定义 Server
- **WHEN** 宿主未启用 MCP 运行时，调用方请求 `POST /v1/projects/:projectID/mcp-servers/:serverID/test`
- **THEN** 返回 503，错误码为 `mcp_disabled`，响应信封含 `request_id`

#### Scenario: 未启用时其余管理接口
- **WHEN** 宿主未启用 MCP 运行时，管理员新增、启停或删除自定义 MCP Server
- **THEN** 这些操作照常成功，不返回 `mcp_disabled`

#### Scenario: 已启用时测试
- **WHEN** MCP 运行时已启用，测试一个可达的 Server
- **THEN** 返回 200 与工具列表，行为不变

### Requirement: 内核告警不进入助手正文

外部执行内核（codex-acp）产生的诊断类告警（例如对未收录模型的 `Model metadata for … not found. Defaulting to fallback metadata…`）MUST NOT 作为助手回复的一部分写入消息流、`token` 帧或持久化的助手内容。这类告警 SHALL 被识别并改写到服务端日志（遵守日志脱敏约束），模型真实输出的正文 MUST 保持原样且不被误删。

#### Scenario: 内核先于正文发出告警
- **WHEN** 内核在回复正文之前以消息块发出模型元数据告警，随后输出 `OK`
- **THEN** 助手消息内容只含 `OK`，`token` 帧不含告警文本，服务端日志含一条该告警

#### Scenario: 正文恰好包含相似文字
- **WHEN** 用户让助手复述包含 `Model metadata for` 字样的普通文本
- **THEN** 该文本作为模型输出完整保留，不被过滤

#### Scenario: 无告警时行为不变
- **WHEN** 内核未发出任何告警
- **THEN** 消息流、持久化内容与现状一致
