# Tasks

## 0. 依赖与规范

- [x] 0.1 根 `AGENTS.md`：技术栈登记 driver.js 1.5.x，代码风格补「使用引导只用 driver.js、只经 `useTour`、锚点用 `data-tour`」
- [x] 0.2 `ui/AGENTS.md`：技术栈登记；新增「使用引导（driver.js）」章节（唯一引导库、调用入口、锚点、文案、`.sb-tour` 第三方 CSS 唯一例外、按钮视觉、交互、测试）；工程规则登记依赖例外 `driver.js ~1.5.0`
- [x] 0.3 `cd ui && yarn add driver.js@~1.5.0`（Yarn 4.17，生成 `"driver.js": "~1.5.0"` 并更新 `yarn.lock`）；确认安装版本为 1.5.x、`yarn install --immutable` 可复现
  - 实际安装 1.5.0；package.json 与 yarn.lock 已更新
- [x] 0.4 核对安装包 `node_modules/driver.js/dist/driver.js.d.mts` 的 `Config` / `DriveStep` / `PopoverDOM` 与 design §2.1 一致；如有偏差先回写 design

## 1. 状态与步骤定义

- [x] 1.1 新建 `ui/src/stores/tour.ts`：`TOUR_STORAGE_KEY = 'sb_tour_v1'`，state `{ console?: { version, seenAt, mode } }`，`shouldAutoStart(version)` / `markSeen(mode, version)` / `reset()`；localStorage 读写抛错时降级为内存态
- [x] 1.2 新建 `ui/src/constants/consoleTour.ts`：`TOUR_VERSION = 1`；`interface ConsoleTourStep { id, target, side, align, required, titleKey, bodyKey }`；六步 `sidebar-nav` / `project-switcher` / `header-tools` / `main-view` / `docs-link` / `user-menu`，只写 i18n key
- [x] 1.3 单测 `ui/tests/tour-store.test.ts`：同版本不自动启动、版本提升后启动、`reset` 后可启动、损坏 JSON 与 localStorage 抛错降级

## 2. `useTour`（唯一 driver.js 调用方）

- [x] 2.1 新建 `ui/src/composables/useTour.ts`：模块级单例；`start({ replay })` / `replay()` / `stop()` / `active`；`await import('driver.js')` 与 `await import('driver.js/dist/driver.css')` 动态加载，重复 `start` 先 `destroy`
- [x] 2.2 锚点过滤：`nextTick` + 一帧 rAF 后解析 `[data-tour="…"]`，剔除未命中 / 零尺寸 / `display:none` / `visibility:hidden`；必选步骤最多轮询 2000ms；可见步骤为空时不 `drive` 且不写已读；`element` 传函数，不依赖 driver.js 的居中回退
- [x] 2.3 配置：`animate` / `smoothScroll` / `allowClose` / `allowKeyboardControl` / `disableActiveInteraction` / `showProgress` 为 true，`stagePadding: 6`、`stageRadius: 12`、`popoverOffset: 10`、`overlayOpacity: 1`、`popoverClass: 'sb-tour'`、`showButtons: ['next','previous','close']`；`overlayColor` 取 `--tour-scrim` 计算值
- [x] 2.4 文案：用 `@/locales` 的 `t()` 生成 title / description / `nextBtnText` / `prevBtnText` / `doneBtnText` / `progressText`（保留 `{{current}}` / `{{total}}` 占位）；引导中切换语言或主题 → `setConfig` + `refresh()`
- [x] 2.5 钩子：`onPopoverRender` 给按钮追加 `buttonVariants`（下一步 / 完成 `default sm`，上一步 `outline sm`）并给关闭按钮加 `aria-label`；`onHighlighted` 更新 `aria-live` 节点；`onDestroyStarted` 区分 completed / skipped，非 replay 时 `markSeen`，再 `destroy()`；`onDestroyed` 归还焦点（原元素卸载时聚焦 `main`）、`active = false`
- [x] 2.6 `router.afterEach` 期间引导运行则 `refresh()`；`stop()` 只 `destroy` 不写已读
- [x] 2.7 单测 `ui/tests/use-tour.test.ts`（`vi.mock('driver.js')` + `vi.mock('driver.js/dist/driver.css')`）：锚点过滤三种情形、空步骤不 `drive`、文案语言、completed / skipped 写入、replay 与 `stop` 不写、重复 `start` 先 `destroy`、按钮 class 注入、焦点归还、`overlayColor` 取自 token

## 3. 样式

- [x] 3.1 `ui/src/style.css` 的 `:root` 与 `.dark` 各定义 `--tour-scrim`（基于语义 token 的 `color-mix`）
- [x] 3.2 `@layer components` 内集中写 `.sb-tour` 前缀覆盖：气泡背景 / 文字 / 边框 / 圆角 / 阴影 / 字体 / 最大宽度 `min(20rem, calc(100vw - 2rem))`、标题与描述字号、进度文字、关闭按钮、箭头颜色；只引用语义 token，无十六进制与固定色
- [x] 3.3 处理库的 `.driver-popover-footer button { all: unset }`，确保 `buttonVariants` class 生效（浅色 / 深色各截图对比 `Button` 组件）
  - 做法：`@import "driver.js/dist/driver.css" layer(components.driver)` 把库样式放进低优先级子层，Tailwind utilities 与 `.sb-tour` 覆盖无需 `!important`；浅色截图已核对，深色与窄屏留待 6.4 手测

## 4. 控制台接入

- [x] 4.1 `ui/src/layouts/DefaultLayout.vue`：为 `<NavMenu>`、`<GlobalProjectSwitcher>`、顶栏工具区、`router-view` 容器、顶栏文档入口、`<UserMenu>` 外包元素加 `data-tour`；不改 `components/ui/**`
- [x] 4.2 自动启动：已登录 + `/console` + `shouldAutoStart(TOUR_VERSION)` + 登录 / 强制改密 / 改密 / 设置弹窗均关闭；`onMounted` 后 `requestIdleCallback`（降级 `setTimeout 300ms`）；同会话内存标记防重复；条件未满足时 `watch` 等待
- [x] 4.3 异常联动：引导中上述弹窗打开或 `lastUnauthorizedAt` 变化 → `stop()`；布局卸载时 `stop()`
- [x] 4.4 `ui/src/components/UserMenu.vue`：新增「重新查看引导」（`@lucide/vue` `CompassIcon`），先关闭 Popover 再 `replay()`
- [x] 4.5 单测：`DefaultLayout` 自动启动 / 弹窗打开不启动 / 401 时 `stop`；`UserMenu` 点击重放调用 `replay`（`useTour` 以 `vi.mock` 替身）

## 5. 文案

- [x] 5.1 `ui/src/locales/zh-CN.ts`：`components.tour.{steps.<id>.title|body, next, prev, done, close, progress, live}` 与 `components.userMenu.replayTour`
- [x] 5.2 `ui/src/locales/en-US.ts` 同构补齐，`ui/tests/i18n.test.ts` 通过
- [x] 5.3 文案只讲「这里是什么、下一步点哪」；插值用命名参数，不在 `v-for` 里现拼 key

## 6. 验证

- [x] 6.1 `cd ui && yarn typecheck`：0 错误
- [x] 6.2 `cd ui && yarn test`：新增用例通过，coverage 不低于 `vite.config.ts` 阈值
- [x] 6.3 `cd ui && yarn build`：通过；确认 driver.js 落在独立异步 chunk，主入口 chunk 不含 `driver-popover`，记录体积变化到 design 实施记录
- [x] 6.4 `./build.sh --ui-only` 同步 `internal/web/dist` 后本地手测：浅色 / 深色、`sm` 以下窄屏、侧栏折叠、中英切换、`Esc` / 方向键 / `Tab`、点遮罩关闭、重放
  - 结果见 design §11「手测记录」；深色遮罩与正文对比度据此调整
- [x] 6.5 `tests/e2e/lib/fixtures.sh` 给既有用例预置 `sb_tour_v1` 已读；新增 `tests/e2e/cases/00-global/NN-console-tour.sh`：首次出现 `.driver-popover.sb-tour` → 走完 → 刷新不出现 → 用户菜单重放出现
- [x] 6.6 `tests/e2e/run.sh --only 00-global` 与 `02-agents`、`05-databases` 回归 0 失败

## 7. 收尾

- [x] 7.1 design §11 补实施记录（步骤数、锚点、chunk 体积、覆盖率、E2E 结果）
- [x] 7.2 `openspec/README.md` 在途变更表更新进度
- [x] 7.3 `openspec validate add-console-onboarding-tour --strict` 通过；完成后 `openspec archive add-console-onboarding-tour`，delta 合入 `specs/console-ui/spec.md`
