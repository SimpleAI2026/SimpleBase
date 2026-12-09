# Tasks

## 1. 个人项目持久化与项目归属事务

- [x] 1.1 在 `internal/systemdb/schema.go` 增加 `sys_personal_projects`，在 `catalog.Project` 增加 `Personal`，并让项目查询与列表通过关联结果填充该字段；运行 systemdb/catalog 仓储测试，验证已有同名普通项目仍为 `personal=false`。
- [x] 1.2 为 catalog 仓储增加个人项目查询及“项目 + 所有者 + 个人标识”事务写入，提交后触发既有写后同步；用失败注入和重复调用测试验证事务无半写入、重复读取返回同一项目。
- [x] 1.3 为有所有者的普通项目增加“配额计数 + 项目 + 所有者”事务能力和非个人项目计数查询，保留无所有者 API Key 项目路径；用仓储测试验证个人项目不计数、普通项目计数及事务回滚。

## 2. catalog 领域供给、配额与保护

- [x] 2.1 实现 `EnsurePersonalProject` 的用户级串行锁、锁内重查、固定 `myspace` 名称和自动项目 ID，并让普通创建拒绝手工名称 `myspace`；运行 `go test ./internal/catalog`，覆盖三类角色、已有同名项目、重复及并发供给。
- [x] 2.2 扩展 `CreateProjectInput` 和 `CreateProject` 以解析最终所有者，按所有者角色执行最多 2 个非个人项目的检查，并使用同一用户锁覆盖计数到提交；测试 0/1/2/存量超限、超管代建、超管自身、管理员只读、无归属 API Key 和并发竞争最后一个配额。
- [x] 2.3 增加 `ErrProjectQuotaExceeded`、`ErrMyspaceProtected` 与统一个人项目可删除性校验，不新增项目删除路由；运行领域及错误映射测试，验证个人项目删除被拒绝而项目内数据库规则不变。

## 3. 登录供给与组合根装配

- [x] 3.1 在 `auth.SessionService` 增加不依赖 catalog 的登录供给回调，在 Login 和 IssueAfterPasswordChange 的令牌签发前调用、Refresh 不调用；运行 `go test ./internal/auth`，验证供给失败时没有新会话/token、初始改密路径会供给、刷新不补建。
- [x] 3.2 在 `internal/app` 装配 catalog 到 auth 的窄适配并补默认租户，供给成功后失效项目权限缓存；用真实仓储的应用级测试验证首次/重复/并发登录、现有用户补建、登录后立即可访问 myspace，以及 admin 写权限没有放宽。

## 4. 项目 HTTP 契约与文档

- [x] 4.1 在 `cataloghttp` 将超管的 `owner_user_id` 传入领域输入，移除创建后的二次归属写入，在项目响应中增加 `personal`，并映射 `project_quota_exceeded` / `myspace_protected`；用 fake service handler 测试验证最终所有者、布尔字段、403 错误及无归属 Key 兼容。
- [x] 4.2 更新现有项目列表/创建接口的中英文说明，记录 `personal`、保留名和配额错误，不改变路由或既有错误信封；运行 `go test ./internal/api -run 'TestRouteDocs|TestKernelResidueFiles'` 并核对公开接口预览。

## 5. 控制台个人标识与统一配额体验

- [x] 5.1 在项目 wire 类型、converter、前端契约和项目状态中增加 `personal`，实现仅供 `user` 角色使用的 `used/remaining/quotaExceeded` 共享派生状态；运行相关 Vitest，验证同名项目识别、0/1/2/超限计数及其他角色/API Key 不显示个人配额。
- [x] 5.2 将共享配额状态接入项目切换器、新建项目弹窗与首页提示词建项目流程，达到上限时阻止所有入口，收到服务端 `project_quota_exceeded` 时提示并刷新列表；用真实交互组件测试验证可用、禁用、竞态错误和创建成功后的计数刷新。
- [x] 5.3 为个人 `myspace` 增加个人空间标识并隐藏项目删除入口，补齐 `zh-CN` / `en-US` 文案；运行组件测试与 i18n 测试，验证不依赖名称隐藏删除、普通项目体验不变且语言 key 集合一致。

## 6. 全链路验收

- [x] 6.1 对后端改动执行 gofmt、`CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`go vet`、相关包 race 测试、`go test ./...`、架构门禁和内核文件清单测试，确认无新增依赖且全部门禁通过。
- [x] 6.2 在 `ui` 执行 `yarn typecheck && yarn test && yarn build`，确认类型、覆盖率和构建均通过。
- [x] 6.3 运行真实服务及控制台 E2E，逐项验收三类角色登录即有 myspace、现有用户补建、普通用户最多额外 2 个项目、超管代建计入目标用户、存量超限不删数据、个人项目无删除入口，以及无归属 API Key 行为不变。
