# Design

## Context

现状（动机见 proposal.md - Why）：

- `DefaultLayout.vue` 使用 `ui/sidebar` 的 shadcn 风格实现：窄屏（`useMediaQuery('(max-width: 768px)')`）渲染为 Sheet 抽屉，`openMobile` 状态由 `SidebarProvider` 持有；`NavMenu.vue:22` 已发出 `navigate` 事件但全仓无消费方。
- `AiChatComposer.vue:279-288` 的 `onKeydown` 只判断 `Enter && !shiftKey`，未判断 `KeyboardEvent.isComposing`；发送按钮独立于键盘路径，始终可用。
- `AgentManager.vue:4` 窄屏为 `grid-cols-1`，`AgentWorkspaceSidebar`（群 + 常显会话列表）整段位于对话卡上方；对话卡高度 `calc(100svh-var(--header-height)-2*var(--page-pad))`。
- `DialogContent.vue:37` 与 `SbModal.vue:101` 的 `max-h-[calc(100vh-2rem)]`、`SettingsModal.vue:14` 的 `max-h-[min(calc(100vh-14rem),720px)]` 使用 `vh`；页面级对话区已用 `svh`。
- `AgentWorkspaceSidebar` 群行操作按钮为 `size-6`（24px）；`ui/switch` 已有 `after:-inset-x-3 after:-inset-y-2` 扩大命中区的先例。
- E2E 仅 `tests/e2e/cases/02-agents/10-plan-collapsed.sh` 有 375px 溢出断言，且提供 `cli set viewport W H` 原语（`00-global/10-page-tours.sh` 已用）。

约束：不新增依赖；不改 reka-ui 交互组件的测试桩约定；`data-tour` / `data-sidebar-*` 锚点被 `page-tours.test.ts` 与 E2E 静态扫描引用，结构调整必须保持锚点存在或同步更新。

## Goals / Non-Goals

**Goals:**

- 以最小结构改动修复三处手机端缺陷，桌面端像素级行为不变。
- 键盘行为同时修复 IME 误发送（桌面 + 移动）与手机换行。
- 回归用例固化 375px 视口下的溢出与关键交互。

**Non-Goals:**

- 不做全站触摸目标审计与改造，仅覆盖本次触及的云助手工作台导航；其余区域另行立项。
- 不重做云助手信息架构（如改成独立路由的移动会话列表页）。
- 不引入新的响应式断点体系或替换 `ui/sidebar` 的 768px 判定。
- 不处理 `GoFuncTestModal` 等固定最小高度的极端横屏场景（正文可滚动，暂不阻断）。

## Decisions

### D1 抽屉关闭：消费 `navigate` 事件，而非路由 watch

在 `DefaultLayout` 消费 `NavMenu` 的 `navigate` 事件调用 `useSidebar().setOpenMobile(false)`。实现修正：`SidebarProvider` 是 `DefaultLayout` 的子组件，其 setup 里无法注入该上下文，因此实际落点为 `DefaultLayout.vue` 内的包装组件 `SidebarNav`（provider 后代），由它渲染 `NavMenu` 并接 `onNavigate`；`NavMenu` 本身保持无环境耦合。

- 备选 A：`watch(route.fullPath)` 关闭抽屉。被否：点击当前已选中菜单项时路由不变，抽屉不会关闭，不满足「重复打开行为一致」场景。
- 备选 B：在 `NavMenu` 内部自行调用 `setOpenMobile(false)`。被否：布局状态归布局壳管，`NavMenu` 已有 `navigate` 事件即为此预留，保持组件无环境耦合。
- 宽屏下 `setOpenMobile(false)` 是无害空操作，无需断点判断。

### D2 输入框：IME 判断 + 触屏形态 Enter 换行

`onKeydown` 起始处加 `if (e.isComposing || e.keyCode === 229) return`（后者兼容部分 Android 输入法不上报 `isComposing` 的情况）。换行策略用 `useMediaQuery('(pointer: coarse)')`（@vueuse/core 已在依赖中）判定触屏形态：

- 触屏：Enter 插入换行（不 `preventDefault`），发送只走发送按钮。
- 非触屏：维持 Enter 发送 / Shift+Enter 换行。
- 输入框 `placeholder` 或辅助文案按形态给出对应提示（走 `components.aiComposer.*` 双语 key，遵循 i18n 约定）。

备选「统一 Enter 换行 + Ctrl/Cmd+Enter 发送」被否：改变全端桌面习惯，超出本变更「桌面行为不变」边界。备选「窄屏断点（max-width）判定」被否：触屏笔记本/平板的判定目标是输入能力而非屏宽，`pointer: coarse` 语义更准；`useMediaQuery` 响应式，外接键盘鼠标切换无需刷新。

### D3 窄屏工作台导航：页内折叠面板，而非第二个 Sheet

`AgentManager` 窄屏（`<md`）将 `AgentWorkspaceSidebar` 包进可折叠容器：默认展开（无会话时便于选择）；选中会话后自动收起为一条「当前群/会话名 + 展开按钮」的摘要条，点击可重新展开。宽屏 `md:grid-cols-[...]` 与侧栏内容原样保留。

- 备选「复用 Sheet 做抽屉导航」被否：引入第二层抽屉与全局侧栏抽屉手势/层级叠加，且要处理焦点与 `data-tour` 锚点在弹层内的可见性，改动面明显更大。
- 折叠状态为页面本地 `ref`，不进 store；锚点（`data-tour="agents-*"`、`data-sidebar-*`）保留在侧栏组件内部，折叠只是容器隐藏，不删除 DOM 结构契约；`page-tours` 的可选锚点缺失跳过机制已能兼容折叠态。
- E2E 实测补充：收起态摘要条会把对话卡整体下移，输入框被推出视口（bottom 831 > vh 812），因此窄屏收起态对话卡高度再扣除摘要条与网格间距（`min-h-11 + gap-4 = 3.75rem`，`max-md:h-[calc(...-3.75rem)]`），宽屏与展开态维持原公式。
- 会话切换、新建会话等所有既有事件路径不变，仅在 `selectThread*` / `selectSection` 后同步收起。实现补充：收起同时挂在 `select-thread` / `select-section` 事件上（点击当前已选中会话时 `threadId` 不变、`watch` 不触发），`watch(threadId)` 只覆盖新建会话与深链初始化；宽屏由 `useMediaQuery('(min-width: 768px)')` 兜底始终展开。

### D4 弹窗 dvh：机械替换 + 静态断言

`100vh` → `100dvh`（DialogContent、SbModal、SettingsModal 三处）。`dvh` 在 iOS Safari 15.4+ / Chrome 108+ 可用，项目无旧浏览器支持承诺；不引入 `vh` 回退叠加，避免双单位维护。单测断言类名不含 `100vh`（沿用 `SettingsModal.test.ts` 现有类名断言风格）。

### D5 触摸目标：伪元素扩展命中区

群行 `size-6` 按钮窄屏加 `max-md:py-2.5 max-md:-my-2.5 max-md:px-0.5 max-md:-mx-0.5`（padding + 负 margin：命中区高 44px、水平每侧仅 2px 与相邻按钮相接不重叠，布局占位与视觉不变）。会话行 `⋯` 按钮原为 `invisible group-hover:visible`（触屏无 hover 永远不可达），补 `max-md:visible` 窄屏常显并加 `max-md:py-3 max-md:-my-3 max-md:px-0.5 max-md:-mx-0.5`。**不用 `after:` 伪元素方案**（首版实现）：E2E 的点击可见性检查把按钮自身的 `::after` 判为遮挡物（`Element is covered by <::after>`），导致 `03-edit-tag-members` 回归；真实盒子的 padding/负 margin 扩展无此问题。

### D6 回归：扩展既有 E2E 原语，不建新框架

在 `tests/e2e/cases/00-global/` 新增窄屏用例（`cli set viewport 375 812`）：遍历核心路由断言 `document.documentElement.scrollWidth <= 375`，并覆盖「抽屉点击菜单后关闭」；`02-agents/` 补「会话选中后导航收起、输入框可见」与 IME 单测（jsdom 触发 `keydown` 带 `isComposing` 断言不发送）。E2E 结束后恢复 1280 视口，避免污染后续用例。

## Risks / Trade-offs

- [触屏形态判定误伤「触屏笔记本外接鼠标」用户：Enter 变为换行] → 发送按钮始终可见可用；`pointer: coarse` 取主指针，外接鼠标为主指针的设备不受影响。
- [`keyCode` 已废弃] → 仅作 `isComposing` 的兼容兜底，有注释说明，主路径仍是标准属性。
- [折叠导航导致页面引导锚点不可见] → 依赖既有「锚点缺失/零尺寸跳过」机制；`page-tours.test.ts` 与 `10-page-tours.sh` 必须全绿，若断言了锚点常显则同步调整测试而非恢复堆叠。
- [E2E 375px 巡检暴露既有页面溢出（非本变更引入）] → 先修复阻断性溢出再交付；超出范围的记录为后续变更，不在本变更里顺手重构。
- [折叠状态与路由深链（`/console/agents?thread=...`）交互] → 深链进入且带会话时导航默认收起，无会话时展开；以「对话区可达」为准。

## Migration Plan

纯前端行为修复，无数据迁移。按 tasks.md 顺序实施，每组改动配对应单测/E2E；任一组出问题可单独回退该组文件，不影响其他组。
