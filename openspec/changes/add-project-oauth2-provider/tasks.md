# Tasks

按可独立验收分组。第 1 组交付服务端 OAuth2 登录闭环；第 2 组让终端用户会话能写集合文档；第 3、4 组分别封装 gosdk 与 jssdk；第 5、6 组是控制台两个界面；第 7 组是整体验收。

状态标记：`[x]` 已完成；`[ ]` 未完成（行尾「缺口」说明已做到哪一步）。

## 1. 服务端 OAuth2 API 与项目自带配置

- [x] 1.1 系统库新增表：项目级 provider 配置、OAuth 设置（回跳白名单、自动注册）、终端用户 OAuth 身份关联、授权流程状态；经 `internal/auth` 领域服务访问，架构门禁基线不升。
  - 证据：`internal/systemdb/schema.go` 的 `sys_project_oauth_providers` / `sys_project_oauth_settings` / `sys_end_user_oauth_identities` / `sys_end_user_oauth_flows`（含 `redirect_uri` 列）。
- [x] 1.2 provider 适配层：P0 只实现 `google`（授权地址、token 地址、用户信息地址、scope、`sub` 标识）；预留按 provider 扩展的接口，不接入其他 provider。
  - 证据：`internal/auth/oauth2.go` 的 `OAuth2ProviderGoogle` 与 endpoint 常量。
- [x] 1.3 管理接口：`GET .../end-users/oauth2/providers`、`PUT .../end-users/oauth2/providers/:provider`、`GET|PUT .../end-users/oauth2/settings`，要求 `project_admin`；响应只返回 `secret_configured`；更新省略 secret 时保留原值；审计只记 provider、启用状态、`secret_changed`。
  - 证据：`internal/api/iamhttp/oauth2_handler.go`；`internal/api/routes_v1.go` 的 `mountOAuth2AdminRoutes`。
- [x] 1.4 公开接口：`GET .../end-users/auth-methods`、`POST .../end-users/oauth2/start`；服务端生成 `state` 与 PKCE S256 `code_verifier` 并保存，10 分钟过期；校验 `return_url` origin 在白名单。
  - 证据：`start` 中 `code_challenge_method=S256`、`oauth2FlowTTL = 10 * time.Minute`。
- [x] 1.5 回调：`GET .../end-users/oauth2/callback`；校验 `state`（存在、未过期、未使用、项目匹配）；保存授权 code，生成一次性 `login_code`（只存哈希）；回调页 `postMessage` 到 `return_url` origin 或 fragment 跳转；响应头 `no-store`、`no-referrer`、CSP。
  - 证据：`oauth2CallbackPage` + `Cache-Control: no-store` / `Referrer-Policy: no-referrer` / CSP。
- [x] 1.6 兑换：`POST .../end-users/oauth2/exchange`；服务端用保存的授权 code、`code_verifier` 与 secret 换 token 并取用户信息；按 `(project_id, provider, provider_user_id)` 关联或按自动注册开关新建终端用户；停用终端用户拒绝；签发与口令登录相同的终端用户会话。
- [x] 1.7 管理接口：`GET .../end-users`（终端用户分页列表附 OAuth 身份）、`DELETE .../end-users/:endUserID/oauth2/identities/:provider`（解除关联，写审计）。
- [x] 1.7a 防滥用：每项目未完成授权流程上限（429 `oauth2_too_many_pending`）；`redirect_uri` 取配置的对外基址而非请求头；回调在 `window.opener` 为空时回退 fragment 跳转。
- [x] 1.7b 过期授权流程定期清理的装配：`OAuth2Service.CleanupExpiredFlows` 已实现，但未挂到启动维护任务。
  - 证据：`internal/app/assemble_auth.go` 在 writer 实例启动时立即清理，并每 10 分钟清理一次，随 `schedulerBaseCtx` 关停；`TestB4_AuthServicesAndSeedAssembled` 通过。
- [x] 1.8 新增错误码进入统一错误映射：`oauth2_provider_disabled`、`oauth2_return_url_not_allowed`、`oauth2_login_code_invalid`、`oauth2_exchange_failed`、`oauth2_signup_disabled`；错误信封形状不变。
  - 证据：`internal/api/iamhttp/oauth2_handler.go` 的 `startError` / `Exchange` 分支。
- [x] 1.9 测试：项目新建后配置可读且默认停用；secret 不回显；`state` 重放 / 过期 / 跨项目；`login_code` 重放；白名单外 `return_url`；首次与再次 OAuth 登录；用 mock provider 覆盖兑换成功与失败。
  - 证据：`internal/auth/oauth2_test.go` 覆盖默认配置、白名单、完整首次/再次流程、两类一次性重放、过期与跨项目 state、停用终端用户、自动注册关闭、secret 保留、待处理上限与 mock provider 失败；`internal/api/iamhttp/oauth2_handler_test.go` 验证响应只暴露 `secret_configured`。
  - 修复：回调现在拒绝已接收授权 code 的 pending 流程，避免兑换前重放 state 刷新 login_code。
- [x] 1.10 依赖核对：确认 `golang.org/x/oauth2` 已是根 `go.mod` 的 indirect 依赖；若直接 import 则提升为直接依赖，不新增第三方模块；四个嵌套模块不 import 根模块。
  - 结论：实现走自建 `OAuth2HTTPExchanger`（`net/http`），未直接 import `golang.org/x/oauth2`，无需提升为直接依赖。

## 2. 终端用户会话与集合写入

- [x] 2.1 双主体守卫：只在 6 个集合文档路由（列表、按 id 读取、创建、更新、补丁、删除）上接受与路径项目一致的有效终端用户 token；其余路由保持平台鉴权链拒绝 `aud=enduser`。
  - 证据：`internal/api/enduser_data_guard.go`、`routes_v1.go` 中 6 处 `endUserMiddleware(endUserGuard)`。
- [x] 2.2 终端用户主体：注入终端用户主体，归属值为 `enduser:<id>`，不赋予任何平台权限。
- [x] 2.3 行级约束：终端用户读要求集合为 `owner_read` 或 `owner_write`，写要求 `owner_write`；否则 403 `enduser_row_rule_required`；创建时覆盖归属字段为 `enduser:<id>`；越权返回 `forbidden_row`。
  - 证据：`internal/api/datahttp/access_rule.go` 的 `endUserCanRead` / `endUserCanWrite` / `endUserRowRuleRequired`。
- [x] 2.3a 守卫每次请求复核终端用户存在且未停用；更新 / 补丁拒绝修改 owner 字段；与 `add-row-rules-remote-databases-and-vectors` 对齐：表达式规则下按「是否引用 `@request.auth.id`」判定 owner 限制，`@request.auth.role` 对终端用户取 `enduser`。
  - 证据：`EndUserDataGuard` 的 `lookup` 复核；`data_handler.go` 的 owner 字段篡改检查 + `PreserveOwner`；`accessSubjectOf` 对终端用户取 `role=enduser`。
- [x] 2.4 SQL 通道：确认终端用户 token 调 SQL 查询 / 执行返回 401；文档说明终端用户只能经集合文档 API 访问数据。
  - 证据：`internal/auth/middleware.go` 的 §8.2.6 密钥域隔离；`docs/data/sql.md` 说明。缺口：无专门单测锁定。
- [x] 2.5 测试：路由清单锁定测试（只有 6 个集合文档路由接受终端用户）；跨项目 token 401；`off` / `owner_read` / `owner_write` 三种规则下的读写矩阵；伪造归属字段被覆盖；SQL、KV、实时订阅、集合管理对终端用户 401。
  - 证据：`internal/api/enduser_data_guard_test.go` 用 AST 锁定六条路由并覆盖跨项目、停用及 SQL/KV/实时/导出/聚合/批量等 401；`internal/api/datahttp/enduser_access_rule_test.go` 覆盖三模式矩阵、创建覆盖伪造 owner 与更新拒绝篡改。
  - 修复：`Principal.Actor()` 统一终端用户 `enduser:<id>` 域；终端用户 create 在 owner_read 下正确拒绝，表达式 owner 准入只认 `@request.auth.id`。

## 3. gosdk

- [x] 3.1 新增终端用户 OAuth2 封装（方法名为规范建议）：`EndUsers().AuthMethods`、`EndUsers().ExchangeOAuth2`、`EndUsers().Me`。
- [x] 3.2 新增 `WithEndUserToken`，派生带终端用户 token 的客户端，用于集合文档读写。
- [x] 3.3 管理封装：`EndUsers().ListOAuthProviders` / `UpdateOAuthProvider`（项目管理员凭据）。
- [x] 3.4 SDK 不提供 provider secret 配置项；错误映射沿用统一错误对象；补单测与 README 示例（示例用占位符）。
  - 证据：`packages/go-sdk/endusers.go`、`endusers_test.go` 与 README OAuth2 示例；`UpdateOAuthProvider` 仅接受 enabled/client_id，secret 只在服务端控制台写入；`go test ./packages/go-sdk` 通过。

## 4. jssdk

- [x] 4.1 新增 `client.endUsers.authMethods()`、`client.endUsers.oauth2.start()`、`client.endUsers.oauth2.exchange()`、`client.endUsers.me()`。
- [x] 4.2 弹窗模式 `signInWithPopup`：发起时把 `state` 存入 `sessionStorage`；打开 `auth_url`，同时监听 `postMessage`（校验 `event.origin` 为 SimpleBase origin）与 `BroadcastChannel`（弹窗落到 `return_url` 后由 `completeRedirect()` 广播，应对 COOP 导致 `opener` 为空）；兑换前校验 `state` 与本地一致，防登录 CSRF。
- [x] 4.3 整页跳转模式 `completeRedirect()`：从 fragment 读取 `login_code` 与 `state`，兑换后清理 fragment。
- [x] 4.4 会话保存：`client.endUsers.session` 本地保存 / 读取 / 清除与过期判断；不实现 refresh。
- [x] 4.5 `createClient` 允许用终端用户 token 代替 `apiKey`（二者至少一个）；`client.asEndUser(session)` 派生终端用户作用域客户端。
- [x] 4.6 文档：浏览器只放终端用户会话；写权限 API Key 与 provider secret 只留服务端；浏览器直连需开启 CORS。补 Vitest。
  - 证据：`packages/js-sdk/src/endUsers.ts`、client/types/http 接线、README 与 `src/__tests__/endUsers.test.ts`；`yarn typecheck`、`yarn test`（150 项）、`yarn build` 通过。

## 5. 控制台 API 预览

- [x] 5.1 在 `internal/api/route_docs.json` 为新增 OAuth2 公开接口与管理接口补充中英文描述，确认归入「身份与访问」分组。
  - 证据：10 个 OAuth2 公开/管理操作均有中英文条目；OpenAPI 归入 `iam`，`TestRouteDocs*` 通过（同时补齐既有 vector-search 条目）。
- [x] 5.2 请求 / 响应示例中 `client_secret`、`state`、`login_code`、授权 code、会话 token 使用占位符。
- [x] 5.3 回调接口标记为不支持页面试跑；provider 配置写接口的 secret 输入为密码型。
- [x] 5.4 补前端测试与路由文档一致性测试。
  - 证据：`internal/api/oauth2_route_docs_test.go` 与 `ui/tests/ApiPreview.test.ts` 覆盖分组、公开安全标记、占位符、回调禁试跑及密码框；前端单独测试 12 项通过。

## 6. 控制台用户管理界面

- [x] 6.1 「用户管理」新增项目级页签「OAuth2 登录」：provider 列表、启用开关、client id、secret 只写输入、回调地址展示与复制、回跳白名单、自动注册开关。
- [x] 6.2 「用户管理」新增项目级页签「终端用户」：分页列表（标识、显示名、状态、创建时间、OAuth 身份），解除关联需二次确认。
- [x] 6.3 页签可见性：平台账号页签保持仅 `superadminl1`；两个新页签对当前项目的项目管理员可见；跟随当前项目切换。
- [x] 6.4 中英文文案、三态（加载 / 空 / 错误）、组件测试。
  - 证据：`OAuth2ProvidersPanel.vue`、`EndUsersPanel.vue`、`Users.vue`，平台 API 类型/转换/ mock 与中英文案齐全；`UsersOAuth2.test.ts` 4 项与既有 Users/API 预览测试通过，`yarn typecheck` 通过。

## 7. 验收

- [x] 7.1 端到端：配置 Google → jssdk 弹窗登录 → 得到终端用户会话 → 在 `owner_write` 集合写入并只读到本人行；另一终端用户读不到该行。
  - 证据：`internal/app/oauth2_enduser_flow_test.go` 用真实 App + mock Google 完成配置、start/callback/exchange、两名终端用户写入与相互隔离；`packages/js-sdk` 弹窗测试覆盖 state/origin、BroadcastChannel 与保存会话。
- [x] 7.2 安全核对：所有响应、OpenAPI、API 预览、日志、审计中无 client secret；回调不回传会话 token；终端用户 token 调 SQL 与其他平台 API 为 401。
  - 证据：provider 响应与 OpenAPI 测试、真实流程响应/回调检查、SQL/KV/实时/集合管理 401 测试均通过；审计只记 provider/enabled/secret_changed。
- [x] 7.3 兼容核对：既有 `end-users/signup|login|me`、平台登录、API Key、集合文档 API 对项目成员的行为不变；错误信封不变。
  - 证据：既有 end-user 路由、登录、API Key、集合与错误映射测试在全量根测试中通过；新增真实 App 流程同时验证既有项目成员管理路径。
- [ ] 7.4 门禁：build / vet / `go test` / 架构门禁 / `gofmt`；前端 `yarn typecheck && yarn test && yarn build`；SDK 测试。
  - 已通过：build/vet、架构门禁、相关 Go 包、前端 179 文件/1774 项、前端构建、Go/JS SDK 与 gofmt。
  - 阻塞：根 `go test ./...` 仍包含预存在的 `openspec/changes/simplify-backend-modules/evidence/forensics` 重复 main/skipDirs 编译错误；本变更相关包均通过。
- [x] 7.5 `openspec validate add-project-oauth2-provider --strict` 保持通过。

## 实施进度核对（2026-12-09）

- 服务端 OAuth2、定期清理、六路由双主体守卫与行归属、Go/JS SDK、API 预览、用户管理和端到端验收均已实现。
- 真实 App + mock Google 验证了双用户 owner_write 隔离；过程中修复了 state 回调重放、终端用户 actor 域、平台/项目中间件与独立验签密钥、项目 tenant 继承问题。
- 当前 40/41。仅 7.4 因预存在的 forensics 重复声明无法将根 `go test ./...` 标为全绿；本变更相关门禁均通过。尚不可 archive。
