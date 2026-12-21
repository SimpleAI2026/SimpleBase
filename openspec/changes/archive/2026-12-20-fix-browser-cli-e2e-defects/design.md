# Design

## Context

动机与范围见 `proposal.md`。本变更把 browser-cli E2E 报告（`tests/browser-cli-e2e/report/run-20261220-0930/`）的 11 条 FAIL 逐条对照**当前工作区**源码复核后制定修复。工作区有大量未提交改动（含本变更要触碰的 `NavMenu.vue`、`router/index.ts`、`services/http.ts`、`ApiPreview.vue`、`sql_handler.go`、`errors.go`、`auth/user.go`），实施时只在现有内容上增量修改，不回退他人改动。

约束：不新增依赖；不改 `go.mod` / `package.json` / `tsconfig.json` / `vite.config.ts`（除非获授权，见「待确认决策」）；错误走 `WriteError` + 领域错误，新哨兵登记到 `httpkit.SentinelErrorMappings`；日志与审计不含 SQL 参数；不新增路由故无需改 `route_docs.json`；样式只用 Tailwind 语义 token，文案同时补 `zh-CN.ts` 与 `en-US.ts`。

### 复核结论（与报告的差异）

| 缺陷 | 报告根因是否成立 | 补充 |
| --- | --- | --- |
| A-05 | 成立 | `agent-thread-actions.ts:70-74` 分区无其他会话时只置空 `threadId`，不改 query |
| A-13 | 成立 | `useGlobalRunsFeed.ts:60` 恒 `return true` → `useLoadState.ts:112` 的 `hasData` 恒真；`AgentRuns.vue` 已配 `empty-title` 不可达。修复会引入「空态下轮询闪烁」新风险，见 D2 |
| API-03/07 | 成立 | 页面并无独立「路径预览」控件，替换后的路径只出现在三个示例里；给示例加复制即满足 API-03「复制 cURL」 |
| DB-04 | 成立 | 不止 `query`，`execute` 同样把引擎原始错误交给 `WriteError` 落成 500；`batch` 已把 `err.Error()` 放进响应，保持不变。另：未映射错误会被 `LogUnhandledError` 完整写日志，引擎错误里可能带 SQL 片段 / 参数值，改为 400 后顺带消除 |
| G-20 | 成立，但**修复方式调整** | 报告建议把 `/v1/auth/password` 加进 `ANONYMOUS_AUTH_PATHS`。该表走在 refresh 分支之前，整条路径豁免会让「访问令牌过期时改密」失去静默刷新。改为按错误码 `invalid_credentials` 区分，见 D5 |
| G-23 | **部分成立** | `/runs` 缺根级重定向属实。`/gofunctions` 只在 Vite dev 出现：`vite.config.ts:59` 的 `'/go'` 是前缀匹配；生产环境后端路由是 `/go/:projectID` 分组，`/gofunctions` 正常落到 SPA 回退 |
| G-26 | 成立，且是**回归** | 工作区相对 HEAD 删掉了 `NavMenu.vue` 的 `defineEmits` 与 `@click="emit('navigate')"`，`DefaultLayout.vue:180-185` 的 `onNavigate` 因此永不触发；`fix-mobile-adaptation` 已有对应需求。现有测试 `simple-components.test.ts:355` 从不断言 `emitted`，所以没拦住 |
| KV-02 | 成立 | `KvCreateKeyModal.vue` 直接下发类型化写入；Hash / List / Set / ZSet 对已存在 Key 是合并 / 追加语义（比覆盖更隐蔽），只靠 `nx` 不够 |
| TR-04 | 成立 | `FunctionTriggers.vue` 行操作只有「调用」「删除」；`FunctionTriggerModal.vue` 只会 `create`；后端 `PATCH` 已就绪（`function_trigger_handler.go:72`） |
| US-06 | 成立 | `auth/user.go:203-210` 只做 trim+小写后判空；前端 `UserFormModal.vue:83` 只判非空 |

## Goals / Non-Goals

**Goals:**

- 11 条 FAIL 全部在控制台或 API 层可复测通过，且每条有回归测试。
- 最小改动：复用既有组件、composable、错误协议与剪贴板工具，不引入新模式。
- 不扩大后端公开契约：仅 SQL 语句错误的状态码 / 错误码、新增 `invalid_username` 两处变化。

**Non-Goals:**

- 不处理 5 条环境阻塞与 `observations.md` 的体验观察（G-27 未知路由空白页、SB-02 默认模板空、G-18 备份未启用文案等）。
- 不改 `batch` 的错误返回、不统一全站 SQL 错误文案、不做 SQL 错误的 i18n 翻译（后端自由文本不翻译，沿用 `ui/AGENTS.md`）。
- 不追溯清理已存在的非法用户名账号与 E2E 遗留数据。
- 不为未知路由加兜底页。

## Decisions

### D1 会话删除后的 URL（A-05）

`removeThread` 在「删除的是当前会话且分区已无会话」分支补 `opts.replaceQuery({ thread: undefined })`。`replaceQuery` 已是「合并 + undefined 删键 + 串行排队」语义，天然保留 `tag`。分区仍有会话的分支由 `selectThread` 写 `thread`，不变。

备选：在 `AgentWorkspace` 里 `watch(threadId)` 统一同步 query。否决：现有设计明确把 query 写入挂在事件而非 watch 上（点已选中项不触发 watch），再加一路 watch 会造成双写。

### D2 空态判定与轮询（A-13）

- `load()` 的任务函数返回 `runs.value.length > 0`；`AgentRuns.vue` 不改，既有 `empty-title` / `empty-description`（「没有运行记录 / 换个筛选条件…」）即可到达。搜索框在 `SbListCard` 的 `toolbar` 槽，位于 `SbAsyncRegion` 之外，空态不会卸载它，焦点与输入保持。
- **轮询闪烁**：`useLoadState.run` 开始时置 `pending`，空态（`hasData=false`）下 `showEmpty` 立即为假、`reserving` 为真，会把空态换成不可见占位，每 5 秒一次。为此给 `load` 加 `silent` 选项，只用于定时器 tick：当前已 `settled` 且无数据、且没有前台加载在途（`!state.pending`）时，**不经 `state.run`**，直接取数；取回非空才写入 `runs` 并 `state.settle(true)`，仍为空则什么都不动，失败静默等下一轮。有数据时的轮询保持现状（`refreshing` 轻微降透明度）。
- 不改 `useLoadState`：它被全站共用且覆盖率受阈值约束，行为差异收敛在 `useGlobalRunsFeed`。

备选：让 `useLoadState.run` 增加「静默刷新」选项。否决：影响面是全站，且当前只有这一个带轮询的列表。

### D3 导航抽屉（G-26）

恢复 `NavMenu.vue` 的 `const emit = defineEmits<{ (e: 'navigate'): void }>()` 与 `<router-link … @click="emit('navigate')">`，不动 `DefaultLayout`。`ui/AGENTS.md` 已写明「接线在 `SidebarNav`，`NavMenu` 保持无耦合，不要改成路由 watch」（路由不变时关不掉）。改写 `simple-components.test.ts:355` 为必须存在链接、点击后 `emitted('navigate')` 长度为 1，去掉 `if (link.exists())` 的空转保护。

### D4 旧路径与开发代理（G-23）

- `router/index.ts` 根级重定向列表 `['sql','data','llm','settings']` 加入 `'runs'`，经 `/console/runs` 再到 `agent-runs`（两跳均保留 `query` / `hash`）。
- `vite.config.ts` 代理键 `'/go'` → `'^/go/'`（Vite 以 `^` 开头的键按正则匹配）。`/go/<项目>/<函数>/<导出>` 仍被代理，`/gofunctions` 不再被吞。该文件属于 `AGENTS.md` 硬性约束 4 的受保护文件，**必须在用户明确授权后才改**；未授权则本项只修 `/runs`，`/gofunctions` 作为已知的仅开发环境限制记录在 `ui/AGENTS.md`。
- `router.test.ts` 补 `/runs?status=failed` 与 `/console/runs` 的重定向断言；`arch-conventions.test.ts`（按源码断言的既有惯例）补「`/go` 代理键必须锚定」断言。
- `ui/AGENTS.md` 旧路径清单同步补 `/runs`。

### D5 口令错误与会话失效（G-20）

`services/http.ts` 响应拦截器在 `ANONYMOUS_AUTH_PATHS` 判断之后、refresh 分支之前加一条：`status === 401 && code === 'invalid_credentials'` 直接 `reject(apiError(msg, status, code))`。后端中 `invalid_credentials` 只由登录、终端用户登录、初始改密、已登录改密这四类「提交了口令」的接口产生；令牌类 401 的码是 `unauthenticated` / `invalid_or_expired_token` 等，不受影响，所以：错口令不再触发 refresh+重放+登出；过期令牌下改密仍可静默刷新。`ANONYMOUS_AUTH_PATHS` 保留（它还承担 `/refresh` 自身不递归刷新的作用）。

备选：把 `/v1/auth/password` 加入豁免表（报告建议）。否决理由见「复核结论」。备选 2：后端把改错旧密码改成 403/400。否决：改公开状态码，SDK 与既有客户端口径不一致，且初始改密接口同样返回 401。

### D6 示例复制（API-03 / API-07）

`ApiPreview.vue` 的示例卡片头改为 `flex items-center justify-between`：左 label，右 `Button variant="ghost" size="sm"`（图标 `CopyIcon` + 文案「复制」），点击调用 `utils/clipboard.ts` 的 `copyText(code, t('pages.apiPreview.snippetCopied', { label }), t('common.copyFailed'))`。按钮可见文本复用 `common.copy`（「复制」），**不加 `aria-label`**：既有 E2E（`tests/e2e/cases/13-api-preview/07-code-snippet.sh`）用 `find role button --name 复制` 定位，可访问名称必须就是「复制」；另加 `:data-copy-snippet="snippet.label"` 供按示例区分。新增 1 个 key `pages.apiPreview.snippetCopied`（中英同步，如「已复制 {label} 示例」）。复制内容取 `snippets` 计算属性的 `code`，因此与展示、路径编码天然一致。

### D7 SQL 语句错误（DB-04）

新增 `internal/api/datahttp/sql_errors.go`（只有 `SQLHandler` 一个调用方，按「新代码放哪」留在调用方），提供 `writeSQLError(c, err)`：

1. 先问 `httpkit.Error(err, rid)`：已有映射（`context` 超时 / 取消、`row_limit_exceeded`、`write_conflict`、`writer_unavailable`、`ErrSystemProtected` 等）一律走原路径，保证不被误标。
2. 否则按引擎错误**前缀白名单**判定为语句级错误：DuckDB 的 `Parser Error` / `Syntax Error` / `Catalog Error` / `Binder Error` / `Conversion Error` / `Constraint Error` / `Invalid Input Error` / `Out of Range Error` / `Not implemented Error` / `Mismatch Type Error` / `Dependency Error`，SQLite 的 `SQL logic error` / `no such table|column` / `… constraint failed` / `syntax error` / `datatype mismatch` 等。命中则 `400 sql_error`，`message` = **首行**、去除首尾空白、按 rune 截断到 300。
3. 都不命中（`IO Error`、`Out of Memory`、`INTERNAL`、`Fatal` 等）维持 500，不泄露。

用**文本前缀白名单**而非 `errors.As(*duckdb.Error)`：驱动包只被 `godatabase` 与 `systemdb/traces.go` 引用，API 层不应新增驱动依赖；`godatabase/errmatch.go` 已有同类文本匹配（`IsMissingRelation`）作先例，但该文件工作区有未提交改动且需动嵌套模块，故辅助函数放在 `datahttp` 私有。

取首行的原因：DuckDB 把 `LINE 1: …` SQL 回显与 `Candidate bindings: …` 放在后续行，首行只含类别与对象名；这既避免系统库 `systemSQLReferencesSensitive` 之外的列名经候选清单泄露，也避免把用户 SQL 回显进响应。`Conversion Error: Could not convert string 'abc'…` 的首行会带用户值，该值本来就是请求方自己提交的，响应不会被日志或审计记录（审计只记 SHA-256 与元数据；`APIError.Error()` 仅在内部使用）。

接入点：`Query`（`sql_handler.go:211-214`）与 `Execute`（`:267-270`）的 `lease.*` 错误分支由 `httpkit.WriteError` 改为 `writeSQLError`；`Batch` 不改。前端 `errorMessage()` 已直接透传 `Error.message`，**无需改前端**；补 `sql_errors_test.go` 表驱动测试（两种引擎的代表性消息、已知哨兵优先、截断、非白名单保持 500）与 `sql_handler` 层系统库用例。

备选：把原始错误整段透传。否决：含 SQL 回显与候选清单。备选 2：返回通用「SQL 执行失败」。否决：用户仍无法判断原因，等于没修。

### D8 新建 Key 拒绝重名（KV-02）

`KvCreateKeyModal.vue` 的 `submit()` 在写入前：

1. `api.kv.exec(pid, { type: 'cmd', argvs: ['EXISTS', key] })`，回复 `> 0` → `toast.error(t('components.kvCreate.keyExists', { key }))` 并返回，弹窗保持打开。`EXISTS` 只读，且在项目尚无 KV 存储时回 `0`（`empty` 钩子），不会把「资源未建立」当失败。
2. String 类型的写入同时带 `nx: true`；回复为 `null`（条件不满足）则按「已存在」提示，作为预检与写入之间被并发创建的原子兜底。Hash / List / Set / ZSet 无 `nx`，接受预检的 TOCTOU 窗口（单次点击场景，窗口极小；后端无对应原语，不为此扩展 API）。

`KvTypedArgs` 已有 `nx` 字段，无需改类型。新增 `components.kvCreate.keyExists`（中英）。「修改已有 Key」走编辑器，不受影响。

### D9 触发器编辑（TR-04）

- `FunctionTriggerModal.vue` 增加可选 prop `trigger?: FunctionTrigger | null`：有值为编辑模式。`watch(open)` 里 `resetForm()` 后若编辑则预填 `kind / target / events / funcFile / funcExport / filter / enabled`；`loadFunctions()` 现有逻辑会在 `funcFile` 不在「已发布」列表时改选第一个函数，编辑模式下需改为**保持原值若仍存在，否则清空并要求重选**（`canSave` 已要求函数有效，故不可静默换成别的函数）。
- 标题随模式切换，编辑时为「编辑触发器」（`components.functionTriggerModal.titleEdit`，既有 E2E `10-triggers/04-edit.sh` 以该标题与按钮名「编辑」识别编辑态，沿用其口径）；保存走 `api.triggers.patch(projectId, trigger.id, payload)`，成功提示「触发器已更新」（`savedEdit`，匹配该用例的 `已更新`）；`kind` 选择器在编辑时 `disabled`（改类型会改变 `target` 语义；后端虽允许，但没有需求），仍保留「事件类型」标签。
- `FunctionTriggers.vue` 行操作在 `canWrite` 下增加 `Button variant="ghost" size="sm"`「编辑」（可访问名称就是「编辑」），`openEdit(item)` 设置 `editing` 并打开弹窗；新建仍走 `openCreate`（清空 `editing`）。`@saved="load"` 保持。项目切换时关闭弹窗并清空 `editing`（现有 `onSwitch` 补一行）。
- 页面引导锚点 `function-triggers-row-actions` 仍挂第一行的操作格，不变；需过 `page-tours` 守卫测试。

### D10 用户名格式（US-06）

- `auth/user.go`：`normalizeUsername` 后用 `^[a-z0-9][a-z0-9_.-]{0,63}$` 校验，失败返回新哨兵 `ErrInvalidUsername`（空串也走它，取代当前借用的 `ErrInvalidCredentials`）。只在 `UserService.Create` 校验，登录 / 查询 / 编辑路径不动，所以既有账号不受影响；`BootstrapUsername` 与现有测试用户名（`alice`、`cu-user`、`x`、`personal-user` …）均合法。
- `httpkit.SentinelErrorMappings` 登记 `{auth.ErrInvalidUsername, 400, "invalid_username", "<说明文案>"}`；`iamhttp.mapUserErr` 同步加分支（该函数是本 handler 的本地映射）。文案：`username must be 1-64 characters: letters, digits, '_', '.', '-', starting with a letter or digit`。
- 前端 `UserFormModal.vue`：新增 `usernameError`（trim 后非空且不合规时用 `TextField` 的 `error` 属性显示），`canSubmit` 同口径；`usernameDesc` 文案补充允许字符；新增 `components.userForm.usernameInvalid`（文案含「格式」，如「用户名格式不正确：以字母或数字开头，只能含字母、数字、_ . -，最长 64 位」，与既有 E2E `15-users/06-validation.sh` 的 `非法|无效|格式` 断言一致）。前端与后端各自校验，后端为准。

备选：允许 `@` 以兼容邮箱式用户名。暂不采纳：平台账号另有 `email` 字段，且 `@` 会让后续按用户名的 URL / 提及更复杂；需要时再放宽即可（放宽不破坏已创建账号）。

## 待确认决策

以下几点会改变实现，已按推荐默认写入 `tasks.md`，**请确认或修改**：

1. **改 `ui/vite.config.ts`**（D4）：把 `'/go'` 代理键锚定为 `'^/go/'`，仅影响开发服务器。推荐同意；不同意则 G-23 只修 `/runs`。
2. **KV 重名策略**（D8）：推荐「拒绝并提示」，与 `REQUIREMENTS.md` KV-02 一致。备选是保留 Redis 式覆盖语义并加二次确认——那样需求文档要改，且 Hash / List 等的「合并」语义仍易误导。
3. **用户名规则**（D10）：推荐 `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`（大小写不敏感）。如需允许 `@` 或中文请告知。
4. **触发器编辑是否锁定类型**（D9）：推荐锁定。
5. **SQL 错误状态码 400 与错误码 `sql_error`**（D7）：推荐。注意这是对外可见的行为变化（500 → 400），见风险。

## Risks / Trade-offs

- [SQL 错误由 500 变 400，依赖旧行为的客户端或告警] → 实施时检索 `packages/go-sdk`、`packages/js-sdk`、`docs/`、`examples/`、`tests/` 对 `internal_error` 的依赖并同步；`proposal.md` 已标注 **BREAKING（仅错误形状）**。
- [白名单前缀漏掉某类用户错误，仍落 500] → 可接受的保守失败方向（不泄露）；表驱动测试覆盖两引擎代表性消息，新增类别只需加一项。
- [首行文本仍可能含用户提交的值] → 值由请求方自己提供且不落日志 / 审计；系统库额外不返回候选清单。
- [轮询静默分支与前台加载竞态] → 静默分支要求 `!state.pending` 且取数返回后再次确认 `!state.pending` 才写入；写入走 `settle(true)` 与现有 generation 机制兼容。
- [KV 预检存在 TOCTOU] → String 用 `nx` 原子兜底；其余类型接受极小窗口并在 tasks 中注明。
- [`LogUnhandledError` 不再记录语句错误，排障线索减少] → 400 响应带 `request_id` 与引擎首行；真正的服务端故障（`IO Error` 等）仍走未处理错误日志。
- [触发器编辑时原函数已下线] → 表单要求重选函数，不静默替换；对应场景已写入 spec。
- [工作区含他人未提交改动] → 实施前后各跑一次 `git status`，只提交本变更文件；`NavMenu.vue` 的改动保持最小，仅补回被删的两处。

## Migration Plan

- 无数据迁移、无配置项、无路由变更；前后端同版本发布（内嵌控制台）。
- 回滚：逐项独立，均可单独 `git revert`。SQL 错误映射回滚后恢复为 500；`invalid_username` 回滚后不再校验，已拒绝的请求无副作用。

## Open Questions

无（原先的「SDK / docs 是否依赖 `internal_error`」已在实施记录中检索并关闭）。

## 实施记录

- **基线（任务 1.1）**：实施开始时工作区有 683 行 `git status` 条目（他人在途改动），存档于 `/tmp/sb-e2e-fix/baseline-status.txt`（仓库外）。
- **依赖检索（任务 1.1）**：在 `packages/`、`docs/`、`examples/`、`tests/`、`skills/` 检索 `internal_error`，唯一命中是 `examples/capabilities/11-backup`（备份 create 在文件被 unlink 后的 500），与 SQL 无关；SDK（`packages/go-sdk/sql.go`、`errors.go`）按状态码 / 错误码透传，未写死 SQL 失败为 500。结论：**无需同步 SDK、文档与示例**（任务 6.3）。
- **决策确认（任务 1.2）**：用户在审阅 proposal / design / tasks 后回复「按照 openspec 执行」，视为接受「待确认决策」1–5 的推荐默认值，其中包括任务 2.3 对 `ui/vite.config.ts` 代理键的单行修改。
- **复验（任务 9.2 / 9.3）**：隔离实例上 `tests/e2e` 的 G-23、G-26、API-03/07、KV-02、US-06（接口）、TR-04 通过；原 browser-cli 重测脚本复验 11 条中的 10 条，结果与逐条原因见 `tests/browser-cli-e2e/report/run-20261220-fixverify/summary.md`。A-05 因本机 `agent.acp.enabled=false` 无法 E2E 复测，仅由单测覆盖；`tests/e2e/cases/02-agents` 在同一环境下整组失败（新建会话失败），与本变更无关联证据，但未在改动前版本上做对照。
- **复验副作用**：`tests/browser-cli-e2e/seed.py` 的 `save_fixtures()` 固定写 `.state/fixtures.json`、不读 `BCLI_FIXTURES`，首次造数时覆盖了原夹具文件（未被 git 跟踪、无备份，无法还原）；后续重测均在 `/tmp` 副本运行。
