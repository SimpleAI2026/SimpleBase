# Proposal

## Why

browser-cli 控制台 E2E（批次 `run-20261220-0930`，172 条用例）报告 11 条站点缺陷（FAIL，P1×10、P2×1），另有 5 条环境阻塞与若干观察项。11 条缺陷已逐条对照源码复核：根因均成立，其中两条与报告的归因有出入（G-23 的 `/gofunctions` 只在 Vite 开发服务器出现，生产构建正常；G-26 是工作区对已有需求的回归，而非新需求）。缺陷覆盖错误数据入库（非法用户名）、静默覆盖数据（KV 重名）、误导性错误（SQL 报 `internal error`、改错密码被整站登出）和若干交互缺口，应作为同一批控制台质量修复处理。

## What Changes

- **A-05** 删除当前会话且分区已无会话时，同步移除地址栏的 `thread` 参数，保留 `tag` 等其余参数。
- **A-13** 运行监控列表以实际结果数判定「有无数据」，搜索 / 筛选无匹配时显示空态；空态下的 5 秒自动轮询不得让空态闪烁。
- **API-03 / API-07** API 预览的 cURL / JavaScript / Go 三个调用示例各增加「复制」按钮与成功提示。
- **DB-04** 用户库 SQL 的 `query` / `execute` 接口把语句级错误（语法、表或列不存在、约束、类型转换）从 500 `internal_error` 改为 400 `sql_error`，消息取引擎错误首行；`batch` 行为不变。**BREAKING（仅错误形状）**：这类错误的状态码由 500 变 400、`code` 由 `internal_error` 变 `sql_error`，响应信封不变。
- **G-20** 前端把「401 + `invalid_credentials`」视为口令错误而非会话失效：只回显错误，不 refresh、不清登录态、不弹登录框。
- **G-23** 补 `/runs` → `/console/runs` → `/console/agent-runs` 的旧路径重定向；Vite 开发代理把 `/go` 前缀收紧为 `/go/`，不再吞掉 `/gofunctions`（需要用户授权改 `ui/vite.config.ts`，见 design「待确认决策」）。
- **G-26** 恢复 `NavMenu` 的 `navigate` 事件声明与链接点击派发，使窄屏抽屉点击菜单后关闭；补上此前从未断言事件的测试。该行为已由 `fix-mobile-adaptation` 的需求「移动端导航抽屉随路由关闭」覆盖，本变更不新增 delta。
- **KV-02** 新建 Key 弹窗在写入前拒绝已存在的 Key（`EXISTS` 预检，String 另带 `nx` 原子兜底），提示「Key 已存在」，弹窗保持打开。
- **TR-04** 触发器列表行增加「编辑」入口，复用 `FunctionTriggerModal` 的编辑模式（预填、PATCH 保存、保存后刷新列表）；后端 PATCH 已存在，不改。
- **US-06** 创建平台账号时后端校验用户名格式（字母 / 数字开头，其后可含字母、数字、`_`、`.`、`-`，长度 1–64，大小写不敏感），非法返回 400 `invalid_username`；前端表单同步给出即时提示。仅约束新建，不追溯已有账号。
- 不新增依赖，不新增路由，不改 `route_docs.json`，不改公开 API 路径与响应信封。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `console-ui`: 新增会话删除后的 URL 同步、列表空结果呈现空态、API 预览示例可复制、口令错误不终止会话、旧根路径重定向、新建 Key 拒绝重名、触发器可编辑。
- `data-service`: 新增 SQL 语句级错误的可读错误契约。
- `identity-access`: 新增平台账号用户名格式要求。

## Impact

- 前端：`composables/agent-thread-actions.ts`、`composables/useGlobalRunsFeed.ts`、`components/NavMenu.vue`、`router/index.ts`、`services/http.ts`、`pages/ApiPreview.vue`、`pages/FunctionTriggers.vue`、`components/gofunction/FunctionTriggerModal.vue`、`components/databases/kv/KvCreateKeyModal.vue`、`components/platform/UserFormModal.vue`、`locales/{zh-CN,en-US}.ts`；`vite.config.ts`（仅在获授权后改一行代理键）。
- 后端：`internal/api/datahttp`（新增 SQL 错误映射文件并在 `Query` / `Execute` 接入）、`internal/auth`（新增 `ErrInvalidUsername` 与校验）、`internal/api/iamhttp`（错误映射）、`internal/api/httpkit/errors.go`（登记新哨兵）。
- 兼容性：SQL 语句错误由 500 变 400，依赖旧 500 行为的客户端需调整；其余均为向前兼容。SDK 若按 `internal_error` 判断 SQL 错误需同步（实施时核查 `packages/go-sdk`、`packages/js-sdk`）。
- 文档：`ui/AGENTS.md` 的旧路径清单补 `/runs`；`docs/` 中涉及 SQL 错误码处同步（实施时核查）。
- 测试：对应 Vitest 与 Go 单测、控制台 E2E（`tests/e2e`）；`tests/browser-cli-e2e` 用 `retest` 脚本复测 11 条 FAIL。
- 不在范围：5 条环境阻塞（A-10 / A-15 / A-17 / G-18 / SB-03）、`observations.md` 中的体验观察（含 G-27 未知路由空白页、SB-02 默认模板为空等）、`bad name!` 等遗留测试数据的清理。
