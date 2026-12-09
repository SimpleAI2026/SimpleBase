# Design

## 1. 目标

在 `/console` 首次进入时给出一条 6 步的使用引导，讲清「侧栏是产品地图 → 先切项目 → 顶栏工具 → 主内容区 → 文档在哪 → 随时能重放」。约束：引导库只用 driver.js 1.5.x，文案只进 i18n，颜色只引用语义 token，测试覆盖计入 90% 阈值。

## 2. 选型（2026-10 公开数据）

| 方案 | 许可 | 体积（gzip） | 结论 |
| --- | --- | --- | --- |
| **driver.js 1.5.0** | MIT | JS ~6.5 KB + CSS ~1 KB，零依赖 | **采用**（用户已批准新增依赖） |
| @globalhive/vuejs-tour 3.0.x | MIT | 小 | 社区规模小 |
| vue-joyride / v-onboarding | MIT | 中 | 维护活跃度低 |
| intro.js 8.x / shepherd.js 15.x | AGPL-3.0 或商业 | 15–19 KB | 排除：许可 |

版本锁 `~1.5.0`：npm 上 1.x 已到 1.14.0，用户指定 1.5.x；`~` 只接受补丁版本，避免 `driver-*` 类名或 `Config` 字段在小版本间漂移导致覆盖样式失效。后续升级单独走变更并核对 `dist/driver.css`。

### 2.1 已核对的 1.5.0 能力（`dist/driver.js.d.mts`、`dist/driver.js.mjs`）

| 需求 | driver.js 提供 | 本项目补充 |
| --- | --- | --- |
| 遮罩挖孔 | SVG 遮罩；`overlayColor` / `overlayOpacity` / `stagePadding` / `stageRadius` | `overlayColor` 取 `--tour-scrim` 计算值 |
| 气泡定位 | `side` / `align` / `popoverOffset`，视口内翻转 | — |
| 跟随 | `resize` / `scroll` 监听 + `refresh()`；`scrollIntoView` | 路由切换后手动 `refresh()` |
| 键盘 | `Esc` / `ArrowLeft` / `ArrowRight`（`allowKeyboardControl`） | — |
| 焦点 | `Tab` 在气泡内循环，打开时聚焦首个按钮 | 关闭后焦点回到原元素（库不做） |
| ARIA | 气泡 `role="dialog"` + `aria-labelledby` / `aria-describedby`；目标加 `aria-haspopup` / `aria-expanded` | `aria-live` 进度播报（`onHighlighted` 写入隐藏节点） |
| 文案 | `nextBtnText` / `prevBtnText` / `doneBtnText` / `progressText`（`{{current}}` / `{{total}}`） | 全部来自 i18n |
| 钩子 | `onPopoverRender` / `onHighlighted` / `onDestroyStarted` / `onDestroyed` / `onCloseClick` | 写已读、注入按钮 class |
| 缺失元素 | **回退为屏幕中央的 `driver-dummy-element`（side=over）** | **启动前过滤，不依赖此回退** |

## 3. 结构

```text
constants/consoleTour.ts    步骤定义（id、data-tour 目标、side/align、i18n key）+ TOUR_VERSION
stores/tour.ts              已读状态（localStorage 'sb_tour_v1'，带 version 与 mode）
composables/useTour.ts      唯一 driver.js 调用方：动态加载、锚点过滤、文案、钩子、销毁
layouts/DefaultLayout.vue   data-tour 锚点、自动启动时机、异常联动 stop()
components/UserMenu.vue     「重新查看引导」入口 → useTour().replay()
style.css                   --tour-scrim token + .sb-tour 覆盖（唯一第三方 CSS 例外）
```

不再自研 `SbTour.vue` 渲染层。

## 4. 步骤与锚点

锚点一律 `data-tour="<id>"`，`element` 传函数 `() => document.querySelector(...) ?? undefined`；`components/ui/**` 不加锚点，在业务侧外包一层：

| # | `data-tour` | 位置 | side / align | 可缺失 |
| --- | --- | --- | --- | --- |
| 1 | `sidebar-nav` | `DefaultLayout` 包裹 `<NavMenu />` | right / start | 否 |
| 2 | `project-switcher` | 包裹 `<GlobalProjectSwitcher>` | bottom / end | 是 |
| 3 | `header-tools` | 顶栏工具区（主题 / 设置 / 语言） | bottom / end | 是（`<sm` 隐藏） |
| 4 | `main-view` | `router-view` 容器 | over / center（`left` 不足时） | 否 |
| 5 | `docs-link` | 顶栏文档入口 | bottom / end | 是（窄屏隐藏） |
| 6 | `user-menu` | 包裹 `<UserMenu>` | bottom / end | 是（未登录） |

第 4 步主内容区过大，side 用 `left` 会落到侧栏上，改用 `over` + `stagePadding: 0`，气泡居中盖在内容区上方。

## 5. useTour

```ts
interface UseTour {
  start(opts?: { replay?: boolean }): Promise<void>  // 动态加载 → 过滤 → drive()
  replay(): Promise<void>                            // start({ replay: true })
  stop(): void                                       // destroy()，不写已读
  active: Readonly<Ref<boolean>>
}
```

1. **动态加载**：`const { driver } = await import('driver.js')`。CSS 不动态加载（实施时调整，见 §11）：`style.css` 以 `@import "driver.js/dist/driver.css" layer(components.driver)` 引入到低优先级子层，`.sb-tour` 覆盖放 `@layer components`，不使用 `!important`。
2. **锚点过滤**：对每步 `querySelector`，剔除未命中、`getBoundingClientRect()` 宽高为 0、`getComputedStyle` 为 `display:none` / `visibility:hidden` 的步骤；可见步骤为空 → 直接结束且不写已读。异步渲染：首次过滤前等 `nextTick` + 一帧 `requestAnimationFrame`，对必选步骤（1、4）最多轮询 2000ms。
3. **文案**：用 `@/locales` 的 `t()` 生成 `popover.title/description`、按钮文本与 `progressText: t('components.tour.progress', { current: '{{current}}', total: '{{total}}' })`；监听 `settingsStore.locale`，引导中切换语言 → `setConfig` + `refresh()`。
4. **配置**：`animate: true`、`smoothScroll: true`、`allowClose: true`、`allowKeyboardControl: true`、`disableActiveInteraction: true`、`showProgress: true`、`stagePadding: 6`、`stageRadius: 12`（对齐 `rounded-xl`）、`popoverOffset: 10`、`overlayOpacity: 1`（透明度已含在 token 中）、`popoverClass: 'sb-tour'`、`showButtons: ['next', 'previous', 'close']`。
5. **钩子**：
   - `onPopoverRender(dom)`：给 `nextButton` 追加 `buttonVariants({ size: 'sm' })`，`previousButton` 追加 `buttonVariants({ variant: 'outline', size: 'sm' })`，`closeButton` 加 `aria-label = t('components.tour.close')`；
   - `onHighlighted`：更新 `aria-live` 节点文本 `t('components.tour.live', { current, total, title })`；
   - `onDestroyStarted`：区分完成（`isLastStep()` 且由「完成」触发）与跳过，非 replay 时 `tourStore.markSeen(mode, TOUR_VERSION)`，然后 `driver.destroy()`；
   - `onDestroyed`：恢复打开前记录的 `document.activeElement`（已卸载则聚焦 `main`），`active = false`。
6. **路由**：本期 6 步都在 `DefaultLayout` 常驻元素上，**不跨路由**；`router.afterEach` 期间引导若仍在运行则 `refresh()`。跨路由步骤留作后续扩展（需在 `onNextClick` 中 `await router.push` 后 `moveNext()`）。
7. **单例**：模块级持有一个 driver 实例，重复 `start` 先 `destroy` 旧实例。

## 6. 样式覆盖

`style.css` 新增：

```css
:root  { --tour-scrim: color-mix(in oklab, var(--foreground) 50%, transparent); }
.dark  { --tour-scrim: rgb(0 0 0 / 0.62); }   /* 深色下用背景色混合会让遮罩与页面同色，高亮看不出，改纯黑半透明 */

@layer components {
  .sb-tour.driver-popover { background: var(--popover); color: var(--popover-foreground);
    border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-lg, 0 8px 24px color-mix(in oklab, var(--foreground) 12%, transparent));
    font-family: var(--font-sans); max-width: min(20rem, calc(100vw - 2rem)); }
  .sb-tour .driver-popover-title { font: 600 0.9375rem/1.4 var(--font-sans); }
  .sb-tour .driver-popover-description { font: 400 0.875rem/1.6 var(--font-sans); color: var(--muted-foreground); }
  .sb-tour .driver-popover-progress-text { color: var(--muted-foreground); font-size: 0.75rem; }
  .sb-tour .driver-popover-close-btn { color: var(--muted-foreground); }
  .sb-tour .driver-popover-arrow { border-color: var(--popover); }   /* 各 side 透明边沿用库规则 */
  .sb-tour .driver-popover-footer button { all: revert-layer; }        /* 交给 buttonVariants */
}
```

- driver.js 的 `overlayColor` 写进 SVG `fill`，不能直接传 `var(--…)`；`useTour` 启动时用 `getComputedStyle(document.documentElement).getPropertyValue('--tour-scrim')` 取值，主题切换时 `setConfig` + `refresh()`。
- `.driver-popover-footer button { all: unset }` 来自库：库样式在 `components.driver` 子层，层级低于 `utilities`，`buttonVariants` 的 Tailwind class 因此直接生效（已用真实渲染截图确认），不需要 `revert-layer`。
- z-index：库默认 `1000000000`；reka 弹层（Popover / Dialog）在引导期间不会打开（启动条件排除），无需调整。

## 7. 生命周期

自动启动条件（全部满足）：

- `authStore.isAuthenticated`；
- 当前路由在 `/console` 下；
- `tourStore.shouldAutoStart(TOUR_VERSION)`；
- `authStore.loginOpen` / `mustChangePassword` / `passwordDialogOpen` / 设置弹窗均为假；
- `onMounted` 后 `requestIdleCallback`（降级 `setTimeout 300ms`）。

不满足时 `watch` 等待；同会话内存标记防止重复弹出。引导中出现登录弹窗、强制改密、设置弹窗或 `lastUnauthorizedAt` 变化 → `stop()`（不写已读，下次再弹）。

## 8. 持久化

`localStorage['sb_tour_v1'] = { console: { version, seenAt, mode: 'completed' | 'skipped' } }`，与 `sb_settings_v1` 分开。读写失败降级为内存态。手动重放不改已读记录。

## 9. 测试

- 单测对 `driver.js` 与 `driver.js/dist/driver.css` `vi.mock`，捕获传入 `driver()` 的 config 与 `setSteps` / `drive` 调用：
  - `useTour`：缺失 / 零尺寸 / 隐藏锚点被过滤；可见步骤为空不调用 `drive`；文案为当前语言；`onDestroyStarted` 在完成 / 跳过时写入对应 `mode`，replay 不写；`stop()` 不写；重复 `start` 先 `destroy`；`onPopoverRender` 给按钮追加 class；焦点归还；
  - `stores/tour.ts`：版本比较、重置、损坏 JSON 与 localStorage 抛错降级；
  - `DefaultLayout`：已登录且未读时自动启动，弹窗打开时不启动，401 时 `stop()`；`UserMenu` 点击重放调用 `replay()`。
- 不在 jsdom 断言 SVG 遮罩几何，真实渲染在 E2E 验证。
- E2E（`tests/e2e/cases/00-global/`）：清空 `sb_tour_v1` → 进入 `/console` 出现 `.driver-popover` → 连续「下一步」到完成 → 刷新不再出现 → 用户菜单重放再次出现；`lib/fixtures.sh` 给其他用例预置已读。

## 10. 风险

| 风险 | 缓解 |
| --- | --- |
| 新增依赖 | MIT、零依赖、`~1.5.0` 锁补丁版本；只经 `useTour` 调用，替换成本局限一个文件 |
| 第三方 CSS 与 Tailwind 体系冲突 | `.sb-tour` 前缀集中覆盖，只引用语义 token；`ui/AGENTS.md` 登记为唯一例外 |
| 首屏体积 | 动态 `import()`，`yarn build` 检查主 chunk 不含 driver.js |
| 缺失元素居中回退 | 启动前过滤，不依赖库行为 |
| 遮罩挡住 E2E | 夹具预置已读 |
| 覆盖率 | 逻辑集中在 `useTour` / store，均有单测 |

## 11. 实施记录

- **依赖**：`driver.js@1.5.0`，`ui/package.json` 写 `~1.5.0`，`yarn.lock` 已更新；未改 `vite.config.ts` / `tsconfig.json`。
- **步骤与锚点**：6 步，`data-tour` 落在 `DefaultLayout`：`sidebar-nav`（包 `NavMenu`）、`project-switcher`（直接加在 `GlobalProjectSwitcher` 根元素，靠 Vue 属性透传）、`header-tools`、`main-view`（`router-view` 容器，同时加 `tabindex="-1"` 供焦点兜底）、`docs-link`、`user-menu`。
- **与设计的差异**：
  1. CSS 改为在 `style.css` 用 `@import ... layer(components.driver)` 引入，而不是 `useTour` 里动态 import：这样库样式天然低于 Tailwind utilities，不需要 `!important` / `revert-layer`；代价是约 4KB CSS 进入主 CSS（gzip 后约 1KB）。
  2. 必选锚点的等待改为 `Promise.all` 并行，最坏只等 2000ms，而不是逐步累加。
  3. `onNextClick` 自行接管：最后一步点「完成」走 `finish('completed')` 写已读；其余出口（关闭按钮、`Esc`、点遮罩）都落到 `onDestroyStarted` → `skipped`。`stop()` 直接 `destroy()` 并自行 `cleanup()`（库在无高亮元素时不回调 `onDestroyed`）。
  4. 启动前等一次 `nextTick`，登录态 / 路由 / 弹窗条件由 `useTourAutoStart`（同文件导出）在 `DefaultLayout` 中调用。
- **chunk**：`driver.js` 单独成 `driver.js-*.js`，21.1 KB（gzip 6.2 KB），主入口 chunk 不含 `driver-popover`；`index-*.css` 多出 `.sb-tour` 与库样式。
- **覆盖率**：`yarn test` 174 文件 / 1650 用例通过；整体 statements 96.88%、branches 91.74%、functions 91.15%、lines 96.88%（阈值 90%）；`useTour.ts` 99.59%、`stores/tour.ts` 92.3%、`consoleTour.ts` 98.27%。
- **E2E**：新增 `00-global/09-console-tour`（自动出现 → 走完 → 已读持久化 → 刷新不再出现 → 账号菜单重放 → `Esc` 关闭），用例总数 110；`harness.sh` 新增 `tour_mark_seen`，`ensure_login` 先预置 `sb_tour_v1` 已读，避免遮罩挡住其他用例。`00-global`、`02-agents`、`05-databases` 共 29 条全部通过。第一次运行 `tour-step1-title` 失败，原因是气泡不在无障碍快照里，改为直接读 DOM。
- **注意**：`tests/e2e/run.sh` 需显式传 `SBUI_PORT`（脚本里 `${SBUI_PORT}` 无默认值，既有问题，未改动）。

### 手测记录（6.4，隔离实例 :18088，真实浏览器）

| 场景 | 结果 |
| --- | --- |
| 浅色桌面 | 6 步完整；按钮为项目按钮样式；进度「第 n / 6 步」 |
| 深色 | 首次截图遮罩与页面同色、高亮不明显，且正文 / 进度文字偏暗 → `--tour-scrim` 深色改为 `rgb(0 0 0 / 0.62)`，气泡正文与进度改用 `--text-secondary`；复测后高亮侧栏清晰 |
| 窄屏 390px | 仅 4 步（顶栏工具 / 文档入口被隐藏而自动跳过），进度「第 1 / 4 步」；气泡 x=14..334 完整落在视口内，`scrollWidth` 等于视口宽，无横向溢出 |
| 侧栏折叠 | 锚点取折叠后的 47px 图标栏，气泡位于其右侧不遮挡高亮；从账号菜单重放正常 |
| 键盘 | `Tab` 在气泡内循环（下一步 ↔ 关闭），始终不离开气泡；`→` / `←` 切换步骤；首步「上一步」禁用 |
| 关闭方式 | 真实鼠标点遮罩、关闭按钮、`Esc` 都关闭引导并写入 `skipped` |
| 高亮区禁点 | 引导中点击被高亮的语言下拉无响应（`disableActiveInteraction` 生效） |
| 英文 | 切到 English 后重放，标题 `Navigation`、进度 `Step 1 of 6`、按钮 `Next` |
| 播报 | `aria-live` 区域内容为「第 1 步，共 6 步：功能导航」 |

遗留（非阻塞）：气泡无指向箭头 —— `side: right/bottom` 时库原本会画箭头，但覆盖样式把箭头颜色统一后在部分场景看不明显，不影响使用；折叠态下「引导中切换语言重绘」因高亮区禁点无法用鼠标触发，仅由单测覆盖。
