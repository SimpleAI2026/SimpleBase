# Proposal

## Why

控制台「API 预览」现在把 `/v1`、`/go` 下 200 多个端点按路径字母序平铺在一个列表里，找 KV 或集合文档接口只能靠搜索；详情区只有 method + path，看不出这个接口是干什么的。同时平台没有「按 API、按调用令牌」的限频：现有 `limits.rate_limit` 只支持 YAML 里写死的路径规则（默认关闭），运行时不能调，也没有统一的默认值，一个 API Key 打满某个接口时没有任何保护。

## What Changes

- **按模块分组**：OpenAPI 每个操作输出 `tags`（稳定的模块键，如 `data`、`kv`、`automation`）。API 预览按模块折叠分组展示（数据管理、Key-Value、文件与站点、云函数与自动化……），搜索同时匹配路径与描述。
- **API 描述**：OpenAPI 每个操作输出 `summary` / `description`（中文），英文放在 `x-sb-i18n["en-US"]` 里；详情区在 method + path 下方显示描述，列表项第二行显示简短摘要。
- **API 限频设置**：详情区新增「设置」页签，可以给当前 API 设置「每个令牌每秒 / 每分钟最多调用次数」，也可以恢复默认值。
- **预览视觉与维护规范**：「调用 / 设置」使用与模型页一致的胶囊页签，增大详情、响应和代码示例之间的纵向间距；设置控件在手机端单列展示、操作按钮全宽，接口列表高度适配小屏；新增公开接口必须同步模块归类与中英文说明，样式与颜色约束写入 AGENTS.md。
- **统一限频模块**：把 `internal/api/middleware_ratelimit.go` 里的令牌桶核心抽成 `internal/ratelimit`，新增「API × 令牌」维度（秒窗口 + 分钟窗口两个桶），以中间件形式挂在 `/v1`、`/go` 组的认证之后。原有按路径规则限流的行为保持不变，并改为复用同一套令牌桶实现。
- **系统限频表**：新增 `sys_rate_limit_rules`，持久化项目级的单 API 覆盖规则。中间件读进程内缓存，规则写入时立即失效、并定期刷新兜底，请求路径上不查系统库。
- **全局默认值**：新增 `limits.rate_limit.api.*` 配置，可以用 `SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND=60`、`SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE=300` 在 `.env` 中设置；代码默认值也是 60 / 300。API 限频**默认不开启**，需要用 `SIMPLEBASE_RATE_LIMIT_API_ENABLED=true` 显式打开。
- **云助手豁免**：云助手的委托令牌（`Principal.Delegated`）不参与 API 限频。
- **不预留维度**：本期只做「API × 令牌」一种维度，系统表不预留维度列，后续扩展时再改表。
- **新增端点**：`GET/PUT/DELETE /v1/projects/:projectID/rate-limits`，用于读取默认值和规则、写入（upsert）规则、删除规则（恢复默认）。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`：API 预览增加模块分组、接口描述、限频设置页签。
- `ops-governance`：增加按 API × 令牌限频、全局默认值、限频规则持久化与热加载。

## Impact

- 后端：`internal/ratelimit`（新包）、`internal/api/middleware_ratelimit.go`、`internal/api/route_meta.go`、`internal/api/route_docs.json`（`go:embed` 的模块与描述表，不是 `.go` 文件，不影响 `TestKernelResidueFiles`）、`internal/api/routes_v1.go`、`internal/api/routes_function.go`、`internal/api/opshttp/rate_limit_handler.go`、`internal/systemdb/{schema,rate_limits}.go`、`internal/config/{http_boundary,env,defaults}.go`、`internal/app`（装配与 doctor）、`internal/README.md`。
- 前端：`ui/src/pages/ApiPreview.vue`（拆出 `ApiPreviewSettings.vue`）、`ui/src/services/{types,converters,http-api}`、`ui/src/locales/{zh-CN,en-US}.ts`、`ui/tests/`。
- 配置与文档：`config.example.yaml`、`.env`（注释示例）、`docs/` 中限流相关章节；根目录、`internal/` 与 `ui/` 的 AGENTS.md 接口归类及样式维护规范。
- 不改变：现有 `limits.rate_limit.rules` 的语义与配置键、429 错误形状（`rate_limited` + `Retry-After`）、OpenAPI 已有字段与路径、鉴权模型。
- 兼容性：API 限频默认不开启，升级后现有行为不变；开启后云助手的委托令牌豁免，助手的工具调用不会被限频打断。
