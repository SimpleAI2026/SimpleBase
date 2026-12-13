# Design

## 目标与边界

- 首页三张卡片直接对应三个 `examples/` 站点：`jd`（已有）、`wechat`（新增）、`x-feeds`（新增）。
- 种子提示词只承诺平台能力（SQL / 集合 / KV / 对象存储 / 云函数 / 触发器 / 定时任务 / 站点发布），不承诺匿名写入与第三方登录。
- 不新增第三方依赖，不改公开 API、系统库与配置结构；迁移遵守 DuckLake 约束（不写 `PRIMARY KEY` / `UNIQUE` / `CREATE INDEX`）。

## 首页卡片

| 模板 id | 图标 | 产出徽标 | 提示词要点 |
| --- | --- | --- | --- |
| `jd` | `store`（店铺） | 表、函数、定时、站点 | 商品/订单/优惠券/购物车表，算价与推荐函数，每日统计 cron，发布商城页 |
| `wechat` | `chat`（对话气泡） | 表、集合、函数、站点 | 会话/消息表 + 消息事件集合，消息处理函数，发布聊天页 |
| `x-feeds` | `feed`（报纸） | 表、集合、函数、站点 | 帖子/点赞/关注表 + 动态事件集合，时间线函数，发布 feeds 页 |

模板 id 与后端 starter 白名单无关（前端常量自洽即可）：`useStarterThread` 只按 id 查 `STARTER_TEMPLATES`，`StarterTemplate` 懒加载的种子提示词按 `pages.home.starters.<id>.prompt` 取文案。

实现点：

- `ui/src/constants/starter-prompts.ts`：三个模板改为 `jd` / `wechat` / `x-feeds`，`icon` 联合类型扩为 `'dashboard' | 'portfolio' | 'notice' | 'store' | 'chat' | 'feed'`。
- `HomeStarterPrompts.vue`：`ICONS` 补 `StoreIcon` / `MessagesSquareIcon` / `NewspaperIcon`（`@lucide/vue` 已在依赖内）。
- `ui/src/locales/{zh-CN,en-US}.ts`：替换 `pages.home.starters.*` 文案与提示词。
- 测试：`StarterComponents.test.ts`、`StarterFlow.test.ts`、`starter-utils.test.ts`、`useStarter.test.ts`、`useStarterThread.test.ts`、`AgentManager.test.ts` 中模板 id 与文案断言同步。

## 新增示例 wechat

目录结构与现有站点一致：

```
examples/wechat/
├── README.md          # 页面、接口、能力覆盖、验证清单
├── .env               # init 脚本签发的运行时 Key（mode 600，不入库）
├── simplebase.json    # 项目 ex-wechat1，库 wechat，1 库 + data_model
├── migrations/001_init.sql   # users/conversations/members/messages/kv 无关表
├── seed/wechat.sql + kv.json + images/*.svg（头像）
├── functions/moderation.go  # 消息合规检查（命中词返回 replace）
├── functions/digest.go      # 会话摘要（未读与活跃度打分）
├── functions/audit.go       # 触发器回调
├── server/main.mjs          # BFF：会话、消息、发送、未读、通讯录
├── web/index.html           # 三栏聊天页（会话列表 / 消息流 / 通讯录）
└── web/config.js
```

数据模型（DuckLake 兼容）：

- `users(id, name, avatar_key, status, last_seen_at)`
- `conversations(id, kind, title, created_at)`
- `conversation_members(conversation_id, user_id, last_read_message_id, muted, joined_at)`
- `messages(id, conversation_id, sender_id, kind, content, media_key, reply_to, created_at, revoked)`
- `friend_requests(id, from_user, to_user, status, created_at)
- `moments`（朋友圈）`+ moment_likes`

能力覆盖：SQL 表、集合 `wechat_events`（record_change 触发器）、KV（`wechat:unread:*`、`wechat:draft:*`、`wechat:online:*` zset）、对象存储（头像 `wechat/avatars/`）、云函数（moderation / digest / audit）、定时任务 `wechat_daily`（每天 03:00 汇总未读与活跃）、触发器审计落 `audit_log`。

## 新增示例 x-feeds

```
examples/x-feeds/
├── README.md / simplebase.json   # 项目 ex-feed001，库 feeds
├── migrations/001_init.sql       # users/posts/likes/follows/hashtags
├── seed/feeds.sql + images/*.svg（头像）
┑── functions/timeline.go         # 时间线合并与去重排序
├── functions/audit.go
├── server/main.mjs               # BFF：timeline / post / like / follow / 搜索
└── web/index.html                # 两/三栏 feeds 页
```

数据模型：`users(id, handle, name, avatar_key, bio, followers_count, following_count)`、`posts(id, user_id, text, media_keys, reply_to, repost_of, created_at)`、`likes(post_id, user_id, created_at)`、`follows(follower_id, followee_id, created_at)`、`hashtags(name, post_id)`、`topics(id, name, tag, description)`。

能力覆盖：SQL 表、集合 `feed_events`、KV（`feed:hot:*`、`feed:trend:*`）、对象存储（头像 `x-feeds/avatars/`）、云函数（timeline / audit）、定时任务 `feeds_daily`（每天 03:10 生成热榜）、cron `feeds_hot`、触发器审计。

## jd 优化

- 新迁移 `004_shop_enhance.sql`：`brands` 表、`products.brand_id`、`daily_stats` 增加 `order_count` 列。
- 前端：商品列表增加价格区间与最低评分筛选、首页品牌墙、领券中心入口。
- 新函数 `filters.go`（商品筛选参数校验 + 价格区间解析）；`/api/products` 支持 `min_price/max_price/rating` 查询参数。
- README 同步页面、能力覆盖与验证清单。

## 初始化与验证链路

- `examples/lib/init/run.mjs`：`cases` 默认列表与 `allowed` 白名单加入 `wechat`、`x-feeds`；`build(name)` 对新增站点同 `jd` 一样按需编译 `packages/js-sdk/dist`。
- `examples/README.md`：案例表与能力对照表补两行。
- `scripts/examples-verify/verify.sh`：站点冒烟断言覆盖新站点首页与核心接口。
- `skills/simplebase/references/sites.md` 提及新站点（`web/` 静态 + 同源/跨源 BFF）。

验证顺序：

1. `openspec validate refresh-home-starters-with-app-examples --strict`
2. 前端 `yarn typecheck && yarn test && yarn build`
3. 启动本地实例，`./examples/init.sh --only jd,wechat,x-feeds`
4. 技能重放验证：复制到临时目录后 `python3 skills/simplebase/scripts/sbdev.py validate/plan/apply`，再跑站点冒烟
5. `scripts/examples-verify/verify.sh --only jd,wechat,x-feeds`
