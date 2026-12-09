# Proposal

## Why

控制台有 12 个页面、三层概念（项目 → 数据库 → 集合/文档）和三个并列入口（数据、自动化、云助手），新用户首次登录后只能靠文档站自学：页面上没有任何指向「先切换项目、再建集合、再配助手」的线索。现有的引导能力只在首页提示词上（点击创建项目并发送种子提示词），控制台内部仍是零引导，用户常常停在空列表页不知道下一步该点哪里。

## What Changes

- **控制台首次使用引导**：登录后首次进入 `/console/*` 自动启动分步引导（product tour），依次高亮侧栏导航分组、项目切换器、顶栏工具区、主内容区、文档入口，最后在用户菜单处提示「随时可以重放」。
- **引入 driver.js 1.5.x**（MIT，零依赖，gzip 约 6.5 KB JS + 1 KB CSS）作为唯一引导库：遮罩挖孔、气泡定位、滚动跟随、键盘（`Esc` / `←` / `→`）、气泡内焦点循环与 `role="dialog"` 由库提供；经 `useTour` 动态 `import()`，不进首屏主包。经用户明确批准，`ui/package.json` 新增 `driver.js ~1.5.0`。
- **步骤定义单一数据源**：`constants/consoleTour.ts` 声明锚点（`data-tour` 属性）、i18n key 与 `side` / `align`；文案只进 `locales/{zh-CN,en-US}.ts`，两份 key 集合一致。
- **锚点缺失即跳过**：启动前过滤掉不存在、零尺寸或被隐藏的锚点（窄屏、侧栏折叠、无权限），不使用 driver.js 对缺失元素的居中回退，不出现指向空白处的气泡。
- **主题适配**：通过 `popoverClass: 'sb-tour'` 在 `style.css` 集中维护一组只引用语义 token 的覆盖，按钮复用 `buttonVariants`，明暗主题一致；这是 `ui/AGENTS.md` 登记的唯一第三方 CSS 覆盖例外。
- **持久化与重放**：`stores/tour.ts` + localStorage `sb_tour_v1`（带 `version`，改版后重新触发）；「完成」「跳过」都写入状态，同一版本不再自动弹出；用户菜单提供「重新查看引导」。
- **规范**：根 `AGENTS.md` 与 `ui/AGENTS.md` 登记 driver.js 为唯一引导库、依赖例外、调用入口与样式覆盖规则。
- **不改变现有行为**：不新增路由、不改后端 API 与权限模型；引导只在已登录且控制台布局挂载后运行。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `console-ui`：新增控制台使用引导的触发、步骤容错、持久化与重放、无障碍约束。

## Impact

- 依赖：`ui/package.json` 新增 `driver.js ~1.5.0`，`ui/yarn.lock` 随之更新（用户已批准）；不改 `vite.config.ts` / `tsconfig.json`。
- 前端新增：`ui/src/composables/useTour.ts`、`ui/src/constants/consoleTour.ts`、`ui/src/stores/tour.ts`。
- 前端修改：`ui/src/layouts/DefaultLayout.vue`（`data-tour` 锚点与自动启动）、`ui/src/components/UserMenu.vue`（重放入口）、`ui/src/style.css`（`--tour-scrim` token 与 `.sb-tour` 覆盖）、`ui/src/locales/{zh-CN,en-US}.ts`。
- 测试：`ui/tests/` 新增 `tour-store` / `use-tour` / 布局接入用例；`tests/e2e/` 增加引导用例并给既有用例预置已读。
- 文档与规范：根 `AGENTS.md`、`ui/AGENTS.md`（已更新）、`openspec/README.md` 在途变更表。
