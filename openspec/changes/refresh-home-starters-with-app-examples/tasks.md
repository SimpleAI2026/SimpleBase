# Tasks

## 1. 首页卡片（ui）

- [x] 1.1 `ui/src/constants/starter-prompts.ts`：模板改为 `jd` / `wechat` / `x-feeds`，扩展图标联合类型与产出徽标
- [x] 1.2 `HomeStarterPrompts.vue`：补店铺 / 对话 / 报纸三个图标映射
- [x] 1.3 `ui/src/locales/zh-CN.ts` 与 `en-US.ts`：新增三个样例的 title / desc / prompt 文案（key 集合一致）
- [x] 1.4 同步 `ui/tests/` 下 starter 相关测试的模板 id 与文案断言

## 2. 新增示例 wechat

- [x] 2.1 清单与迁移：`simplebase.json`、`migrations/001_init.sql`
- [x] 2.2 种子数据：`seed/wechat.sql`、`seed/kv.json`、头像对象
- [x] 2.3 云函数：`moderation.go`、`digest.go`、`audit.go`
- [x] 2.4 BFF：`server/main.mjs`（会话、消息、发送、未读、通讯录、平台页数据）
- [x] 2.5 前端：`web/index.html` + `web/config.js`
- [x] 2.6 `README.md`

## 3. 新增示例 x-feeds

- [x] 3.1 清单与迁移：`simplebase.json`、`migrations/001_init.sql`
- [x] 3.2 种子数据：`seed/feeds.sql`、`seed/kv.json`、头像对象
- [x] 3.3 云函数：`timeline.go`、`audit.go`
- [x] 3.4 BFF：`server/main.mjs`
- [x] 3.5 前端：`web/index.html` + `web/config.js`
- [x] 3.6 `README.md`

## 4. jd 优化

- [x] 4.1 新迁移 `004_shop_enhance.sql`：`brands` 表、`products.brand_id`、`daily_stats` 补 `order_count`
- [x] 4.2 `functions/filters.go` 云函数（价格区间 / 评分解析与校验）
- [x] 4.3 BFF 扩展：`/api/products` 支持价格区间与评分筛选，`/api/home` 补品牌墙与领券入口
- [x] 4.4 前端：商品列表价格区间与评分筛选控件、首页品牌墙与领券入口
- [x] 4.5 `README.md` 同步

## 5. 初始化与验证链路

- [x] 5.1 `examples/lib/init/run.mjs`：用例白名单与按例构建加入 `wechat`、`x-feeds`
- [x] 5.2 `examples/README.md`：案例表与能力对照表补两行
- [x] 5.3 `scripts/examples-verify/verify.sh`：新站点冒烟断言
- [x] 5.4 `skills/simplebase/SKILL.md` 与 `references/sites.md` 提及新站点

## 6. 验证

- [x] 6.1 `openspec validate refresh-home-starters-with-app-examples --strict`
- [x] 6.2 前端 `yarn typecheck && yarn test && yarn build`
- [x] 6.3 本地实例 `./examples/init.sh --only jd,wechat,x-feeds`
- [x] 6.4 技能重放：复制到临时目录，`sbdev.py validate / plan / apply` 三站通过
- [x] 6.5 `scripts/examples-verify/verify.sh --only jd,wechat,x-feeds`
  > 6.2 / 6.5 的前端与示例冒烟已由 `fix-cloud-agent-console-integration` 任务 7.10 / 7.11 接管，完成后回到本变更勾选。
  > 2026-12-15 接管执行通过：先修复 examples-verify 的首次登录强制改密与新版示例 BFF 端口适配，`jd/wechat/x-feeds` 三站 A/B 全流程 PASS（fail=0、partial=0）。
