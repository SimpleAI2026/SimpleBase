# 前端/JS 编译、对象存储上传与子域名站点发布

工作区的 `sbdev.py apply` 只重放数据库、迁移、集合、云函数与定时任务；前端/JS 需要先在本地完成编译，再把静态构建产物上传到项目对象存储，打开「发布网站」与路径「外部访问」两层开关后，即可通过 `<project_id>.<base_domain>` 子域名直接运行站点。

## 0. 先判断案例能不能直接发布

站点面**只读**（仅 `GET` / `HEAD`，其余方法返回 405），只按对象 key 返回文件，**没有 `/api/*` 等后端接口**。页面里的动态数据只能来自外部 BFF 或终端用户认证接口。

| 案例类型 | 例子 | 能否 `site deploy` |
| --- | --- | --- |
| 纯静态页面 | 构建后只含 HTML/JS/CSS/图片，不调后端 | 可以，直接发布 |
| 前端 + 同源 BFF | `examples/jd`、`examples/shop`、`examples/wechat`、`examples/x-feeds`（`web/` 里 `fetch('/api/...')`，业务与 Key 在 `server/main.mjs`） | 前端可发布，但**必须另起 BFF** 并在 `web/config.js` 填 BFF 公开地址（见 §1「前端调后端」）；BFF 不能放进对象存储 |
| 仅服务端 | `iot-telemetry`、`community`、`ops-assistant` | 不适用 |

## 1. 编译 JS 与静态站点产物

### 仓库内 `examples` 的编译步骤

`packages/js-sdk/dist` 只服务 `examples/*/server/main.mjs`（Node BFF，`shop`、`jd`、`wechat`、`x-feeds`、`iot-telemetry`），**与前端静态产物无关**：浏览器里跑的 `web/index.html` 不 import SDK。未编译就运行 BFF 会报找不到模块：

```bash
# 1) 编译 JS SDK（tsup 输出 dist/index.js、index.cjs、index.d.ts）
cd packages/js-sdk && npm run build

# 2) Go 案例（community、ops-assistant）在仓库根编译服务端
go build ./examples/community/... ./examples/ops-assistant/...
```

注意：`packages/js-sdk/yarn.lock` 是 Yarn Classic 1.22，如需安装依赖不要在该目录运行 Yarn 4（会改写 lockfile）。`./examples/init.sh` 在未加 `--skip-build` 时也会自动检查并构建 `packages/js-sdk`。

### 前端工程编译为静态目录

将前端应用（Vite / Rollup / esbuild，或基于 `examples/<case>/web/` 抽离的纯前端工程）构建为静态产物目录（如 `dist/` 或 `web/dist/`）：

```bash
npm run build   # 确认输出目录（如 dist/）根下生成 index.html 与静态资源
```

构建时的四条硬性约定：

1. **禁止打入项目密钥**：`SIMPLEBASE_API_KEY`（`sb_live_*`）绝不能写进前端源码、`VITE_*` 环境变量、`config.js` 或构建产物（`sbdev.py site deploy` 会在上传前扫描并拦截）。浏览器端需要调接口时：
   - 指向独立的业务 BFF 地址（见下「前端调后端」）；或
   - 使用终端用户认证接口 `/v1/projects/<project_id>/end-users/{signup,login,me}`，不要暴露项目级 API Key。
2. **单页应用路由**：默认不开启未命中路径回退，History 路由直接访问或刷新 `/orders` 会返回 404。可在实例开启 `sites.spa_fallback: true`（或 `SIMPLEBASE_SITES_SPA_FALLBACK=1`）让无扩展名路径回退到根 `index.html`，静态资源未命中仍 404；也可继续用 `#/orders`（参见 `examples/jd/web/index.html`）。
3. **资源路径与发布前缀对齐**：发布到子域名根 `/` 时可用 `/assets/...` 或 `./assets/...`；发布到子目录（如 `--prefix shop/`）时，构建工具须配置 `base: './'` 或 `base: '/shop/'`。
4. **SVG 去掉 `<?xml ...?>` 声明**：服务端上传会嗅探前 512 字节并与扩展名比对；以 `<?xml` 开头的 `.svg` 会被嗅探成 `text/xml` 触发 `415 mime_mismatch`，请直接以 `<svg xmlns="...">` 开头（与 `examples/*/seed/images/*.svg` 一致）。

### 前端调后端：`config.js` + 独立 BFF（以 `jd` / `shop` 为例）

`examples/jd/web`、`examples/shop/web` 在主脚本前加载同目录的 `./config.js`，由其中的 `window.__SB_CONFIG__.apiBase` 决定请求发往哪里：

- `apiBase: ''`（默认）：与页面同源，本地 `node examples/<case>/server/main.mjs` 同时托管前端与接口，行为与之前一致。
- 发布到子域名站点时：把 `config.js` 改成独立运行的 BFF 公开地址（如 `apiBase: 'http://127.0.0.1:8093'`），再 `site deploy`。`config.js` 只放 BFF 地址，不放任何 Key。
- 示例 BFF 的 CORS 已放开：`Access-Control-Allow-Origin: *`，方法与请求头全部允许（预检回显 `Access-Control-Request-Headers`），不带 `Allow-Credentials`。**这只适合本地与演示**：BFF 无登录，任何网页都能调用它。生产应改为 Origin 白名单并加终端用户登录；不要把示例 BFF 绑到公网地址。
- jd 平台页的写入类动作（`/api/platform/*`）默认返回 403，需要启动 BFF 时设置 `JD_PLATFORM_WRITE=1`。
- 校验预检（期望 204，且 `Access-Control-Allow-Origin: *`）：
  ```bash
  curl -i -X OPTIONS http://127.0.0.1:8093/api/orders \
    -H 'Origin: http://ex-jd001.localhost:8080' \
    -H 'Access-Control-Request-Method: POST' \
    -H 'Access-Control-Request-Headers: content-type,idempotency-key'
  ```
- 缓存：站点对 HTML 是 `no-cache`，对 `config.js` 等 JS 是 `max-age=300`，改完 `config.js` 重新发布后最多 5 分钟生效。

## 2. 前置条件检查

1. **项目 ID 必须兼容 DNS 子域标签**：恰好 **8 位小写字母、数字或 `-`**（`^[a-z0-9-]{8}$`），**首尾不能是 `-`**，且不能是 `sb-admin`（如 `ex-shop1`、`myapp001` 均可；`MyApp001` 或 `-myapp01` 会返回 `project_id_not_dns_safe`，无法发布网站）。
2. **目标实例已配置 `sites.base_domain`**（站点没有实例级开关）：
   - 本地开发启动方式（`*.localhost` 现代浏览器自动解析到 `127.0.0.1`，免改 `/etc/hosts`）：
     ```bash
     SIMPLEBASE_SITES_BASE_DOMAIN=localhost \
     SIMPLEBASE_SITES_URL_SCHEME=http \
     SIMPLEBASE_SITES_URL_PORT=8080 \
     ./build.sh dev
     ```
     若后端监听其它端口（如 `18080`），同步修改 `SIMPLEBASE_SITES_URL_PORT`。
   - 云端实例：`config.yaml` 配置 `sites.base_domain: <根域名>`（如 `simplebase.top`），配好泛解析 `*.<base_domain>`、泛域名证书，并确保反向代理**透传原始 `Host` 头**（服务端只读 `Host`，忽略 `X-Forwarded-Host`）。
3. **Key 权限**：上传对象需要 `database:write`；设置公开路径（`PUT /s3/public`）需要 **`database:admin`**（发布 Key 已具备；云助手委托令牌不可调用）。

## 3. 上传到对象存储并发布站点

### 方式一：用 `sbdev.py site` 一键上传与发布（推荐）

`sbdev.py site deploy` 按顺序执行：校验目录并扫描疑似密钥 → 调用 `simplebase object upload` 逐文件上传 → 开启项目级站点开关 → 开启目标目录前缀外部访问 → 探活子域名 URL → 输出 `subdomain:`（如 `myapp001.localhost`）与 `url:`（可直接在浏览器打开的站点地址）。

**公开范围警告**：不带 `--prefix` 时公开的是**整个项目对象存储根**，已有的业务对象（如 `jd/` 商品图、`jd/reviews/*` 晒图）会一并匿名可读。`site deploy` 在公开前会列出前缀下不属于本次产物的已有对象（按一级目录汇总，最多统计前 1000 个；远端预览阶段同样显示），只提示、不阻断。项目里已有业务对象时，请用 `--prefix web/` 收窄，站点地址随之变为 `/web/`。

```bash
# 查看站点可发布状态、baseUrl 与当前已公开路径
python3 scripts/sbdev.py site status -C <dir>

# 本地发布到子域名根路径（如 http://myapp001.localhost:8080/）
python3 scripts/sbdev.py site deploy -C <dir> --dist dist

# 发布到指定子目录前缀（如 http://myapp001.localhost:8080/web/）
python3 scripts/sbdev.py site deploy -C <dir> --dist web --prefix web/

# 删除前缀内不属于本次构建的旧对象（先列清单；不带 --yes 返回退出码 3）
python3 scripts/sbdev.py site deploy -C <dir> --dist web --prefix web/ --prune --yes

# 只上传构建产物到对象存储，暂不改动站点与公开开关
python3 scripts/sbdev.py site deploy -C <dir> --dist dist --no-publish

# 机器可读结果：最后一行输出 {"subdomain","base_url","url","http_status",...}
python3 scripts/sbdev.py site deploy -C <dir> --dist dist --json

# 发布到云端：先不带 --yes 预览计划（退出码 3），经用户明确同意后再加 --yes
python3 scripts/sbdev.py site deploy -C <dir> --dist dist --env-file .env.cloud
python3 scripts/sbdev.py site deploy -C <dir> --dist dist --env-file .env.cloud --yes

# 下线站点（立即使子域名全部路径返回 404，保留路径级开关记录）
python3 scripts/sbdev.py site unpublish -C <dir> [--env-file .env.cloud --yes]
```

`--prune` 只删除目标前缀内、且不在本次上传清单里的对象；跨前缀对象不会删除。对象列表最多扫描 1000 条，超出时只处理前 1000 条并告警。非交互模式未带 `--yes` 时只输出计划并退出 3，不删除任何对象。

管理员可调用 `POST /v1/system/projects/<项目ID>/site/takedown` 一次关闭该项目全部公开路径（admin / superadmin 角色，写审计）；路径记录保留，可重新公开。

站点配额按项目 / UTC 日统计：管理员用 `PUT /v1/system/projects/<项目ID>/site/quota` 设置 `{"max_requests":10000,"max_egress_bytes":1073741824}`（0 不限），落 `sys_site_quotas`；用量累计在 `sys_site_traffic`。超限返回 429 与 `Retry-After: 60`。计数每 5 秒或 64 次请求批量落库，异常退出可能丢失最后一批。

### 方式二：用 `simplebase` CLI + 管理 API 分步执行

1. **上传文件**：`simplebase object upload` 默认以 `application/octet-stream` 上传，避免 `.js` / `.css` 因嗅探为 `text/plain` 报 415；子域名站点响应时会按文件扩展名自动补齐正确的 `Content-Type`（如 `text/javascript; charset=utf-8`、`text/css; charset=utf-8`）：
   ```bash
   set -a; . ./.env; set +a
   simplebase object upload --key index.html --file dist/index.html
   simplebase object upload --key assets/app.js --file dist/assets/app.js
   ```
2. **开启两层开关**（必须**同时打开**项目级站点开关和路径级外部访问开关，缺任一层统一返回 404；注意用 `@-` 从 stdin 传认证头，避免 Key 出现在 `ps` 与历史记录中）：
   ```bash
   # 1) 开启项目站点开关（返回 {enabled, baseUrl, publishable}）
   printf 'Authorization: Bearer %s\n' "$SIMPLEBASE_API_KEY" | \
     curl -sS -X PUT "$SIMPLEBASE_URL/v1/projects/$SIMPLEBASE_PROJECT_ID/s3/site" \
     -H @- -H 'Content-Type: application/json' -d '{"enabled":true}'

   # 2) 开启路径级外部访问（key="" 且 kind="folder" 表示整站根公开；子目录用 "web/"，必须以 / 结尾）
   printf 'Authorization: Bearer %s\n' "$SIMPLEBASE_API_KEY" | \
     curl -sS -X PUT "$SIMPLEBASE_URL/v1/projects/$SIMPLEBASE_PROJECT_ID/s3/public" \
     -H @- -H 'Content-Type: application/json' -d '{"key":"","kind":"folder","public":true}'
   ```
   也可在控制台「对象存储」页点击顶部「发布网站」，再打开对应文件或文件夹行的「外部访问」开关。

## 4. 通过子域名访问与运行验证

- **访问地址**：
  - 本地开发：`http://<project_id>.localhost:8080/`（或带前缀 `http://<project_id>.localhost:8080/<prefix>`）
  - 云端环境：`https://<project_id>.<base_domain>/`
- **命令行验证**（即使本机系统未解析 `*.localhost`，也可显式带 `Host` 头验证服务端分流与渲染）：
  ```bash
  curl -i -H "Host: ${SIMPLEBASE_PROJECT_ID}.localhost" "http://127.0.0.1:8080/"
  ```
  预期返回 `HTTP/1.1 200 OK`、`Content-Type: text/html; charset=utf-8`（HTML 为 `Cache-Control: no-cache`，JS/CSS/图片等为 `public, max-age=300`）。

## 5. 行为细节与常见问题

| 现象 / 规则 | 说明与处理 |
| --- | --- |
| 控制台下载链接打不开网页（直接变成下载附件） | 预期行为：控制台源的 `/s3/objects/content` 与 `/files/:token` 强制 HTML 走 `attachment` 防 XSS；**必须在 `<project_id>.<base_domain>` 子域名上访问**才会内联渲染并执行脚本 |
| 子域名访问返回 `404` | 逐项核对：① 请求 `Host` 是否精确为 `<8位小写project_id>.<base_domain>`（控制台域名直接请求 `/__site/*` 必返 404）；② `GET /s3/site` 中 `publishable` 是否为 `true`；③ `GET /s3/public` 是否覆盖了实际文件路径（访问 `/` 时实际查找 `index.html`）；④ 只读副本最多有 `sites.cache_ttl`（默认 30s）同步延迟 |
| `site_not_publishable`（400） | 调 `GET /v1/projects/<id>/s3/site` 看 `reason`：`site_domain_unconfigured`（服务端未配置 `base_domain`）、`project_id_not_dns_safe`（项目 ID 含大写或首尾 `-`）、`system_project`（`sb-admin` 禁止发布） |
| `mime_mismatch`（415） | 手工 `curl -F` 上传 `.js`/`.css`/`.html` 时声明了与嗅探结果冲突的 MIME（改走 `simplebase object upload` 或声明 `application/octet-stream`）；或 `.svg` 含 `<?xml` 头（去掉该头） |
| `forbidden`（403） | 公开路径用了仅有 `database:write` 的运行时 Key；改用具备 `database:admin` 的发布 Key |
| 目录无斜杠跳转 | 访问 `/app`（无扩展名）且 `app/index.html` 已公开存在时，服务端返回 `301` 重定向到 `/app/` |
