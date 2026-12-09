# Spec Delta

## ADDED Requirements

### Requirement: SDK 终端用户 OAuth2 封装

gosdk（`packages/go-sdk`）与 jssdk（`packages/js-sdk`）SHALL 提供终端用户 OAuth2 封装：列出登录方式、发起授权、兑换会话、读取当前终端用户。SDK MUST NOT 提供传入或保存 provider client secret 的配置项。SDK 错误 MUST 沿用既有统一错误对象（`status`、`code`、`requestId`）。

#### Scenario: 列出登录方式
- **WHEN** 应用调用 SDK 的登录方式方法
- **THEN** 返回口令登录状态与已启用的 OAuth2 provider 列表

#### Scenario: 兑换会话
- **WHEN** 应用把回调得到的 `login_code` 与 `state` 交给 SDK 兑换
- **THEN** SDK 返回终端用户会话与终端用户信息

### Requirement: SDK 终端用户会话与集合访问

SDK SHALL 支持保存终端用户会话，并允许用终端用户会话 token 代替 API Key 创建客户端或派生一个终端用户作用域客户端，用于调用集合文档 API。jssdk 在浏览器中使用终端用户会话时 MUST NOT 要求同时配置 API Key。SDK 文档 MUST 说明：浏览器中只放终端用户自己的会话；带写权限的 API Key 与 provider secret 只留在服务端。

#### Scenario: 浏览器用终端用户会话写集合
- **WHEN** 浏览器应用用终端用户会话创建 jssdk 客户端并向 `owner_write` 集合写入文档
- **THEN** 请求携带该终端用户 token，文档归属为该终端用户

#### Scenario: 会话过期
- **WHEN** 终端用户会话已过期，应用继续调用集合文档 API
- **THEN** SDK 抛出 401 错误，调用方需重新发起登录；SDK 不自动刷新
