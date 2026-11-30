# Tasks

## 1. 统一限频模块 `internal/ratelimit`

- [x] 1.1 新建 `internal/ratelimit`（只依赖标准库）：从 `middleware_ratelimit.go` 抽出 `Store`（令牌桶、10 分钟 GC、`max_buckets` fail-open、overflow 计数），提供 `Take(key, capacity, refillPerSec)`
- [x] 1.2 实现 `Service`：`Limit` / `APIKey` / `Rule` / `RuleLoader` 端口、默认值、`Effective`（返回生效值 + 来源）、`Allow`（秒桶 + 分钟桶先探测、后同时扣减）、`Reload`、`Put` / `Delete`（写时复制）、`Run`（30s 兜底刷新）
- [x] 1.3 单测：两个窗口分别超限、`Retry-After` 取最大值、不同令牌 / 不同 API 相互独立、拒绝时不扣减另一个桶、规则覆盖与恢复默认、`Reload` 失败时保留旧缓存或使用默认值、并发 `-race`
- [x] 1.4 `internal/README.md` 增加模块条目与依赖图；架构门禁 `TestArchitectureGate` 通过（`ratelimit` 不引用 `systemdb` / `api`）

## 2. 配置与默认值

- [x] 2.1 `config.RateLimitConfig` 增加 `API RateLimitAPIConfig{Enabled, DefaultPerSecond, DefaultPerMinute}`；`defaults.go` 设为 `false / 60 / 300`（默认关闭）；`yaml.go` 用指针区分未写和写了 0
- [x] 2.2 `env.go`：`SIMPLEBASE_RATE_LIMIT_API_ENABLED`、`SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND`、`SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE`
- [x] 2.3 `validateHTTPBoundary`：默认值 `> 0`，`per_minute >= per_second`，不超过上限常量；错误信息带具体配置键
- [x] 2.4 `config.example.yaml`、`.env`（注释示例）、`docs/` 限流章节同步；`doctor` 输出 API 限频状态
- [x] 2.5 单测：默认关闭且默认值为 60 / 300、YAML 覆盖、env 覆盖 YAML、非法值拒绝启动；production 档不自动开启 API 限频

## 3. 系统限频表

- [x] 3.1 `systemdb/schema.go` 增加 `sys_rate_limit_rules`
- [x] 3.2 `systemdb/rate_limits.go`：`ListRateLimitRules`、`ListProjectRateLimitRules`、`UpsertRateLimitRule`（单事务内先删后插）、`DeleteRateLimitRule`
- [x] 3.3 删除项目时清理该项目的规则（catalog 有钩子就接入，没有就在加载时过滤并记录到 design 实施记录）
- [x] 3.4 单测：upsert 幂等且唯一、删除不存在的规则时幂等、按项目列出；systemdb 基线不上升

## 4. 中间件接入

- [x] 4.1 `middleware_ratelimit.go`：`rateLimiter` 改为委托 `ratelimit.Store`，路径规则语义、429 形状、指标不变，现有测试原样通过
- [x] 4.2 `NewRouter` 只构造一个 `rateLimiter` 实例，供 pre/post 两个阶段和 `/v1`、`/go` 两组共享，并补跨组共享桶的用例
- [x] 4.3 新增 `apiRateLimitMiddleware`：按路由模板 + 令牌计数；豁免云助手委托令牌（`Principal.Delegated`，不计数不建桶），以及 `/v1/auth/*`、`/v1/openapi.json`、`/health/*` 和 SSE；挂在 `/v1`、`/go/:projectID` 组的 authMW 与路径规则限流之后；`principalToken(c)` 由两处共用
- [x] 4.4 `app.assembleDeps`：构造 `ratelimit.Service`（关闭时也构造并加载规则，供管理接口使用），注入 app 私有适配器 `rateLimitRuleLoader`；启动时 `Reload`（失败只告警），启动 `Run`，`Close` 时反向停止
- [x] 4.5 handler / 路由用例：默认关闭时不限频、开启后超限返回 429 和 `Retry-After`、委托令牌超过上限仍放行且不占用其他令牌额度、同一路由模板下不同具体路径共用一个桶、规则写入后立即生效、`TestKernelResidueFiles` 通过

## 5. 限频规则 API

- [x] 5.1 `opshttp/rate_limit_handler.go`：GET / PUT / DELETE，窄接口 `RateLimitRuleStore` + `RateLimitService` + `RouteExists`；校验 method、路由模板存在、数值范围
- [x] 5.2 `routes_v1.go` 挂载路由：GET 用 `database:read`；PUT / DELETE 用 `project:admin` + `writeGate`；handler 内检查 `writable`；写审计（只记元数据）
- [x] 5.3 用例：权限拒绝、只读实例返回 503、非法 path 或数值返回 400、写库失败时缓存不变、审计不含请求内容

## 6. OpenAPI 模块与描述

- [x] 6.1 新建 `internal/api/route_docs.json`（`go:embed`）：12 个模块的匹配规则，以及全部公开路由的中文 `summary` / `description` 和英文翻译
- [x] 6.2 `route_meta.go`：`operation` 增加 `Tags` / `Summary` / `Description` / `XI18n`，文档顶层增加有序 `tags`；未命中的路由归入 `other`
- [x] 6.3 测试：每个公开路由都有非 `other` 模块和中文 summary；没有陈旧键；既有字段快照不变

## 7. 控制台

- [x] 7.1 `services/types`、`converters`、`http-api/platform.ts`：OpenAPI 新字段类型、`rateLimits.get/put/remove`
- [x] 7.2 `ApiPreview.vue`：按模块分组并可折叠（显示数量、默认展开选中项所在组）、搜索覆盖描述、列表项第二行显示 summary、详情区显示描述（按语言取值，缺失时回退）、用 `SbTabsPanel` 拆成「调用」和「设置」两个页签
- [x] 7.3 新建 `ApiPreviewSettings.vue`：显示生效值和来源、编辑与保存、「恢复默认」走 `ConfirmAction`、权限和只读实例下降级为只读、非项目接口提示、未启用时提示「当前未启用，设置在开启后生效」（仍可编辑）
- [x] 7.4 `locales/zh-CN.ts` / `en-US.ts`：`modules.*`、`tabs.*`、`rateLimit.*`，两份 key 集合一致
- [x] 7.5 `ui/tests`：分组渲染与折叠、搜索跨组、描述语言回退、设置页签的读取 / 保存 / 恢复默认 / 只读 / 校验错误；覆盖率达到阈值

## 8. 回归与收尾

- [x] 8.1 `perfbench`、`scripts/examples-verify`、`examples/run_all.sh` 的启动环境显式设置 `SIMPLEBASE_RATE_LIMIT_API_ENABLED=false`，或调高默认值
- [x] 8.2 确认 Agent 委托令牌遇到 429 时的处理方式（见 design §4.1，待确认），并补用例
  - 结论：委托令牌在中间件层直接豁免（`apiRateLimitExempt` 检查 `Principal.Delegated`），不存在收到 429 的路径——`InProcessCLI` 走进程内 `sbcli.RunIO`（不经 HTTP），委托令牌回调 HTTP 时被豁免放行。已有用例：`TestAPIRateLimitMiddleware` 中「委托令牌超过上限仍放行」（5 次调用全部 204）。普通调用方收到 429 时由 `cli/client.go` 的 `apiError` 保留状态码、不再退化重试。
- [x] 8.3 `CGO_ENABLED=1 go build/vet/test ./...`、`TestArchitectureGate`、`TestKernelResidueFiles`、`go test -race ./internal/ratelimit ./internal/api`、`(cd ui && yarn typecheck && yarn test && yarn build)`
  - 最终复验：build/vet、`-race`、架构门禁、配置包全量测试与前端 typecheck/test/build 通过；`go test ./...` 仅剩基线既有失败 `TestNewLocalStorageAppUsesSystemDatabase`（`app_test.go:147: catalog must not live in cache_dir`），与本变更无关。
- [x] 8.4 `openspec validate add-api-preview-modules-and-rate-limit --strict`；更新 `openspec/README.md` 在途变更表

## 9. 代码审查修复

- [x] 9.1 修复路由快照初始化顺序，确保真实 `NewRouter` 下 `/v1` 与 `/go` 项目规则均可保存；PUT / DELETE 仅接受项目作用域的真实路由模板，并补 `/go` 与非项目路径用例
- [x] 9.2 修复 YAML / env 显式零值校验，最终默认值必须大于零；补 `default_per_second=0`、`default_per_minute=0` 与 env=0 用例
- [x] 9.3 用互斥锁串行化 `Reload` / `Put` / `Delete` 快照替换，保留 atomic 无锁读取；补并发写与后台刷新不丢更新的确定性测试
- [x] 9.4 `ListRateLimitRules` 联查 `sys_projects` 过滤孤儿规则，并在 design 记录当前无项目删除钩子的实施取舍；补加载过滤测试
- [x] 9.5 修复 `ApiPreviewSettings` 的 API Key / 实例只读判定、项目切换自动加载与旧响应保护；补只读 API Key、只读实例、跨项目与迟到响应用例
- [x] 9.6 doctor 保持纯配置自检并输出开关与默认值，部署文档同步 API 默认限频配置、环境变量、项目规则 API 与运行时规则查看方式
- [x] 9.7 补齐跨组共享桶、真实路由权限拒绝与写路由清单测试，确保任务 4.2 / 5.3 有可复现的测试证据
- [x] 9.8 完成后重新执行 8.3 / 8.4，勾选对应项；本变更修复完成前不归档

## 10. 预览视觉与维护规范

- [x] 10.1 更新根目录、`internal/` 与 `ui/` 的 AGENTS.md：新增公开接口必须补 `route_docs.json` 归类和中英文说明；胶囊页签、纵向间距、语义颜色与明暗主题规则写入对应约束
- [x] 10.2 `ApiPreview.vue` 的「调用 / 设置」改为 Models 同款胶囊页签，主区域、卡片、页签内容和代码示例按 design 增大纵向间距，不新增私有 CSS 或硬编码颜色
- [x] 10.3 补页签样式与布局回归测试；运行前端 typecheck / test / build、OpenSpec strict，并更新 `openspec/README.md` 进度

## 11. 设置控件与手机端适配

- [x] 11.1 放宽 `ApiPreviewSettings` 摘要、输入与操作区间的纵向间距；手机端表单单列、按钮全宽，并优化 API 预览列表高度、卡片内边距与长路径换行
- [x] 11.2 补设置控件和手机端布局回归测试；运行前端 typecheck / test / build、OpenSpec strict，并更新进度
- [x] 11.3 根据截图修复 `SbAsyncRegion` 内提示、摘要与表单不受外层间距控制的问题，在实际父容器应用纵向 flex 间距，补结构断言并复验

## 后续（不在本期）

- 限频维度扩展：按 IP、按项目总量、按单个 API Key 单独配置、按模块批量配置（本期不预留维度列，届时改 `sys_rate_limit_rules` 建表语句并按约定 reset）
- 云助手单独限频（按 run 或按助手计数）
- `X-RateLimit-*` 响应头、内置 MCP 管理工具
