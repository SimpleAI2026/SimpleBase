# Proposal

## Why

首页「试试这样说」目前只有销售看板、作品集、公告板三个「建表 + 发布静态页」的轻量模板，用户看不出 SimpleBase 能承载真实的多页面应用；仓库里已有的 `jd` 等站点示例又没有接到首页入口。把首页样例换成三个贴近日常业务的应用（仿 JD 商城、微信聊天网页版、类 X 的 feeds），并让每个样例在 `examples/` 里有可用 `skills/simplebase` 重放的完整工程，可以让首页入口直接演示平台的全部核心能力。

## What Changes

- 首页「试试这样说」的三张卡片替换为：仿 JD 购物商城、微信聊天网页版、类 X 的 feeds 平台；确认弹窗预览、自动发送的种子提示词与卡片产出徽标同步更新。
- 新增站点示例 `examples/wechat`（微信聊天网页版）与 `examples/x-feeds`（类 X feeds 平台），沿用现有示例结构：`simplebase.json` 清单、追加式迁移、种子数据、云函数、触发器、定时任务、本地 BFF 与纯静态前端，前端不携带 Key。
- 优化既有 `examples/jd`：商品列表支持按价格区间与评分筛选、经营看板补近 7 天趋势与分类销量占比、首页新增品牌墙与领券入口。
- 三个站点接入统一初始化与验证链路：`examples/lib/init/run.mjs` 的用例白名单与按例构建、`examples/README.md`、`scripts/examples-verify/verify.sh` 的冒烟断言。
- 不改变公开 API、错误形状、系统库与配置结构，不新增第三方依赖。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `dev-experience`：站点示例清单一致要求中的示例集合从四个扩展为七个（补充 `jd`、`wechat`、`x-feeds`），并要求每个站点示例 MUST 能通过技能工作区重放到本地实例。
- `console-ui`：「数据看板与首页引导」中的首页提示词行为保持不变（确认弹窗 → 建项目 → 自动发送一次种子提示词），但首页展示的样例集合变更，需要把「展示哪些模板」写入需求并同步其场景。

## Impact

- 前端：`ui/src/constants/starter-prompts.ts`、`ui/src/components/home/HomeStarterPrompts.vue`、`ui/src/locales/{zh-CN,en-US}.ts` 及 `ui/tests/` 下的 starter 相关测试。
- 示例：新增 `examples/wechat/`、`examples/x-feeds/`，修改 `examples/jd/`（迁移只追加）、`examples/lib/init/run.mjs`、`examples/README.md`。
- 验证脚本：`scripts/examples-verify/verify.sh` 及其冒烟用例。
- 风险：示例工程体量大，迁移必须遵守 DuckLake 约束（不写 `PRIMARY KEY` / `UNIQUE` / `CREATE INDEX`），站点发布必须限定 `web/` 前缀；种子提示词需与示例能力口径一致，避免助手承诺平台做不到的事。
