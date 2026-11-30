# Design

## 0. 现状

| 项 | 现状 | 本变更 |
| --- | --- | --- |
| OpenAPI 生成 | `internal/api/route_meta.go` `buildOpenAPI(e.Routes())`，只有 `operationId` / `x-tryable` / 参数 / `x-sb-source` | 增加 `tags`、`summary`、`description`、`x-sb-i18n`，顶层增加 `tags` 数组（决定分组顺序） |
| 前端列表 | `ApiPreview.vue` 按 `METHOD path` 字母序平铺 | 按模块分组、可以折叠，搜索覆盖描述 |
| 限流 | `internal/api/middleware_ratelimit.go`：令牌桶 + YAML 路径规则（`limits.rate_limit.rules`），pre/post auth 两段；默认 `enabled=false`；`/v1`、`/go` 两组**各自 new 一个实例** | 抽出 `internal/ratelimit` 复用令牌桶；新增「API × 令牌」双窗口限频，默认关闭，云助手委托令牌豁免 |
| 限流配置 | `config.RateLimitConfig{Enabled, Rules, Burst, ExemptSSE, MaxBuckets}` | 增加子结构 `API RateLimitAPIConfig` |
| 持久化 | 无 | 新表 `sys_rate_limit_rules` |

## 1. 模块分组与描述

### 1.1 数据源：`internal/api/route_docs.json`（`go:embed`）

用 JSON 而不是 Go 字面量：一是 200 多条中英文描述放在 `.go` 里会让 `route_meta.go` 膨胀；二是 `.json` 不计入 `TestKernelResidueFiles` 锁定的顶层 `.go` 清单。

```json
{
  "modules": [
    {"key": "data",       "match": ["/v1/projects/{projectID}/databases/{databaseID}/data/**", "/v1/projects/{projectID}/realtime/**"]},
    {"key": "kv",         "match": ["/v1/projects/{projectID}/kv"]},
    {"key": "database",   "match": ["/v1/projects/{projectID}/databases/**"]},
    {"key": "files",      "match": ["/v1/projects/{projectID}/s3/**", "/v1/files/**"]},
    {"key": "automation", "match": ["/v1/projects/{projectID}/gofunctions/**", "/v1/projects/{projectID}/function-triggers/**", "/v1/projects/{projectID}/cron-jobs/**", "/go/**"]},
    {"key": "agent",      "match": ["/v1/projects/{projectID}/agent*/**", "/v1/projects/{projectID}/agents/**", "/v1/projects/{projectID}/mcp/**"]},
    {"key": "llm",        "match": ["/v1/projects/{projectID}/v1/**", "/v1/projects/{projectID}/llm/**"]},
    {"key": "sandbox",    "match": ["/v1/projects/{projectID}/sandboxes/**", "..."]},
    {"key": "iam",        "match": ["/v1/auth/**", "/v1/projects/{projectID}/api-keys/**", "/v1/users/**", "/v1/projects/{projectID}/end-users/**"]},
    {"key": "project",    "match": ["/v1/projects", "/v1/projects/{projectID}", "/v1/projects/{projectID}/settings", "/v1/projects/{projectID}/rate-limits"]},
    {"key": "ops",        "match": ["/v1/projects/{projectID}/backups/**", "/v1/projects/{projectID}/logs/**", "/v1/projects/{projectID}/metrics/**", "/v1/projects/{projectID}/audit", "/v1/projects/{projectID}/quota"]},
    {"key": "system",     "match": ["/v1/system/**", "/v1/settings", "/health/**", "/v1/openapi.json"]}
  ],
  "operations": {
    "POST /v1/projects/{projectID}/kv": {
      "summary": "执行 KV 命令",
      "description": "对项目内置 KV 存储执行一条 Redis 风格命令（GET/SET/DEL/INCR/EXPIRE 等），返回命令结果。只读权限只能执行读命令。",
      "en": {"summary": "Run a KV command", "description": "Execute one Redis-style command against the project KV store..."}
    }
  }
}
```

- `modules` **有序**，首个命中生效；匹配规则复用现有 `ruleMatches`（`/**` 前缀 + `path.Match`），路径用 OpenAPI 模板形式（`{param}`）。
- 模块数组的顺序就是顶层 `tags` 的顺序，前端按这个顺序渲染分组；`other` 固定排在最后。
- `operations` 的键与前端 `endpoint.key` 一致：`METHOD openapiPath`。
- 输出：`operation.Tags=[module]`、`Summary`、`Description`、`XI18n={"en-US":{summary,description}}`（为空时省略）。

### 1.2 一致性测试（`route_meta_test.go`）

1. 每个 `publicAPIRoute` 都命中一个非 `other` 模块（新增路由忘记归类时测试失败，提示补 `route_docs.json`）。
2. 每个操作都有非空的中文 `summary`（`description` 允许暂缺，但要列出缺失清单，以 `t.Log` 告知）。
3. `operations` 中不存在路由表里没有的陈旧键。
4. 既有字段快照不变。

### 1.3 前端

- `services/types`：`OpenAPIOperation` 增加 `tags?: string[]`、`summary?`、`description?`、`'x-sb-i18n'?: Record<string, OpenAPIOperationI18n>`；`OpenAPIDocument` 增加 `tags?: OpenAPITag[]`。
- `ApiPreview.vue`：
  - `groups = computed(...)`：按 `doc.tags` 的顺序分组，组内按路径 + method 排序；组名用 `t('pages.apiPreview.modules.<key>')`，缺 key 时直接显示原始 key。
  - 折叠状态 `expanded: Set<string>`；默认展开选中端点所在的组；有搜索词时只展示命中组并全部展开。
  - 列表项：第一行是 method + path，第二行是 `summary`（`text-xs text-muted-foreground truncate`）。
  - 详情区头部：method + path 下方显示描述段落；`localizedDoc(op)` 按 `locale` 取 `x-sb-i18n[locale]`，回退到默认中文。
  - 头部下方用 `SbTabsPanel`（`variant='default'`），两个页签：`try`（现有参数 / 请求 / 响应 / 代码片段，原样搬入）、`settings`（新组件 `ApiPreviewSettings.vue`）；与 `/console/models` 共用胶囊选中态。
  - 纵向节奏：主网格与详情区域使用 `gap-6`，卡片使用 `p-5`，页签内容区使用 `mt-6`，代码示例网格使用 `gap-6`；保留窄屏折行，不增加固定高度。
  - 颜色只使用 `bg-card`、`text-foreground`、`text-muted-foreground`、`bg-accent`、`text-primary` 等语义 token，不新增十六进制颜色或页面私有 CSS；明暗主题继续由 `style.css` 统一提供。
  - 设置页签：根容器、承载实际设置内容的 `SbAsyncRegion` 与摘要网格使用 `flex flex-col gap-6` / `gap-6`，编辑区与输入网格使用 `gap-5`，摘要卡片使用 `p-4`；间距必须直接作用于提示、摘要、表单的实际父容器，不能只挂在异步组件外层。输入网格改为 `sm:grid-cols-2`，手机保持单列。操作区手机为纵向布局，保存与恢复按钮使用 `w-full sm:w-auto`，错误信息独立换行。
  - 手机端页面：接口列表使用 `max-h-80 sm:max-h-96 lg:max-h-[42rem]`，卡片使用 `p-4 sm:p-5`，主网格只在 `lg` 保留最小高度，接口路径允许换行，避免长路径与长摘要造成横向溢出。
  - 新增公开接口时，必须在 `route_docs.json` 同时补 `modules` 归类与 `operations` 中文 `summary` / `description`、英文 `en` 翻译，由 `route_docs_test.go` 阻止遗漏或陈旧键；控制台 API 预览直接消费同一份 OpenAPI 文档，不另维护前端接口清单。

## 2. 统一限频模块

### 2.1 包结构：`internal/ratelimit`（新包，只依赖标准库）

```go
// Bucket 存储：从 middleware_ratelimit.go 原样抽出（GC、max_buckets fail-open、overflow 计数）
type Store struct { ... }
func NewStore(maxBuckets int, now func() time.Time) *Store
func (s *Store) Take(key string, capacity, refillPerSec float64) (retry time.Duration, ok bool)
func (s *Store) Overflow() uint64

// API × 令牌双窗口限频
type Limit struct{ PerSecond, PerMinute int }
type APIKey struct{ ProjectID, Method, Path string }   // Path 为 OpenAPI 模板
type Rule struct{ APIKey; Limit; UpdatedAt time.Time }

type RuleLoader interface { ListRateLimitRules(ctx context.Context) ([]Rule, error) }  // 端口，由 app 注入 systemdb 适配

type Service struct { ... }
func NewService(cfg Config, store *Store, loader RuleLoader) *Service
func (s *Service) Enabled() bool
func (s *Service) Defaults() Limit
func (s *Service) Effective(k APIKey) (Limit, Source)      // Source: "default" | "project"
func (s *Service) Allow(k APIKey, token string) time.Duration // 0 = 放行
func (s *Service) Reload(ctx context.Context) error          // 全量重载缓存
func (s *Service) Put(rule Rule) / Delete(k APIKey)          // 写成功后更新缓存（handler 调用）
func (s *Service) Run(ctx context.Context)                   // 每 30s Reload 兜底（只读副本靠它同步）
```

- **日志**：为了保持包的纯净，不引入 zap；`Reload` 返回 error，由调用方（app / 中间件）记日志。
- **算法**：每个（API, token）有两个令牌桶：
  - 秒桶：容量 = `PerSecond`，每秒补充 `PerSecond` 个；
  - 分钟桶：容量 = `PerMinute`，每秒补充 `PerMinute/60` 个。
  - 先探测两个桶，**都有额度才同时扣减**（避免秒桶被扣而分钟桶拒绝，导致额度泄漏）；拒绝时 `retry` 取两者等待时间的最大值。
  - 令牌桶是平滑窗口近似，允许冷启动时一次突发 `PerSecond` 次请求；这在 spec 的「每秒 / 每分钟」口径内。
- **桶键**：`api|<project>|<METHOD path>|<token>|s` / `...|m`，与原路径规则的键空间用前缀区分，共用一个 `Store`（统一 `max_buckets` 内存上限）。
- **缓存**：`atomic.Pointer[map[APIKey]Limit]`，读取不加锁；`Put/Delete` 采用写时复制。

### 2.2 原中间件改造（`internal/api/middleware_ratelimit.go`）

- `rateLimiter` 改为持有 `*ratelimit.Store`，`allow()` 委托给 `Store.Take`，路径规则语义、`Retry-After`、错误形状、指标都不变（现有测试必须原样通过）。
- 修正「`/v1` 与 `/go` 各 new 一个实例」：`NewRouter` 里只构造一个 `rateLimiter`，pre/post 两个阶段和两个组共享（顺带让同一身份跨组共用桶，这是更符合预期的行为，在 tasks 中单列一项并补测试）。
- 新增 `apiRateLimitMiddleware(svc *ratelimit.Service, metrics)`，挂在 `/v1` 组和 `/go/:projectID` 组的 **authMW 与路径规则限流之后、projectContext 之前**：
  - 关闭（`!svc.Enabled()`）或 SSE 豁免时直接放行；
  - **云助手委托令牌豁免**：`principal.Delegated == true` 时直接放行，不计数也不建桶（已确认）。助手的工具调用经 `InProcessCLI` 或委托令牌回调 HTTP 时不会被打断，也不占用用户 Key 的额度。委托令牌的签发和降权已有约束（只带已降权的权限，有过期时间），这里豁免不扩大权限面；
  - 路径豁免：`/v1/openapi.json`、`/v1/auth/*`（登录已有 `loginGuard`）、`/health/*`；
  - `APIKey{ProjectID: c.Param("projectID"), Method: c.Request().Method, Path: openAPIPath(c.Path())}`：**按路由模板计数**，不按具体路径，避免 `/documents/1`、`/documents/2` 各算一个桶；
  - token：`principal.APIKeyID` → `principal.UserID` → `c.RealIP()`，与 `rateLimiter.key` 的 principal 维度保持一致（抽一个共享函数 `principalToken(c)`，两处共用）；终端用户请求在 `Principal` 上没有独立 ID 字段，按其所用的项目 Key / IP 计数，后续扩维时再细分；
  - 拒绝：`Retry-After` + `httpkit.NewAPIError(429, "rate_limited", ...)`；指标 `APIRateLimited.WithLabelValues("api:" + METHOD + " " + path)`（标签基数有界 = 路由数）。

### 2.3 配置

```yaml
limits:
  rate_limit:
    # ...现有键不变
    api:
      enabled: false             # SIMPLEBASE_RATE_LIMIT_API_ENABLED；默认关闭，独立于上面的 rate_limit.enabled
      default_per_second: 60     # SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND
      default_per_minute: 300    # SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE
```

- `config.RateLimitAPIConfig{Enabled bool; DefaultPerSecond, DefaultPerMinute int}`；`defaults.go` 写入 `false / 60 / 300`；`env.go` 增加三行 `setEnvBool/setEnvInt`；`yaml.go` 用指针区分「未写」和「写了 0」（与现有 `Enabled *bool` 做法一致）。
- 校验（`validateHTTPBoundary`）：两个默认值都必须 `> 0`，并且 `per_minute >= per_second`；同时规定规则上限常量 `MaxPerSecond=100000`、`MaxPerMinute=6000000`（handler 与前端共用，经 GET 下发）。
- `.env` 与 `config.example.yaml` 增加注释示例；`doctor` 保持纯配置自检，显示 `api-rate-limit` 开关与默认值，并说明通过管理 API 查看运行时项目规则，不为计数隐式初始化系统库。
- **为什么 `api.enabled` 独立于外层 `enabled`**：外层开关控制的是 YAML 路径规则（production 档默认开启）；API 限频默认关闭（已确认），由运维显式开启。两个开关分开，避免开启 production 档时连带打开 API 限频，也不改变现有档位语义。本期 production 档也不自动开启 API 限频。
- 关闭时 `Service` 仍然构造并加载规则（GET / PUT / DELETE 正常可用），只是中间件不做判定；这样管理员可以先配好规则再开启。

### 2.4 系统表与存储

```sql
CREATE TABLE IF NOT EXISTS sys_rate_limit_rules (
    project_id VARCHAR NOT NULL,
    method VARCHAR NOT NULL,
    path VARCHAR NOT NULL,          -- OpenAPI 模板，如 /v1/projects/{projectID}/kv
    per_second BIGINT NOT NULL,
    per_minute BIGINT NOT NULL,
    updated_by VARCHAR NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
)
```

- DuckLake 不支持主键：唯一性由 `systemdb.UpsertRateLimitRule` 在单事务内「先删后插」保证；`ListRateLimitRules` / `DeleteRateLimitRule` / `ListProjectRateLimitRules(projectID)`。
- 新表用 `CREATE TABLE IF NOT EXISTS`，已有实例启动时会自动建表，不需要 reset。
- 不预留维度（已确认）：本期表结构只表达「项目 + API」覆盖值，不加 `dimension` 等预留列。后续扩展「按 IP / 按项目总量 / 按 Key 单独配置」时再改建表语句；DuckLake 不支持带 NOT NULL 的加列，届时需要按 `schema.go` 约定重建（reset），并在当时的变更里说明迁移方式。
- 架构门禁：`ratelimit` 不引用 `*systemdb.Store`；app 私有适配器 `rateLimitRuleLoader{store}` 实现 `RuleLoader`；opshttp handler 依赖窄接口 `RateLimitRuleStore`。systemdb 基线不上升。
- 删项目时：`catalog` 删除项目流程顺带清掉该项目的规则（在 tasks 中列出；如果 catalog 没有现成的钩子，就由 `ListRateLimitRules` 加载时过滤掉不存在的项目，并在 design 实施记录里注明）。

### 2.5 HTTP 接口（`internal/api/opshttp/rate_limit_handler.go`，路由在 `routes_v1.go` 的 `mountSystemRoutes`）

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/v1/projects/:projectID/rate-limits` | `database:read` | `{enabled, defaults:{per_second,per_minute}, max:{per_second,per_minute}, rules:[{method,path,per_second,per_minute,updated_at}], can_manage}`；`can_manage = 实例可写 && 当前主体拥有 project:admin` |
| PUT | `/v1/projects/:projectID/rate-limits` | `project:admin` + `writeGate` | body `{method,path,per_second,per_minute}`，upsert |
| DELETE | `/v1/projects/:projectID/rate-limits?method=&path=` | `project:admin` + `writeGate` | 删除规则，恢复默认；不存在时幂等返回 204 |

- 校验：method 属于五种 HTTP 动词；`path` 必须是当前路由表里 `/v1/projects/{projectID}/...` 或 `/go/{projectID}/...` 的模板（router 把 `routeExists(method, path)` 函数注入 handler 的 `Deps`），否则返回 `InvalidError`；数值为正整数，`per_minute >= per_second`，并且不超过上限。
- 成功后先写库，再调用 `svc.Put/Delete`；写库失败时缓存不动。
- 审计：`httpkit.RecordAudit(c, audit, "rate_limit.put|delete", projectID, "ok", "<METHOD path> <ps>/<pm>")`，只包含元数据。
- 只读实例：`writeGate` 返回 503，handler 内再检查 `writable`。
- 内置 MCP：本期不暴露。

### 2.6 前端设置页签

- `services/http-api/platform.ts` 增加 `rateLimits.get(projectId)`、`put(projectId, rule)`、`remove(projectId, method, path)`；`converters/` 做 snake_case 与 camelCase 的转换；类型放在 `services/types`。
- `ApiPreviewSettings.vue`（props：`projectId`、`method`、`path`）：
  - 页面级只拉一次 `get`，以 `projectId` 为键缓存，切换端点不重新请求；保存或恢复后更新本地缓存。
  - 展示：开关状态（关闭时显示提示「实例未启用 API 限频」）、生效值、来源 badge（`全局默认` / `项目规则`）。
  - 编辑：两个数字输入 + 保存；「恢复默认」走 `ConfirmAction`；前端校验与后端口径一致。
  - 权限：使用 GET 返回的 `can_manage`（服务端按当前 Principal 的 `project:admin` 与实例 `writable` 计算），不满足时禁用输入并隐藏按钮；API Key 不依赖前端角色猜测。
  - 非项目路由（比如 `/v1/system/*`）显示「该接口仅受全局默认限频，不支持项目级设置」。
- 文案：`pages.apiPreview.{modules.*, tabs.try, tabs.settings, rateLimit.*}`，zh-CN 与 en-US 两份同步。

## 3. 请求链路（挂载后）

```text
全局: Recover → accessLog → gzip → [路径规则 pre_auth(ip)] → bodyLimit → ...
/v1 组: authMW → [路径规则 post_auth] → [API 限频] → (projects/:projectID) projectContext → policyGate → handler
/go 组: authMW → [路径规则 post_auth] → [API 限频] → projectContext → handler
```

## 4. 风险与取舍

1. **默认关闭**（已确认）：升级后行为不变，压测（`perfbench`）、`scripts/examples-verify`、`examples/run_all.sh` 不需要改动。开启后，控制台会话按 `UserID` 计数，单个 API 60/s 对人工操作足够。
2. **云助手豁免**（已确认）：委托令牌不受 API 限频约束。代价是助手失控循环时不能靠限频止损，只能依靠已有的 run 超时、工具调用上限与取消机制兜底。豁免只看 `Principal.Delegated`，普通 API Key 和用户会话不能借此绕过。
3. **多实例**：计数在进程内，只读副本各自计数；与现有路径规则限流口径一致，不引入分布式计数。
4. **内存**：桶数 ≈ 活跃（项目 × API × 令牌）× 2，由 `max_buckets` 兜底（触顶 fail-open + 指标），10 分钟不活跃自动回收。
5. **描述维护成本**：200 多条接口描述一次性补齐；用测试门禁防止以后新增路由缺少分组和摘要。
6. **回滚**：`SIMPLEBASE_RATE_LIMIT_API_ENABLED=false`（默认值）即关闭；OpenAPI 新字段都是附加字段；保留系统表不影响旧版本。

## 5. 审查修复实施约束

1. **路由校验时机**：不得在 `/go` 路由挂载前固化路由快照。限频规则 handler 的路由校验必须读取完整路由树，并覆盖真实 `NewRouter` 下的 `/go` PUT 用例。
2. **显式零值**：默认值先填为 60 / 300，YAML 指针与环境变量只覆盖显式配置；最终配置的两个默认值都必须 `> 0`。显式 `0` 与负数一样拒绝启动，未配置才使用默认值。
3. **缓存替换**：`Reload`、`Put`、`Delete` 的快照替换由 `sync.Mutex` 串行化，避免基于同一旧快照的丢失更新；`Effective` / `Allow` 继续通过 atomic 无锁读取。
4. **孤儿规则**：当前 catalog 没有项目删除流程可接入，采用既定的加载时过滤退路：`ListRateLimitRules` 联查 `sys_projects`，只返回仍存在项目的规则；物理记录可保留，不进入缓存。
5. **规则路径**：PUT 与 DELETE 都只接受五种 HTTP 方法以及 `/v1/projects/{projectID}/...`、`/go/{projectID}/...` 的真实路由模板，避免为鉴权、健康检查等豁免或无效路径保存规则。
6. **前端生命周期**：设置页签同时依据项目管理员权限、API Key 权限和实例 `writable` 降级只读；项目、项目作用域或缓存键变化时触发加载，并用请求序号或项目 ID 防止旧项目响应回填。
7. **可观测与文档**：doctor 保持不触碰系统库的纯配置检查，输出开关与默认值；部署文档补充 `default_per_second` / `default_per_minute`、环境变量与项目规则 API，运行时规则通过 GET 管理接口查看。补齐跨组共享桶、真实权限、并发缓存、只读 API Key 和项目切换测试。

## 6. 后续扩展（不在本期）

- 维度扩展：按 IP、按项目总量、按单个 API Key 单独配置、按端点组批量配置（届时再改表结构）；
- 云助手单独限频（如有需要，按 run 或按助手计数，与用户 Key 分开）；
- 规则通配（比如对整个模块统一设置）；
- 响应头 `X-RateLimit-Limit / Remaining / Reset`；
- 内置 MCP 管理工具。
