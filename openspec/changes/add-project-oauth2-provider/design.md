# Design

## Context

### SimpleBase 现状（本次核对）

- 终端用户：`internal/api/router.go` 的 `mountPublicAuthRoutes` 注册 `POST /v1/projects/:projectID/end-users/signup`、`POST .../end-users/login`、`GET .../end-users/me`。`me` 走独立守卫 `iamhttp.EndUserAuth`，它用 `auth.VerifyEndUserToken(secret, token, projectID)` 校验 `aud=enduser`、`type=enduser` 与项目匹配。
- 终端用户 JWT 由 `internal/auth/enduser.go` 签发：`aud=enduser`、`type=enduser`、`EndUserTokenTTL = 24h`，没有 refresh。终端用户存在 `sys_end_users`（`external_id`、`password_hash`、`status` 等）。审计 actor 域已有 `enduser:<id>`（`auth.EndUserActor`）。
- 平台鉴权链 `internal/auth/middleware.go`：验签成功且 `aud=enduser` 时直接返回 401。`/v1` 路由组统一挂这个中间件，所以终端用户 token 进不了集合文档 API。
- 集合文档路由：`/v1/projects/:projectID/databases/:databaseID/data/collections/...`（`internal/api/routes_v1.go`）。行级规则在 `internal/collection/access.go`（`off | owner_read | owner_write`），`api/datahttp/access_rule.go` 用 `principal.Actor()` 作为归属值；`Principal.Actor()` 只产出 `user:<id>` 或 `key:<id>`。
- CORS：`config.example.yaml` 中 `http.cors.enabled: false`，注释「浏览器直连时显式开启」。
- 实时订阅：`GET /v1/projects/:projectID/realtime` 要求 `database:read`，匿名终端用户登录前无法使用。
- SDK：`packages/go-sdk` 的 `Options` 有 `APIKey` 与 `Token`；`packages/js-sdk` 的 `createClient` 目前要求 `apiKey`。两者都没有终端用户封装。
- 控制台：「API 预览」（`ui/src/pages/ApiPreview.vue`，路由 `/console/api-preview`）按 `/v1/openapi.json` 与 `internal/api/route_docs.json` 分组，`end-users/**` 归入 `iam`（身份与访问）。「用户管理」（`ui/src/pages/Users.vue`，路由 `/console/users`，`requiresRole: superadminl1`）目前只有实例平台账号列表（用户名、角色、状态、项目数、最近登录）。
- 依赖：根 `go.mod` 已有 `golang.org/x/oauth2 v0.35.0 // indirect`。

### PocketBase 参考（`thirdparty/pocketbase`，核对自源码）

| 环节 | PocketBase 实现 |
| --- | --- |
| provider 配置 | auth 类型集合的 `oauth2.providers[]`：`name`、`clientId`、`clientSecret`、`authURL`、`tokenURL`、`userInfoURL`、`displayName`、`pkce`（`core/collection_model_auth_options.go`）。集合管理路由组 `RequireSuperuserAuth()`。集合 `MarshalJSON` 深拷贝 providers 并把 `ClientSecret` 清空（`core/collection_model.go`）；更新时按 provider 名合并，未提交的 secret 保留。 |
| 内置 provider | `tools/auth` 注册 30 个：apple、bitbucket、box、discord、facebook、gitea、gitee、github、gitlab、google、instagram2、kakao、lark、linear、livechat、mailcow、microsoft、monday、notion、oidc、patreon、planningcenter、spotify、strava、trakt、twitch、twitter、vk、wakatime、yandex。 |
| 列出登录方式 | `GET /api/collections/{collection}/auth-methods`：返回已启用 provider 的 `name`、`displayName`、`state`（随机 30 位）、`authURL`、`codeVerifier`、`codeChallenge`、`codeChallengeMethod`；`authURL` 末尾是空的 `&redirect_uri=`，由客户端拼接。 |
| 回调 | `GET|POST /api/oauth2-redirect`：用 `state` 找到订阅了 `@oauth2` 主题的实时客户端，把 `state`/`code`/`error` 经实时通道发给它，并校验发起实时连接的 IP；成功 / 失败分别跳转到内置页面。 |
| 兑换 | `POST /api/collections/{collection}/auth-with-oauth2`：请求体 `provider`、`code`、`codeVerifier`、`redirectURL`、`createData`。服务端用集合里的 secret 换 token、取 provider 用户信息。 |
| 账号关联 | 系统集合 `_externalAuths`（`collectionRef`、`recordRef`、`provider`、`providerId`）；找不到关联时回退到当前已登录记录，再按邮箱查找已有记录，否则新建。 |
| 会话 | `RecordAuthResponse` 签发 PocketBase auth token；之后客户端带它调 records API，规则可引用 `@request.auth.id`。 |
| 依赖 | `golang.org/x/oauth2 v0.37.0`。 |

## Goals / Non-Goals

**Goals:**

1. 每个项目自带项目级 OAuth2 配置与登录 API；P0 内置 Google。
2. provider client secret 只存服务端；浏览器只持有终端用户自己的会话 token。
3. 让 OAuth2 登录得到的终端用户会话能在集合文档 API 上读写本人的行，且不放开其他平台 API 与 SQL。
4. gosdk / jssdk 封装 OAuth2 登录与终端用户集合访问。
5. 控制台「API 预览」展示 OAuth2 接口；「用户管理」提供 OAuth2 provider 管理与终端用户 / OAuth 身份查看。

**Non-Goals:**

- 不实现 PocketBase 的 OTP、MFA、邮箱验证、密码重置。
- 不做通用 OIDC provider 配置（自定义 authURL / tokenURL / userInfoURL）。
- 不兼容 PocketBase 的路径、请求体字段名与 JS SDK 协议。
- 不引入终端用户 refresh token。
- 不让终端用户 token 进入 SQL、KV、对象存储、实时订阅、集合管理等接口。
- 不改既有公开路径与错误信封。

## 回答上一轮的问题：OAuth 应用 key 放哪里，客户端 JS 怎么直接写后端

- **provider 的 client secret 放服务端**：保存在系统库的项目级 OAuth2 provider 配置中，只有服务端在兑换时读取；管理接口、公开接口、OpenAPI、API 预览、日志、审计都不回显。provider 的 client id 不是秘密，但公开登录方式接口也不返回它，减少暴露面。
- **浏览器 JS 不需要、也不应该拿到 provider secret**：浏览器用 SimpleBase 在兑换成功后签发的**终端用户会话 token** 调集合文档 API。
- **浏览器里的 API Key 不能替代它**：写权限的 scoped key 放进浏览器后，所有访客共用同一个 `key:<id>`，行级上是同一个人，而且拥有该 key 的全部权限。
- 因此链路是：浏览器 → SimpleBase 发起授权 → Google → SimpleBase 回调 → 浏览器兑换得到终端用户会话 → 浏览器带终端用户会话写集合文档 → 服务端按行级规则限制为 `enduser:<id>` 的行。

## API 设计

路径沿用 `/v1/projects/:projectID/...`。以下全部为新增路径；既有 `end-users/signup|login|me` 不变。

| # | 方法与路径 | 调用方 | 说明 |
| --- | --- | --- | --- |
| 1 | `GET /v1/projects/:projectID/end-users/auth-methods` | 公开 | 口令登录状态 + 已启用的 OAuth2 provider 列表 |
| 2 | `POST /v1/projects/:projectID/end-users/oauth2/start` | 公开 | 创建授权流程，返回 `auth_url`、`state` |
| 3 | `GET /v1/projects/:projectID/end-users/oauth2/callback` | provider 重定向 | 校验 `state`，生成一次性 `login_code`，回调页 `postMessage` |
| 4 | `POST /v1/projects/:projectID/end-users/oauth2/exchange` | 公开 | 用 `login_code` + `state` 换终端用户会话 |
| 5 | `GET /v1/projects/:projectID/end-users/oauth2/providers` | 项目管理员 | provider 配置列表（不含 secret）与回调地址 |
| 6 | `PUT /v1/projects/:projectID/end-users/oauth2/providers/:provider` | 项目管理员 | 启用 / 停用、client id、写入 / 替换 secret |
| 7 | `GET|PUT /v1/projects/:projectID/end-users/oauth2/settings` | 项目管理员 | 前端回跳白名单、OAuth2 自动注册开关 |
| 8 | `GET /v1/projects/:projectID/end-users` | 项目管理员 | 终端用户分页列表，附 OAuth 身份关联 |
| 9 | `DELETE /v1/projects/:projectID/end-users/:endUserID/oauth2/identities/:provider` | 项目管理员 | 解除 OAuth 身份关联 |

公开接口 1–4 挂在 `mountPublicAuthRoutes` 同一层（`/v1` 平台鉴权组之外），与现有 signup / login 一致，并受 pre_auth IP 限流覆盖。管理接口 5–9 挂在 `/v1` 平台鉴权组内，要求 `project_admin`。

### 1. 列出可用登录方式

```json
{
  "password": { "enabled": true },
  "oauth2": {
    "enabled": true,
    "providers": [{ "name": "google", "display_name": "Google" }]
  }
}
```

与 PocketBase 不同：这里不返回 `state`、`authURL`、PKCE 参数。PocketBase 在列登录方式时就生成 `state` 并把它当作实时客户端 id；SimpleBase 把这些放到显式的「发起授权」一步，便于服务端保存 `code_verifier` 与 `return_url`。

### 2. 发起授权

请求：`{ "provider": "google", "return_url": "https://app.example.com/login" }`

响应：

```json
{
  "provider": "google",
  "auth_url": "https://accounts.google.com/o/oauth2/v2/auth?client_id=...&redirect_uri=https%3A%2F%2Fsb.example.com%2Fv1%2Fprojects%2F<projectID>%2Fend-users%2Foauth2%2Fcallback&response_type=code&scope=openid+email+profile&state=<STATE>&code_challenge=<CHALLENGE>&code_challenge_method=S256",
  "state": "<STATE>",
  "expires_in": 600
}
```

- `redirect_uri` 由服务端决定：`<public_base_url>/v1/projects/<projectID>/end-users/oauth2/callback`。`public_base_url` 按 `httpkit.PublicBaseURL` 三级回退取值；已配置 `sites.public_base_url` 或 `http.public_url` 时 MUST 使用配置值，不信任请求的 `Host` / `X-Forwarded-*`，避免被伪造头污染 `redirect_uri`。管理员需要把它登记到 Google 控制台的「已获授权的重定向 URI」。
- 防滥用：`start` 免认证且会写授权流程表。每项目未完成流程数设上限（建议 200，超出返回 429 `oauth2_too_many_pending`），过期流程由清理逻辑定期删除，并受 pre_auth IP 限流覆盖。
- `state` 随机且不可预测；`code_verifier` 只存服务端。
- 错误：`oauth2_provider_disabled`（400）、`oauth2_return_url_not_allowed`（400）、项目不存在（404）。

### 3. 回调

- provider 以 `?state=...&code=...` 或 `?state=...&error=...` 重定向到回调。
- 服务端校验 `state`：存在、未过期、未回调过、项目匹配。
- 成功：把授权 code 短期保存到授权流程表（兑换后立即清除，过期流程由清理逻辑删除），生成一次性 `login_code`。
- 返回 HTML 回调页：
  - 有 `window.opener` 且流程记录了 `return_url`：`window.opener.postMessage({ type: "simplebase.oauth2", state, login_code } 或 { type, state, error }, returnOrigin)`，然后提示关闭窗口。
  - 否则（整页跳转模式）：页面跳转到 `return_url`，在 URL fragment 中携带 `login_code` 与 `state`（fragment 不随请求发送到服务器）。
- **`window.opener` 不可靠**：Google 授权页带 `Cross-Origin-Opener-Policy`，弹窗从 Google 跳回回调页后 `window.opener` 常为 `null`（这也是 PocketBase 改用实时通道的原因之一）。因此回调页 MUST 在 `opener` 为空时走 fragment 跳转，不得只依赖 `postMessage`。jssdk 弹窗模式的约定：弹窗落到 `return_url` 后，由该页面（与主窗口同源）经 `BroadcastChannel` 把 `login_code` 与 `state` 通知主窗口；主窗口收到后兑换并关闭弹窗。`return_url` 页面需调用 SDK 的 `completeRedirect()`。
- 响应头：`Cache-Control: no-store`、`Referrer-Policy: no-referrer`；回调页设置 CSP 禁止加载第三方脚本。
- 访问日志只记录路由模板 `c.Path()`，不含查询串；实现时须确认不额外记录原始 URL。

### 4. 兑换

请求：`{ "login_code": "<LOGIN_CODE>", "state": "<STATE>" }`

响应（与口令登录相同形状，另加 `provider` 与 `is_new`）：

```json
{
  "token": "<END_USER_TOKEN>",
  "expires_in": 86400,
  "provider": "google",
  "is_new": false,
  "user": { "id": "...", "display_name": "...", "email": "..." }
}
```

- 服务端用保存的授权 code、`code_verifier` 与 provider secret 调 Google token 端点，再取用户信息（`sub`、`email`、`email_verified`、`name`）。
- 错误：`oauth2_login_code_invalid`（400，含过期、重放、不匹配）、`oauth2_exchange_failed`（502，provider 换 token 或取用户信息失败）、`oauth2_signup_disabled`（403）、终端用户停用（403）。

## 登录流程（弹窗模式）

```text
浏览器 JS                     SimpleBase                         Google
  | GET  auth-methods            |                                  |
  |----------------------------->|                                  |
  | POST oauth2/start            | 生成 state + PKCE，保存           |
  |----------------------------->|                                  |
  |<-- auth_url, state ----------|                                  |
  | 打开弹窗 auth_url ------------------------------------------------>|
  |                              |<-- GET callback?state&code -------|
  |                              | 校验 state，生成 login_code        |
  |<-- postMessage(login_code, state)（目标 origin = return_url） ----|
  | POST oauth2/exchange         | 用 secret + verifier 换 token     |
  |----------------------------->|--------------------------------->|
  |<-- 终端用户会话 token --------|                                  |
  | 带终端用户 token 调集合文档 API |                                  |
```

## Decisions

### 1. 「项目自带」= 项目级配置与 API 可用，provider 默认停用

每个项目创建后都能读取 / 写入自己的 OAuth2 provider 配置，公开登录 API 对每个项目都已注册。配置记录按需创建：没有记录等同于「全部 provider 停用、白名单为空、允许自动注册」。因此不需要在创建项目的事务里写额外数据，也不需要用户安装模块。真正能登录的前提是管理员填好 client id / secret 并启用。

### 2. P0 只内置 Google

PocketBase 内置 30 个 provider。本期只纳入 `google`；其余 29 个（apple、bitbucket、box、discord、facebook、gitea、gitee、github、gitlab、instagram2、kakao、lark、linear、livechat、mailcow、microsoft、monday、notion、oidc、patreon、planningcenter、spotify、strava、trakt、twitch、twitter、vk、wakatime、yandex）列为后续。provider 适配层按「授权地址、token 地址、用户信息地址、scope、用户标识字段」抽象，后续新增 provider 不改 API 形状。Apple 需要 `form_post` 回调，本期不支持 POST 回调。

### 3. 服务端保存 state 与 PKCE，而不是把 codeVerifier 交给前端

PocketBase 在 `auth-methods` 中把 `codeVerifier` 返回前端，回调经实时通道把 code 交回前端，前端再连同 `codeVerifier` 提交兑换。SimpleBase 的实时订阅要求 `database:read`，匿名登录前不可用；而且 code 经前端转手会多一次暴露。因此：

- 服务端生成 `state` 与 `code_verifier` 并保存到系统库的授权流程表，有效期 10 分钟，一次性。
- 回调时服务端收到授权 code 并保存；前端只拿到一次性 `login_code`。
- 兑换时前端提交 `login_code` + `state`，服务端完成与 provider 的 token 交换。

这样 `code_verifier`、授权 code、provider secret 都不离开服务端。

### 4. 回调结果用 postMessage / fragment 回传，不引入实时通道

弹窗模式用 `postMessage`，目标 origin 固定为该流程记录的 `return_url` 的 origin，前端也必须校验 `event.origin` 是 SimpleBase 的 origin。整页跳转模式用 URL fragment 携带 `login_code`。两种模式都不回传会话 token。

### 5. 前端回跳白名单按 origin 精确匹配

`return_url` 的 origin（scheme + host + port）必须与项目白名单中某一项完全一致；不允许 `*`。白名单由项目管理员在「用户管理 → OAuth2 登录」维护。

### 6. OAuth 身份关联不按邮箱自动合并

PocketBase 找不到 external auth 关联时会按邮箱查找已有记录。SimpleBase P0 不做这一步：终端用户口令注册时邮箱不要求验证、也不唯一，按邮箱合并可能让 OAuth 登录进入别人的口令账号。P0 规则：按 `(project_id, provider, provider_user_id)` 关联；没有关联则按「允许自动注册」开关创建新终端用户。显式绑定（已登录终端用户再绑定 Google）列为后续。

### 7. 终端用户会话与口令登录一致

兑换成功后复用 `internal/auth/enduser.go` 的签发逻辑：`aud=enduser`、`type=enduser`、24h、无 refresh。SDK 的「保存 / 刷新会话」指本地保存与过期判断；过期后重新登录。

### 8. 终端用户会话与集合写入：只在集合文档路由开受控入口

**边界变化**：现状是平台鉴权链对 `aud=enduser` 一律 401。本变更不取消这一拒绝，而是在集合文档路由上增加一个显式分支：

- 受控入口只覆盖 6 个既有路由：`GET .../data/collections/:collection`（列表）、`GET .../documents/:id`、`POST .../documents`、`PUT .../documents/:id`、`PATCH .../documents/:id`、`DELETE .../documents/:id`。
- 实现方式：这些路由所在的 `/v1` 组已挂平台 `authMW`。在该组之前不新增全局放行；而是提供一个「双主体守卫」包装：先判断 Bearer 是否为 `aud=enduser` 的有效终端用户 token 且项目匹配，是则注入终端用户主体并跳过平台鉴权；否则走原平台 `authMW`。该包装只挂在上面 6 个路由上，路由清单由测试锁定（参考委托令牌的路由级 `RequireDelegable` 默认拒绝做法）。
- 终端用户主体不映射为项目成员，没有 `database:read` / `database:write` 等平台权限；它只能进入行级判定。

**行级约束**（见 `data-service` delta）：

| 集合规则 | 终端用户读（列表 / 按 id） | 终端用户写（创建 / 更新 / 补丁 / 删除） |
| --- | --- | --- |
| `off` | 403 `enduser_row_rule_required` | 403 `enduser_row_rule_required` |
| `owner_read` | 只返回 `enduser:<id>` 的行 | 403 `enduser_row_rule_required` |
| `owner_write` | 只返回 `enduser:<id>` 的行 | 只能写 `enduser:<id>` 的行，创建时写入该归属 |

- 终端用户归属值固定为 `enduser:<id>`，使用审计已有的 actor 前缀，不与 `user:<id>`、`key:<id>` 冲突。
- 与在途变更 `add-row-rules-remote-databases-and-vectors` 的统一口径：终端用户访问某操作，要求该操作的**生效规则带 owner 限制**——即 owner 模式覆盖该操作，或该操作声明了引用 `@request.auth.id` 的表达式；否则 403 `enduser_row_rule_required`。仅含 `status = "published"` 这类不引用主体的表达式不构成行级限制，P0 不允许终端用户据此匿名式读取。`@request.auth.id` 对终端用户取 `enduser:<id>`，`@request.auth.role` 取 `enduser`。
- **每次请求复核终端用户状态**：token 有效期 24h 且无 refresh，双主体守卫 MUST 在每次请求时确认终端用户仍存在且未停用，否则 401，使停用立即生效，不等 token 过期。
- 更新 / 补丁 MUST NOT 允许终端用户修改 owner 字段（视为伪造归属，返回 `forbidden_row`）。
- SQL 通道：终端用户 token 在平台鉴权链被拒绝，返回 401。既有「行级规则不适用于 SQL 通道」针对的是项目成员，本变更不改变。

### 9. secret 存储与脱敏

- provider 配置存系统库新表（建议 `sys_project_oauth_providers`：`project_id`、`provider`、`enabled`、`client_id`、`client_secret`、`updated_at`）。现有 `sys_llm_provider_creds` 以 `credentials_json` 保存供应商凭据，未发现应用层加密；OAuth secret 沿用同一存储保护级别，并在风险中记录。
- 读取配置返回 `secret_configured: bool`，不返回 secret。更新时省略 `client_secret` 表示保留（对齐 PocketBase 按 provider 合并）。
- 审计记录：provider 名、启用状态变化、`secret_changed: true|false`。

### 10. SDK 封装（方法名为规范建议，尚未实现）

**jssdk（浏览器为主）**

| 建议方法 | 对应 API |
| --- | --- |
| `client.endUsers.authMethods()` | 接口 1 |
| `client.endUsers.oauth2.signInWithPopup(provider, { returnUrl })` | 接口 2 → 弹窗 → `postMessage` → 接口 4 |
| `client.endUsers.oauth2.start(provider, { returnUrl })` / `client.endUsers.oauth2.completeRedirect()` | 整页跳转模式 |
| `client.endUsers.oauth2.exchange({ loginCode, state })` | 接口 4 |
| `client.endUsers.me()` | 既有 `GET .../end-users/me` |
| `client.endUsers.session` | 本地保存 / 读取 / 清除会话，判断过期 |
| `client.asEndUser(session)` | 派生带终端用户 token 的客户端，调用 `collection(name).list/get/create/update/patch/delete` |

jssdk 的 `createClient` 目前要求 `apiKey`。实现时新增可选的终端用户 token 参数，校验改为「`apiKey` 与终端用户 token 至少提供一个」；只传 `apiKey` 的既有调用行为不变。

**gosdk（服务端为主）**

| 建议方法 | 对应 API |
| --- | --- |
| `client.EndUsers().AuthMethods(ctx)` | 接口 1 |
| `client.EndUsers().ExchangeOAuth2(ctx, loginCode, state)` | 接口 4 |
| `client.EndUsers().Me(ctx, endUserToken)` | 既有 `me` |
| `client.WithEndUserToken(token)` | 派生终端用户作用域客户端，用于集合文档读写 |
| `client.EndUsers().ListOAuthProviders(ctx)` / `UpdateOAuthProvider(ctx, ...)` | 管理接口 5–6（需要项目管理员凭据） |

Go 服务端可在自己的回调处理中调用兑换；浏览器弹窗逻辑只在 jssdk 中提供。

### 11. 控制台

**API 预览**：新增路由都在 `/v1/projects/:projectID/end-users/...` 下，按 `route_docs.json` 现有匹配归入 `iam`（身份与访问）分组。为每个新接口补充中英文 summary / description 与示例；示例中 `client_secret` 写 `<CLIENT_SECRET>`，`state`、`login_code`、token、授权 code 写占位符。回调接口是 HTML 响应且由 provider 调用，标记为「不支持页面试跑」。

**用户管理**：`/console/users` 当前只对 `superadminl1` 开放且只列平台账号。本变更新增两个项目级页签：

- 「终端用户」：当前项目的终端用户列表与 OAuth 身份关联，可解除关联。
- 「OAuth2 登录」：provider 列表、启用开关、client id、secret（只写）、回调地址展示与复制、前端回跳白名单、自动注册开关。

可见性：保留既有「平台账号」页签仅 `superadminl1` 可见；两个新页签对当前项目的项目管理员可见。实现上需要把路由守卫从「整页 superadminl1」改为「按页签判定」，但不降低平台账号页签的权限要求。项目级数据跟随控制台当前项目切换。

## 数据模型（系统库，实施阶段）

| 表（建议名） | 关键列 | 说明 |
| --- | --- | --- |
| `sys_project_oauth_providers` | `project_id`、`provider`、`enabled`、`client_id`、`client_secret`、`updated_at` | 项目级 provider 配置 |
| `sys_project_oauth_settings` | `project_id`、`return_origins_json`、`auto_signup` | 回跳白名单与自动注册开关；也可并入 `sys_settings_project` |
| `sys_end_user_oauth_identities` | `project_id`、`end_user_id`、`provider`、`provider_user_id`、`email`、`created_at` | 对应 PocketBase `_externalAuths`；`(project_id, provider, provider_user_id)` 唯一 |
| `sys_end_user_oauth_flows` | `state`、`project_id`、`provider`、`code_verifier`、`return_url`、`auth_code`、`login_code_hash`、`status`、`expires_at` | 授权流程状态；`login_code` 只存哈希 |

系统库写入只经 `internal/auth` 等领域服务；新增包对 `*systemdb.Store` 的直接使用计数须为 0（架构门禁基线只降不升）。

## Risks / Trade-offs

- [终端用户入口扩大安全边界] → 只在 6 个集合文档路由挂双主体守卫，并用测试锁定路由清单；其余路由保持平台鉴权链拒绝 `aud=enduser`。
- [集合规则为 `off` 时终端用户看到全部行] → 终端用户访问要求集合启用行级规则，否则 403 `enduser_row_rule_required`。
- [回调页被嵌入或泄露查询参数] → `postMessage` 固定目标 origin；fragment 回传；`no-store`、`no-referrer`、CSP。
- [state 重放 / CSRF] → 服务端保存 state，一次性、10 分钟过期，绑定项目与 provider。
- [登录 CSRF：攻击者把自己的 `login_code` + `state` 塞给受害者浏览器] → SDK 在发起授权时把 `state` 存入 `sessionStorage`，兑换前 MUST 校验回传 `state` 与本地一致，否则丢弃。
- [终端用户被停用后 token 仍有效] → 双主体守卫每次请求复核终端用户状态。
- [授权 code 明文落库] → 仅短期（≤10 分钟）保存，兑换后立即清空；也可改为回调时即兑换、只落库 provider 用户标识，实施时二选一并在 design 实施记录说明。
- [secret 明文存系统库] → 与现有 LLM 供应商凭据同级；响应、日志、审计不回显。若后续引入系统库字段加密，一并迁移。
- [Google 回调地址配置错误] → 控制台展示完整回调地址并提示登记；兑换失败返回 `oauth2_exchange_failed`，日志只记 provider 错误类别。
- [浏览器跨域] → CORS 默认关闭；浏览器直连需显式开启并配置精确 origin。文档写明。
- [多实例] → SimpleBase 为单写实例，授权流程表不需要跨实例同步。

## Migration Plan

1. 新增系统表，存量项目无记录，等同于全部 provider 停用。
2. 新增路由与错误码；既有路由行为不变。
3. 集合文档路由的双主体守卫默认只对终端用户 token 生效；没有终端用户 token 的请求走原平台鉴权，行为不变。
4. 回滚：移除新增路由与双主体守卫即可；新增表保留不影响旧版本。

## Open Questions

无。用户原话已确定：参考 PocketBase、系统自带 OAuth2 API、每项目自带、封装 gosdk / jssdk、API 预览与用户管理提供接口预览和管理界面、只写 OpenSpec。能由这些诉求与 PocketBase 参考确定的，已在上文写成决策。
