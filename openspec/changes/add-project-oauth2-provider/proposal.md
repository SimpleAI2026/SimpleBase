# Proposal

## Why

客户希望像使用 PocketBase / Supabase 那样，让自己应用的终端用户通过 Google 等 OAuth2 provider 登录，然后在浏览器 JS 里直接把数据写到 SimpleBase。SimpleBase 目前做不到：

1. 终端用户只有「用户名 + 口令」注册 / 登录（`POST /v1/projects/:projectID/end-users/signup|login`、`GET .../end-users/me`），没有 OAuth2 provider 配置，也没有 OAuth2 登录 API。
2. 终端用户 JWT（`aud=enduser`，24h，无 refresh）被平台鉴权链一律拒绝（`internal/auth/middleware.go`），进不了集合文档 API。
3. 集合文档 API 已有 owner 行级规则（`off | owner_read | owner_write`），但行归属主体只有 `user:<id>` 或 `key:<id>`。把带写权限的 scoped API Key 放进浏览器，等于所有访客共用同一个 `key:<id>`，无法做到「每个终端用户只写自己的行」。
4. gosdk（`packages/go-sdk`）与 jssdk（`packages/js-sdk`）都没有终端用户或 OAuth2 封装；控制台「API 预览」「用户管理」也没有 OAuth2 接口预览与 provider 管理。

PocketBase 的做法可以直接借鉴：OAuth2 provider 配在 auth 集合上，`clientId` / `clientSecret` 只存服务端，序列化集合时清空 `clientSecret`；公开的 `auth-methods` 只返回 provider 名、`state`、`authURL` 与 PKCE 参数；登录成功后签发 PocketBase 自己的 auth token，客户端之后带这个 token 调 records API，由规则（如 `owner = @request.auth.id`）限制行。上一轮已经向用户说明：**OAuth 应用的 client secret 只放服务端；浏览器 JS 直写后端时带的是用户登录后拿到的会话 token，不是 provider secret。**

## What Changes

- **每个项目自带项目级 OAuth2 能力**
  - 项目创建后即具备项目级 OAuth2 provider 配置入口与 OAuth2 登录 API，不需要另装模块、插件或单独开通。
  - 「自带」指配置与 API 可用；内置 provider 默认全部停用。项目管理员填入该 provider 的 client id 与 client secret 并启用后，终端用户才能通过它登录。
- **参考 PocketBase 的项目级 OAuth2 provider 配置**
  - P0 内置 provider 只有 `google`。PocketBase 内置的其余 provider 本期不纳入（清单见 `design.md`），后续按 provider 逐个追加。
  - client secret 只存服务端系统库；任何 API 响应、OpenAPI 示例、日志、审计都 MUST NOT 回显 secret。读取配置只返回 `secret_configured` 布尔值。
  - 项目级配置还包括：允许的前端回跳地址白名单、是否允许 OAuth2 自动注册新终端用户。
- **系统提供的 OAuth2 API（新增路径，沿用 `/v1/projects/:projectID/...` 风格）**
  - 列出可用登录方式：`GET /v1/projects/:projectID/end-users/auth-methods`
  - 发起授权：`POST /v1/projects/:projectID/end-users/oauth2/start`
  - 回调：`GET /v1/projects/:projectID/end-users/oauth2/callback`
  - 用 code 换本系统终端用户会话：`POST /v1/projects/:projectID/end-users/oauth2/exchange`
  - 管理：provider 配置读写、回调地址查询、终端用户列表与 OAuth 身份关联查看 / 解绑。
  - 不照抄 PocketBase 的 `/api/collections/{collection}/...` 与 `/api/oauth2-redirect` 路径；不兼容 PocketBase 客户端协议。
- **登录成功后签发 SimpleBase 终端用户会话**
  - 与口令登录共用同一签发逻辑：JWT `aud=enduser`、`type=enduser`、携带 `project_id`、有效期 24h、本期不引入 refresh token。
  - OAuth 身份与终端用户的关联按 `(project_id, provider, provider_user_id)` 记录；P0 不按邮箱自动合并账号。
- **客户端 JS 直写：集合文档 API 接受终端用户会话**
  - 在既有集合文档路由上增加一个受控入口：终端用户 token 只在「集合文档的列表 / 按 id 读取 / 创建 / 更新 / 补丁 / 删除」上被接受。
  - 终端用户只能访问对该操作带 owner 限制的集合：读要求 `owner_read` / `owner_write`（或引用 `@request.auth.id` 的表达式），写要求 `owner_write`（或同类表达式）。归属值固定为 `enduser:<id>`；token 每次请求复核终端用户未停用。
  - 集合管理、schema、meta、导入导出、聚合、批量、SQL、KV、对象存储、实时订阅等其余平台 API 继续拒绝 `aud=enduser`。
  - SQL 通道不因 OAuth 终端用户放开，也不为终端用户注入行级过滤；终端用户 token 调 SQL 一律拒绝。
- **gosdk 与 jssdk 封装**
  - 列出登录方式、发起 OAuth、处理回调、兑换会话、保存会话、带终端用户 token 读写集合。方法名为规范建议，尚未实现。
- **控制台**
  - 「API 预览」：在「身份与访问」分组展示 OAuth2 接口及 provider 管理接口的请求 / 响应示例；secret 用占位符。
  - 「用户管理」：新增项目级「终端用户」与「OAuth2 登录」两个页签，用于 provider 启用 / 停用、填写 client id、secret 只写不回显、展示应登记到 provider 的回调地址，以及查看终端用户与 OAuth 身份的关联。
- **安全**
  - 服务端生成并保存 `state` 与 PKCE `code_verifier`（S256），一次性、短期有效；回调地址由服务端决定并要求在 provider 控制台登记；`postMessage` 回传只发给白名单内的前端 origin；CORS 仍默认关闭，浏览器直连需显式开启。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `identity-access`：项目自带的项目级 OAuth2 provider 配置与 secret 边界；OAuth2 登录 API（登录方式、发起、回调、兑换）；OAuth 身份与终端用户关联；终端用户会话签发；集合文档 API 的终端用户受控入口与其余平台 API 的拒绝边界。
- `data-service`：集合文档 API 对终端用户主体的行级约束（要求启用行级规则、写入强制 `owner_write`、归属 `enduser:<id>`）；SQL 通道拒绝终端用户。
- `console-ui`：「API 预览」中的 OAuth2 接口示例；「用户管理」中的 OAuth2 provider 管理与终端用户 / OAuth 身份关联查看。
- `dev-experience`：gosdk 与 jssdk 的终端用户 OAuth2 封装与带终端用户 token 的集合访问。

## Impact

- **既有公开 API**：不改既有路径、方法与错误信封 `{"error":{"code","message","request_id"}}`；只新增路径与新增错误码。既有 `end-users/signup|login|me` 行为不变。
- **安全边界变化**：平台鉴权链对 `aud=enduser` 的拒绝保持不变，只在集合文档路由上增加一个显式的终端用户分支。详见 `design.md`「终端用户会话与集合写入」。
- **受影响代码落点（实施阶段）**：`internal/auth`（终端用户、OAuth 身份）、`internal/api/iamhttp`（OAuth2 与管理 handler）、`internal/api/router.go` / `routes_v1.go`（新增公开路由、集合文档路由的双主体守卫）、`internal/api/datahttp` 与 `internal/collection`（终端用户行级判定）、`internal/systemdb`（新增系统表）、`internal/api/route_docs.json`、`ui/src/pages/ApiPreview.vue`、`ui/src/pages/Users.vue`、`packages/go-sdk`、`packages/js-sdk`。
- **依赖**：PocketBase 的 OAuth2 基于 `golang.org/x/oauth2`。SimpleBase 根 `go.mod` 已有 `golang.org/x/oauth2 v0.35.0 // indirect`（经 `internal/agentbridge` → `gocloudagent/mcp` 引入）；PKCE S256 可用标准库 `crypto/sha256`。本变更不需要新增第三方依赖；实施时若直接 import，只是把它提升为直接依赖。本轮不改 `go.mod`。
- **数据迁移**：新增系统表用于 provider 配置、OAuth 身份关联、授权流程状态；存量项目默认没有任何启用的 provider，存量终端用户与口令登录不受影响。
- **嵌套模块**：不涉及 `godatabase` / `gocloudagent` / `gosandbox` / `gofunction`，它们仍不得 import 根模块。
