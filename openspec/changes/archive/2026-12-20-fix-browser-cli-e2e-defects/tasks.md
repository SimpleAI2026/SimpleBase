# Tasks

## 1. 前置确认

- [x] 1.1 记录基线：`git status --short` 存档（工作区含他人未提交改动，只在其上增量修改）；检索 `packages/go-sdk`、`packages/js-sdk`、`docs/`、`examples/`、`tests/` 对 SQL 错误 `internal_error` 的依赖，结论写入 `design.md` 末尾「实施记录」。
- [x] 1.2 取得 `design.md`「待确认决策」1–5 的答复；若与推荐默认不同，先更新 `design.md` 与受影响的 spec / tasks 再继续。

## 2. 导航与旧路径（G-26 / G-23）

- [x] 2.1 `NavMenu.vue` 恢复 `defineEmits<{ (e: 'navigate'): void }>()` 与 `<router-link @click="emit('navigate')">`，不改 `DefaultLayout.vue`；改写 `ui/tests/simple-components.test.ts` 的「NavMenu emits navigate on link click」：链接必须存在、点击后 `emitted('navigate')` 长度为 1。以 `cd ui && yarn vitest run tests/simple-components.test.ts tests/DefaultLayout.test.ts` 验证。
- [x] 2.2 `router/index.ts` 根级重定向列表加入 `'runs'`；`ui/tests/router.test.ts` 补 `/runs?status=failed → /console/agent-runs?status=failed` 与 `/console/runs` 的断言。
- [x] 2.3 （需 1.2 授权）`ui/vite.config.ts` 代理键 `'/go'` → `'^/go/'`，只改这一行；`ui/tests/arch-conventions.test.ts` 补「`/go` 代理键必须锚定且不匹配 `/gofunctions`」的源码断言。未授权则跳过并在 `ui/AGENTS.md` 记录 `/gofunctions` 的开发环境限制。
- [x] 2.4 `ui/AGENTS.md` 末尾「路由 redirect」一行补 `/runs`（及 2.3 的代理说明）。

## 3. 会话 URL 与运行监控空态（A-05 / A-13）

- [x] 3.1 `composables/agent-thread-actions.ts` 的 `removeThread` 在「删除当前会话且分区无其他会话」分支补 `opts.replaceQuery({ thread: undefined })`；`ui/tests/useThreadNavigation.test.ts` 补「删最后一个会话 → query 清 `thread` 保留 `tag`」与「仍有会话 → 选首条」两条用例。
- [x] 3.2 `composables/useGlobalRunsFeed.ts`：任务函数改返回 `runs.value.length > 0`；`load` 增加 `silent` 选项并让轮询 tick 在「已 settled 且无数据且无前台加载」时走静默分支（取回非空才 `state.settle(true)`，空或失败不动状态）。补测试：搜索无结果显示空态且搜索框保留、清空恢复、空态下 tick 不出现 pending / 占位、空态下取回新记录切换为列表、有前台加载在途时 tick 跳过。位置：现有运行监控页与 composable 测试所在文件（`ui/tests/agent-acp-pages.test.ts`、`ui/tests/agent-acp-composables.test.ts`）。

## 4. 口令错误不登出（G-20）

- [x] 4.1 `services/http.ts` 响应拦截器在匿名认证路径判断之后、refresh 分支之前，对 `status === 401 && code === 'invalid_credentials'` 直接 reject（不 refresh、不 `notifyUnauthorized`）；`ui/tests/http.test.ts` 补：错口令 401 不触发 refresh 与登出、令牌类 401（无 `invalid_credentials`）仍刷新重放、登录 / 初始改密路径行为不变。

## 5. API 预览示例复制（API-03 / API-07）

- [x] 5.1 `pages/ApiPreview.vue` 示例卡片头加「复制」按钮（可见文本复用 `common.copy`，不加 `aria-label`，带 `data-copy-snippet`），调用 `copyText`；`locales/{zh-CN,en-US}.ts` 新增 `pages.apiPreview.snippetCopied`。`ui/tests/ApiPreview.test.ts` 补：三个按钮存在、点击后剪贴板内容等于对应示例原文且路径占位符已替换并编码、失败走 `common.copyFailed`；以 `cd ui && yarn vitest run tests/ApiPreview.test.ts tests/i18n.test.ts` 验证。

## 6. SQL 语句错误可读（DB-04）

- [x] 6.1 新增 `internal/api/datahttp/sql_errors.go`（沿用文件头注释块）：`writeSQLError`、引擎前缀白名单、首行提取与 300 rune 截断。`sql_errors_test.go` 表驱动覆盖：DuckDB 各类前缀 / SQLite 代表消息 → `400 sql_error`；`IO Error` / `Out of Memory` / `INTERNAL` → 保持 500；已知哨兵（`context.DeadlineExceeded`、`ErrRowLimitExceeded`、`ErrWriteConflict`、`ErrSystemProtected`）优先且不被误标；多行消息只取首行、不含 `LINE 1:` 回显与 `Candidate bindings`；超长截断。
- [x] 6.2 `sql_handler.go` 的 `Query` 与 `Execute` 的 `lease.*` 错误分支改用 `writeSQLError`，`Batch` 不改；handler 测试补：查询不存在的表 → 400 `sql_error`、执行违反约束 → 400 且数据不变、系统库查询语句错误同样只返回首行、写路径系统库仍被拒绝。以 `CGO_ENABLED=1 go test ./internal/api/datahttp` 验证。
- [x] 6.3 按 1.1 的检索结论同步 SDK / 文档 / 示例中对 SQL 错误码的描述（若无依赖则在 `design.md` 记录「无需同步」）。

## 7. 用户名格式（US-06）

- [x] 7.1 `internal/auth/user.go`：新增 `ErrInvalidUsername` 与 `^[a-z0-9][a-z0-9_.-]{0,63}$` 校验（在 `normalizeUsername` 之后，空串也走此错误），只作用于 `UserService.Create`；补 `internal/auth` 测试：合法（含大写被规整）、含空格 / 标点、空白、65 位、以 `_` 或 `.` 开头被拒，既有测试用户名不受影响，登录与更新路径不校验。
- [x] 7.2 `httpkit.SentinelErrorMappings` 登记 `{auth.ErrInvalidUsername, 400, "invalid_username", …}`；`iamhttp.mapUserErr` 同步分支；`iamhttp` handler 测试补非法用户名 → 400 `invalid_username` 且不落库。以 `CGO_ENABLED=1 go test ./internal/auth ./internal/api/iamhttp ./internal/api/httpkit` 验证。
- [x] 7.3 `components/platform/UserFormModal.vue`：加 `usernameError`（trim 后非空且不合规时经 `TextField` 的 `error` 显示），`canSubmit` 同口径；`locales` 新增 `components.userForm.usernameInvalid` 并更新 `usernameDesc`（中英同步）；`ui/tests/UserFormModal.test.ts` 补非法用户名显示错误且创建按钮禁用、合法恢复。

## 8. KV 新建与触发器编辑（KV-02 / TR-04）

- [x] 8.1 `components/databases/kv/KvCreateKeyModal.vue`：写入前 `EXISTS` 预检，回复 `> 0` 提示并保持弹窗；String 写入带 `nx: true`，`null` 回复按已存在处理；`locales` 新增 `components.kvCreate.keyExists`（中英）。`ui/tests/KvModals.test.ts` 补：已存在（String / Hash）被拒且不发写入、全新 Key 成功、`nx` 返回 `null` 被拒、预检失败按错误提示。
- [x] 8.2 `components/gofunction/FunctionTriggerModal.vue` 增加可选 `trigger` prop 的编辑模式：预填全部字段、标题「编辑触发器」、`kind` 禁用、原函数不可用时清空并要求重选、保存走 `api.triggers.patch`、成功提示「触发器已更新」；`locales` 新增 `titleEdit` / `savedEdit`（中英）。`ui/tests/FunctionTriggerModal.test.ts` 补预填、PATCH 载荷、原函数下线、创建模式不回归。
- [x] 8.3 `pages/FunctionTriggers.vue` 在 `canWrite` 下行内增加「编辑」按钮，`openEdit` / `editing` 状态与项目切换清理；`ui/tests/FunctionTriggers.test.ts` 补编辑入口出现、只读不出现、保存后列表刷新；确认 `ui/tests/page-tours.test.ts` 锚点守卫仍通过。

## 9. E2E 用例收紧与复测

- [x] 9.1 把 `tests/e2e/cases` 中对本批缺陷「宽松放行」的断言改为硬断言：`10-triggers/04-edit.sh`（必须有「编辑」入口并保存成功）、`13-api-preview/07-code-snippet.sh`（必须有「复制」且无「复制失败」）、`15-users/06-validation.sh`（非法用户名必须被拒，去掉「当前实现约定」放行）；`07-key-value` 补重复 Key 被拒用例；`02-agents/07-delete-thread.sh` 补删除最后一个会话后 URL 无 `thread`；`00-global` 补 `/runs` 重定向与 375px 抽屉点击后关闭（沿用 `12-mobile-viewport.sh` 口径）。
- [x] 9.2 运行 `tests/e2e/run.sh --only 00-global,02-agents,05-databases,07-key-value,10-triggers,13-api-preview,15-users --fresh`；环境无法启动时保留单测结果并如实记录未完成项。
- [x] 9.3 用 `tests/browser-cli-e2e/cases` 的重测脚本（`retest-*.py` 与 `00-global.py` 等对应批次）复测 11 条原 FAIL，并把结果写回新的 `report/run-*/summary.md`。结果见 `tests/browser-cli-e2e/report/run-20261220-fixverify/summary.md`：10 条已复测并确认修复；其中 DB-04、TR-04、US-06、G-20、A-13 的脚本因写死的 `c.fail`、过时期望或隔离实例无数据，仍显示 FAIL，原因逐条记在报告里；A-05 因运行引擎未启用无法 E2E 复测，仅由单测覆盖。

## 10. 集成验证

- [x] 10.1 对改动 Go 文件运行 `gofmt -l`（须无输出），执行 `CGO_ENABLED=1 go build ./internal/... ./cmd/...`、`CGO_ENABLED=1 go vet ./internal/... ./cmd/...`、`CGO_ENABLED=1 go test ./internal/api/... ./internal/auth/...`、`go test ./internal/app -run TestArchitectureGate`、`go test ./packages/...`。
- [x] 10.2 在 `ui/` 依次运行 `yarn lint:fix`、`yarn lint`、`yarn typecheck`、`yarn test`、`yarn build`，确认静态检查、覆盖率阈值与构建通过，并检查自动修复未改动无关文件。
- [x] 10.3 执行 `openspec validate fix-browser-cli-e2e-defects --strict`；对比 1.1 的基线检查 `git status --short`，确认只含本变更文件、无测试产物、未覆盖他人未提交改动；未改 `go.mod` / `package.json` / `tsconfig.json` / 锁文件（`vite.config.ts` 仅 2.3 一行且已获授权）。

## Workflow follow-up

- 实施与评审完成后执行 `openspec archive fix-browser-cli-e2e-defects`，确认 delta 合入 `console-ui`、`data-service`、`identity-access` 主 specs。
- `fix-mobile-adaptation` 的「移动端导航抽屉随路由关闭」需求尚未归档；本变更只修复其回归，归档顺序不限。
