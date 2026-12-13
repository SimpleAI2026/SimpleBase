# 微信聊天（网页版）

仿微信的本地全栈示例：会话列表、消息收发与撤回、未读角标、免打扰、通讯录、好友申请、朋友圈点赞。
数据全部落在本地 SimpleBase（SQL 表 + 集合文档 + KV + 对象存储），前端不携带 Key。

```bash
./examples/init.sh --only wechat
set -a; . examples/wechat/.env; set +a
node examples/wechat/server/main.mjs
```

浏览 `http://127.0.0.1:8094`。

## 页面与接口

| 视图 | 入口 | BFF |
| --- | --- | --- |
| 会话列表（未读角标、免打扰、最近消息） | 左侧栏 | `GET /api/conversations` |
| 消息流（发送、撤回、引用） | 点会话 | `GET /api/conversations/messages?id=`、`POST /api/messages`、`POST /api/messages/<id>/revoke` |
| 标为已读 / 免打扰 | 会话头部按钮 | `POST /api/conversations/<id>/read`、`POST /api/conversations/<id>/mute` |
| 通讯录与好友申请 | 左侧导航「通讯录」 | `GET /api/contacts` |
| 朋友圈（点赞） | 左侧导航「朋友圈」 | `GET /api/moments`、`POST /api/moments/<id>/like` |
| 平台能力 | 左侧导航「平台能力」 | `GET /api/platform` |

发送接口要求 `Idempotency-Key`（UUID）：BFF 先用 KV `SET NX EX 600` 抢锁，重复提交返回同一条消息，不重复写入。

## 能力覆盖

| 能力 | 落在哪 |
| --- | --- |
| 数据库（SQL） | `users`、`conversations`、`conversation_members`、`messages`、`friend_requests`、`moments`、`moment_likes`、`audit_log` 共 8 张表 |
| 集合文档 | `wechat_events`（消息发送 / 撤回事件流，驱动 record_change 触发器） |
| KV | `wechat:hot:stickies`（热门表情）、`wechat:online:lock`、`wechat:active:conversations`（zset 活跃度）、发送幂等锁 `wechat:idem:*` |
| 对象存储 | `wechat/avatars/*.svg` 头像（`object_event:wechat/avatars/` 触发审计） |
| 云函数 | `moderation.Check`（消息合规）、`digest.Rank`（会话排序）、`digest.Tick`（每日窗口）、`audit.OnRecord/OnObject/OnHttp` |
| 定时任务 | `wechat_daily`（每天 03:00 cron），有 completed 运行记录 |
| 事件触发器 | `record_change:wechat_events`、`object_event:wechat/avatars/`、`http` |
| 事务与幂等 | 发送消息先过合规函数，幂等键 + KV 抢锁防重复；撤回校验 2 分钟窗口与发送者 |

## 关键实现

- **合规检查在云函数里**：`moderation.Check`（`functions/moderation.go`）命中风险词返回 `ok=false` 与替换文案，BFF 拒绝落库。
- **会话排序在云函数里**：`digest.Rank`（`functions/digest.go`）按未读数与最近活跃时间打分，同分用 ID 保证稳定顺序，不 import `sort`。
- **未读数用 SQL 计算**：`conversation_members.last_read_message_id` 记录每人最后已读消息，未读数 = 晚于该消息且非我发送的消息数。
- **消息事件入集合**：发送 / 撤回时向 `wechat_events` 写一条文档，record_change 触发器调用 `audit.OnRecord`，云函数再回调 BFF `/api/hooks/audit` 落 `audit_log`。
- **头像**：`seed/images/*.svg` 上传到 `wechat/avatars/`，页面经 `s3/presign` 取 URL（本地模式返回 data URL）。

## 验证清单

控制台切到 `ex-wx001`：

- 库 `wechat`：`users`(5)、`conversations`(4)、`conversation_members`(10)、`messages`(9)、`friend_requests`(1)、`moments`(2)、`moment_likes`(2)、`audit_log`，以及 `_migrations`。
- KV：`wechat:hot:stickies`、`wechat:online:lock`、`wechat:active:conversations`。
- 对象：`wechat/avatars/` 下 7 张头像。
- 云函数：`moderation`（`Check` 试跑）、`digest`（`Rank` / `Tick` 试跑）、`audit`。
- 定时任务：`wechat_daily`（每天 03:00）有一条 completed 运行记录。

命令行自检：

```bash
set -a; . examples/wechat/.env; set +a
./simplebase function invoke --name moderation --export Check \
  --input '{"content":"恭喜你中奖了，点击领取"}'
./simplebase function invoke --name digest --export Rank \
  --input '{"items":[{"id":"c1","unread":2,"last_active_at":"2026-11-01T00:00:00Z"}]}'
./simplebase sql query --database "$SIMPLEBASE_DATABASE_ID" \
  --statement "SELECT conversation_id, COUNT(*) FROM messages GROUP BY conversation_id"
```

## 发布到子域名站点

`web/` 是纯静态目录（不需要构建），页面调的 `/api/*` 在 `server/main.mjs`（BFF）里，**站点面只读、没有后端接口**，所以 BFF 必须另起：

1. 启动 BFF：`WECHAT_PORT=8094 node examples/wechat/server/main.mjs`（平台页写入类动作需额外 `WECHAT_PLATFORM_WRITE=1`，默认返回 403）。
2. 把 `web/config.js` 改成 `window.__SB_CONFIG__ = { apiBase: 'http://127.0.0.1:8094' }`（只放 BFF 地址，不放 Key）。
3. 复制到临时目录后发布：`python3 skills/simplebase/scripts/sbdev.py site deploy -C <临时目录> --dist web --prefix web/`，访问 `http://ex-wx001.localhost:8080/web/`。

BFF 的 CORS 为 `Access-Control-Allow-Origin: *`，且没有登录：**只适合本地与演示，不要绑定到公网地址。**

## 限制

- 单用户演示（`u-me`），没有登录与鉴权；Key 只在服务端 `.env`。
- 消息合规为最小词表演示，生产应接入内容安全服务。
- 未读数按「晚于最后已读消息」计算，没有按人逐条已读；群聊已读状态为简化模型。
- 平台能力缺口见 `openspec/changes/close-legacy-backlog`。
