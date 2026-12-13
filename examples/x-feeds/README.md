# X 信息流

仿 X（Twitter）的本地全栈示例：关注 / 最新时间线、发帖与回复、点赞、关注、话题与热榜、搜索。
数据全部落在本地 SimpleBase（SQL 表 + 集合文档 + KV + 对象存储），前端不携带 Key。

```bash
./examples/init.sh --only x-feeds
set -a; . examples/x-feeds/.env; set +a
node examples/x-feeds/server/main.mjs
```

浏览 `http://127.0.0.1:8095`。

## 页面与接口

| 视图 | 入口 | BFF |
| --- | --- | --- |
| 时间线（关注 / 最新两个页签） | 主栏页签 | `GET /api/timeline?mode=following\|all` |
| 发帖与回复（280 字上限、幂等键） | 顶部输入框 | `POST /api/posts` |
| 帖子详情（回复列表） | 点帖子 | `GET /api/posts?id=` |
| 点赞（切换） | 帖子操作区 | `POST /api/posts/<id>/like` |
| 关注（切换） | 搜索结果用户行 | `POST /api/users/<id>/follow` |
| 探索（话题 + 热榜） | 左侧导航「探索」 | `GET /api/discover` |
| 话题页 | 点 `#话题` | `GET /api/hashtag?name=` |
| 搜索 | 右侧搜索框 | `GET /api/search?q=` |
| 平台能力 | 左侧导航「平台能力」 | `GET /api/platform` |

发帖接口要求 `Idempotency-Key`（UUID）：BFF 用 KV `SET NX EX 600` 抢锁，重复提交直接拒绝，不产生重复帖子。

## 能力覆盖

| 能力 | 落在哪 |
| --- | --- |
| 数据库（SQL） | `users`、`posts`、`likes`、`follows`、`hashtags`、`audit_log` 共 6 张表 |
| 集合文档 | `feed_events`（发帖 / 点赞 / 关注事件流，驱动 record_change 触发器） |
| KV | `feed:hot:topics`（热门话题）、`feed:trend:posts`（热榜 zset）、发帖幂等锁 `feed:idem:*` |
| 对象存储 | `x-feeds/avatars/*.svg` 头像（`object_event:x-feeds/avatars/` 触发审计） |
| 云函数 | `timeline.Merge`（时间线排序）、`timeline.Tick`（每日窗口）、`audit.OnRecord/OnObject/OnHttp` |
| 定时任务 | `feeds_daily`（每天 03:10 cron），有 completed 运行记录 |
| 事件触发器 | `record_change:feed_events`、`object_event:x-feeds/avatars/`、`http` |
| 幂等 | 发帖用 `Idempotency-Key` + KV 抢锁；点赞 / 关注先查后写，天然幂等 |

## 关键实现

- **时间线排序在云函数里**：`timeline.Merge`（`functions/timeline.go`）关注的作者 +30 分，每 10 个赞 +1（上限 20），24 小时内 +12；同分按 ID 保证稳定顺序，不 import `sort`。
- **话题**：发帖时从正文提取 `#话题`（2-20 字）写入 `hashtags`，探索页按话题聚合，话题页按话题取帖子。
- **热榜**：KV zset `feed:trend:posts` 存帖子热度分，探索页 `ZREVRANGE` 取前 10 再回表补作者与互动数。
- **事件入集合**：发帖 / 点赞 / 关注向 `feed_events` 写文档，record_change 触发器调用 `audit.OnRecord`，云函数再回调 BFF `/api/hooks/audit` 落 `audit_log`。

## 验证清单

控制台切到 `ex-xfeed`：

- 库 `feeds`：`users`(4)、`posts`(6)、`likes`(4)、`follows`(3)、`hashtags`(4)、`audit_log`，以及 `_migrations`。
- KV：`feed:hot:topics`、`feed:trend:posts`。
- 对象：`x-feeds/avatars/` 下 4 张头像。
- 云函数：`timeline`（`Merge` / `Tick` 试跑）、`audit`。
- 定时任务：`feeds_daily`（每天 03:10）有一条 completed 运行记录。

命令行自检：

```bash
set -a; . examples/x-feeds/.env; set +a
./simplebase function invoke --name timeline --export Merge \
  --input '{"posts":[{"id":"p1","user_id":"u-zhang","likes":12,"replies":3,"created_at":"2026-11-01T00:00:00Z"}],"following":["u-zhang"],"limit":10}'
./simplebase sql query --database "$SIMPLEBASE_DATABASE_ID" \
  --statement "SELECT name, COUNT(*) FROM hashtags GROUP BY name"
```

## 发布到子域名站点

`web/` 是纯静态目录（不需要构建），页面调的 `/api/*` 在 `server/main.mjs`（BFF）里，**站点面只读、没有后端接口**，所以 BFF 必须另起：

1. 启动 BFF：`FEEDS_PORT=8095 node examples/x-feeds/server/main.mjs`（平台页写入类动作需额外 `FEEDS_PLATFORM_WRITE=1`，默认返回 403）。
2. 把 `web/config.js` 改成 `window.__SB_CONFIG__ = { apiBase: 'http://127.0.0.1:8095' }`（只放 BFF 地址，不放 Key）。
3. 复制到临时目录后发布：`python3 skills/simplebase/scripts/sbdev.py site deploy -C <临时目录> --dist web --prefix web/`，访问 `http://ex-xfeed.localhost:8080/web/`。

BFF 的 CORS 为 `Access-Control-Allow-Origin: *`，且没有登录：**只适合本地与演示，不要绑定到公网地址。**

## 限制

- 单用户演示（`u-me`），没有登录与鉴权；Key 只在服务端 `.env`。
- 热榜分值为种子静态数据，真实场景应由定时任务按互动量重算（本示例的 cron 只生成统计窗口）。
- 转发为占位动作，只计数不落转发关系。
- 平台能力缺口见 `openspec/changes/close-legacy-backlog`。
