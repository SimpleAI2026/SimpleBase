# Spec Delta

## ADDED Requirements

### Requirement: API 预览中的 OAuth2 接口

控制台「API 预览」SHALL 在「身份与访问」分组中列出本变更新增的 OAuth2 公开接口与管理接口，展示方法、路径、请求体与响应示例。示例中的 client secret MUST 使用占位符（如 `<CLIENT_SECRET>`）；示例中的 token、授权 code、`state`、`login_code` MUST 使用占位符。页面试跑 provider 配置写接口时，secret 输入框 MUST 为密码型输入。

#### Scenario: 查看 provider 配置示例
- **WHEN** 用户在 API 预览中选择更新 OAuth2 provider 配置的接口
- **THEN** 请求示例显示 `"client_secret": "<CLIENT_SECRET>"`，响应示例只显示 `secret_configured`

#### Scenario: 查看登录流程示例
- **WHEN** 用户在 API 预览中选择发起授权、回调或兑换接口
- **THEN** 示例展示请求与响应字段，`state`、`login_code` 与会话 token 均为占位符

### Requirement: 用户管理中的 OAuth2 provider 管理

控制台「用户管理」页 SHALL 为当前项目提供「OAuth2 登录」页签。页签 SHALL 展示内置 provider 列表、每个 provider 的启用状态与 `secret_configured`，允许项目管理员启用 / 停用、填写 client id、写入或替换 client secret，并编辑前端回跳白名单与自动注册开关。secret 输入框 MUST 只写不回显。页签 SHALL 展示应登记到 provider 控制台的回调地址并提供复制。

#### Scenario: 保存 Google 配置
- **WHEN** 项目管理员在「OAuth2 登录」页签填写 Google client id 与 secret 并启用保存
- **THEN** 保存成功后页签显示已启用与 `secret_configured=true`，secret 输入框为空

#### Scenario: 回调地址提示
- **WHEN** 项目管理员打开「OAuth2 登录」页签
- **THEN** 页签显示当前项目的回调地址 `/v1/projects/<projectID>/end-users/oauth2/callback` 的完整 URL，并提示需登记到 provider 控制台

### Requirement: 用户管理中的终端用户与 OAuth 身份

控制台「用户管理」页 SHALL 为当前项目提供「终端用户」页签，分页列出终端用户：标识、显示名、状态、创建时间，以及关联的 OAuth 身份（provider、provider 用户标识、关联时间）。项目管理员 SHALL 能解除某个 OAuth 身份关联，操作前 MUST 二次确认。既有平台账号列表及其 `superadminl1` 管理权限 MUST 保持不变。

#### Scenario: 查看关联
- **WHEN** 项目管理员打开「终端用户」页签
- **THEN** 列表显示每个终端用户关联的 OAuth provider 与关联时间

#### Scenario: 解除关联
- **WHEN** 项目管理员对某终端用户的 Google 关联执行解除并确认
- **THEN** 关联消失，列表刷新
