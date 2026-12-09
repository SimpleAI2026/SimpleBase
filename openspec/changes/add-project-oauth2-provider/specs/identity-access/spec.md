# Spec Delta

## ADDED Requirements

### Requirement: 项目自带 OAuth2 能力

每个项目 SHALL 在创建后即具备项目级 OAuth2 provider 配置与 OAuth2 登录 API，MUST NOT 要求另装模块、插件或单独开通。内置 provider 默认全部停用。项目管理员为某个 provider 填写 client id 与 client secret 并启用后，该项目的终端用户才能通过它登录。

#### Scenario: 新建项目
- **WHEN** 创建一个新项目
- **THEN** 该项目的 OAuth2 provider 配置可读，内置 provider 均为停用；公开登录方式列表中 OAuth2 为空

#### Scenario: 配置并启用 Google
- **WHEN** 项目管理员为项目填写 Google 的 client id 与 client secret 并启用
- **THEN** 公开登录方式列表返回 `google`，终端用户可以发起 Google 登录

### Requirement: 项目级 OAuth2 provider 配置与 secret 边界

项目 SHALL 能按 provider 保存 OAuth2 配置：启用状态、client id、client secret。P0 内置 provider 只有 `google`。client secret MUST 只保存在服务端；任何 API 响应、OpenAPI 示例、API 预览、日志与审计 MUST NOT 包含 secret 明文，读取配置只返回 `secret_configured`。更新配置时未提交 secret 表示保留原值。只有项目管理员或更高权限主体可以读写 provider 配置。

#### Scenario: 读取配置不回显 secret
- **WHEN** 项目管理员读取已配置 secret 的 Google provider
- **THEN** 响应包含 client id、启用状态与 `secret_configured=true`，不包含 secret

#### Scenario: 更新时保留 secret
- **WHEN** 项目管理员只修改 client id，请求体不含 client secret
- **THEN** 已保存的 secret 保持不变

#### Scenario: 非管理员修改配置
- **WHEN** 普通项目成员或终端用户调用 provider 配置写接口
- **THEN** 返回 401/403，配置不变

### Requirement: OAuth2 前端回跳白名单

项目 SHALL 能配置允许的前端回跳地址列表。发起授权时提交的 `return_url` MUST 与白名单中某一项的 origin 完全一致，否则 MUST 被拒绝。回调页面向前端 `postMessage` 时，目标 origin MUST 是该次流程记录的 `return_url` 的 origin。

#### Scenario: 白名单外的回跳地址
- **WHEN** 客户端发起授权时提交的 `return_url` 不在项目白名单中
- **THEN** 返回 400 `oauth2_return_url_not_allowed`，不创建授权流程

### Requirement: 列出可用登录方式

系统 SHALL 提供 `GET /v1/projects/:projectID/end-users/auth-methods`，免认证调用。响应 SHALL 包含口令登录是否可用，以及已启用且已配置完整的 OAuth2 provider 列表（`name`、`display_name`）。响应 MUST NOT 包含 client id、client secret、`state` 或 PKCE 参数。

#### Scenario: 未启用任何 provider
- **WHEN** 客户端请求登录方式，项目没有启用的 OAuth2 provider
- **THEN** 返回口令登录可用，`oauth2.enabled=false` 且 providers 为空数组

### Requirement: 发起 OAuth2 授权

系统 SHALL 提供 `POST /v1/projects/:projectID/end-users/oauth2/start`，免认证调用，请求体包含 `provider` 与 `return_url`。服务端 SHALL 生成随机 `state` 与 PKCE `code_verifier`，保存二者、项目、provider、`return_url` 与过期时间，并返回 `auth_url`、`state`、`expires_in`。`auth_url` SHALL 包含 `state`、S256 `code_challenge`，以及指向本系统该项目回调地址的 `redirect_uri`。`code_verifier` MUST NOT 返回给客户端。

#### Scenario: 发起 Google 授权
- **WHEN** 客户端对已启用 Google 的项目提交 `provider=google` 与白名单内的 `return_url`
- **THEN** 返回带 `state`、`code_challenge`、`code_challenge_method=S256` 和服务端回调 `redirect_uri` 的 Google 授权地址

#### Scenario: provider 未启用
- **WHEN** 客户端提交未启用或未配置完整的 provider
- **THEN** 返回 400 `oauth2_provider_disabled`，不创建授权流程

### Requirement: OAuth2 回调

系统 SHALL 提供 `GET /v1/projects/:projectID/end-users/oauth2/callback`，由 provider 重定向到达，免认证。服务端 MUST 校验 `state` 存在、未过期、未使用且属于路径中的项目。校验通过后 SHALL 记录授权 code，生成一次性 `login_code`，并返回一个回调页：当 `window.opener` 可用且流程记录了 `return_url` 时，用 `postMessage` 把 `login_code` 与 `state` 发给该 `return_url` 的 origin；否则（含 `opener` 因浏览器隔离策略为空）跳转到 `return_url`，在 URL fragment 中携带 `login_code` 与 `state`。回调响应 MUST 带 `Cache-Control: no-store` 与 `Referrer-Policy: no-referrer`。回调 MUST NOT 把终端用户会话 token 放入 URL、页面或 `postMessage`。

#### Scenario: 回调成功
- **WHEN** provider 带着有效 `state` 与授权 code 重定向到回调地址
- **THEN** 回调页通过 `postMessage` 向前端回传一次性 `login_code` 与 `state`，不包含会话 token

#### Scenario: state 无效或重放
- **WHEN** 回调携带未知、过期、已使用或其他项目的 `state`
- **THEN** 回调页显示失败，不生成 `login_code`

#### Scenario: 用户在 provider 侧取消
- **WHEN** provider 回调携带 `error=access_denied`
- **THEN** 回调页向前端回传错误标识，不生成 `login_code`

### Requirement: 用授权结果换取终端用户会话

系统 SHALL 提供 `POST /v1/projects/:projectID/end-users/oauth2/exchange`，免认证调用，请求体包含 `login_code` 与 `state`。服务端 MUST 校验二者匹配、未过期、未使用，然后用保存的 `code_verifier` 与服务端 secret 向 provider 换取 token 并获取 provider 用户标识。成功后 SHALL 返回与口令登录相同形状的终端用户会话与终端用户信息。

#### Scenario: 兑换成功
- **WHEN** 前端提交回调得到的 `login_code` 与对应 `state`
- **THEN** 返回终端用户会话 token、过期时间与终端用户信息

#### Scenario: login_code 重放
- **WHEN** 同一个 `login_code` 被第二次提交
- **THEN** 返回 400 `oauth2_login_code_invalid`，不再签发会话

### Requirement: OAuth 身份与终端用户关联

系统 SHALL 按 `(project_id, provider, provider_user_id)` 记录 OAuth 身份与终端用户的关联。已有关联时登录到该终端用户；没有关联时，若项目允许 OAuth2 自动注册（默认允许）则创建新的无口令终端用户并建立关联，否则返回 403 `oauth2_signup_disabled`。P0 MUST NOT 仅凭 provider 返回的邮箱自动合并到已有终端用户。被停用的终端用户 MUST NOT 通过 OAuth2 获得会话。

#### Scenario: 首次 OAuth 登录
- **WHEN** 一个从未登录过的 Google 账号完成兑换，且项目允许自动注册
- **THEN** 创建新终端用户并记录 Google 身份关联，返回该终端用户的会话

#### Scenario: 再次 OAuth 登录
- **WHEN** 同一 Google 账号再次完成兑换
- **THEN** 登录到已关联的终端用户，不重复创建

#### Scenario: 停用的终端用户
- **WHEN** 已关联的终端用户状态为 `disabled`，其 Google 账号完成兑换
- **THEN** 返回 403，不签发会话

### Requirement: 终端用户会话签发一致

OAuth2 登录签发的会话 SHALL 与口令登录使用同一签发逻辑：JWT `aud=enduser`、`type=enduser`、`sub` 为终端用户 id、携带 `project_id`，有效期 24 小时。本期 MUST NOT 引入终端用户 refresh token。会话过期后客户端重新登录。

#### Scenario: 两种登录的会话一致
- **WHEN** 同一终端用户分别通过口令与 OAuth2 登录
- **THEN** 两次得到的 token 具有相同的 audience、类型、项目与有效期规则

### Requirement: 集合文档 API 的终端用户受控入口

平台鉴权链 SHALL 继续拒绝 `aud=enduser` 的 token。仅以下既有集合文档路由 SHALL 接受与路径项目一致的有效终端用户 token：列出文档、按 id 读取文档、创建文档、更新文档、补丁文档、删除文档。该入口 MUST NOT 赋予终端用户任何项目成员权限。终端用户 token 调用其他平台 API（含 SQL、KV、对象存储、实时订阅、集合管理、schema、meta、导入、导出、聚合、批量、API Key、用户管理）MUST 返回 401。

#### Scenario: 终端用户写集合文档
- **WHEN** 终端用户带自己的会话 token 在启用行级规则的集合中创建文档
- **THEN** 请求被集合文档 API 接受，并按行级规则写入归属

#### Scenario: 终端用户调用 SQL
- **WHEN** 终端用户带自己的会话 token 调用项目 SQL 查询接口
- **THEN** 返回 401，平台鉴权链的拒绝行为不变

#### Scenario: 终端用户被停用后继续使用 token
- **WHEN** 终端用户被停用或删除，其尚未过期的会话 token 调用集合文档接口
- **THEN** 返回 401；守卫 MUST 在每次请求时复核终端用户仍存在且未停用

#### Scenario: 跨项目终端用户 token
- **WHEN** 项目 A 的终端用户 token 调用项目 B 的集合文档接口
- **THEN** 返回 401，不返回任何文档

### Requirement: OAuth2 与终端用户的管理接口

系统 SHALL 提供项目管理员可用的管理接口：读取与更新 provider 配置、查询应登记到 provider 控制台的回调地址、分页列出项目终端用户及其 OAuth 身份关联、解除某个 OAuth 身份关联。管理接口响应 MUST NOT 包含 client secret。管理操作 MUST 写审计，审计只记录 provider 名、启用状态与是否变更了 secret。

#### Scenario: 解除 OAuth 关联
- **WHEN** 项目管理员解除某终端用户的 Google 身份关联
- **THEN** 关联被删除并写审计；该终端用户若没有口令，则无法再通过 Google 登录，直到重新关联

#### Scenario: 查看终端用户的 OAuth 身份
- **WHEN** 项目管理员列出项目终端用户
- **THEN** 每个终端用户附带其 OAuth 身份列表（provider、provider 用户标识、关联时间）
*THEN** 每个终端用户附带其 OAuth 身份列表（provider、provider 用户标识、关联时间）
