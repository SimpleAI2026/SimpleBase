# Design

## Context

引导的唯一渲染方是 `ui/src/composables/useTour.ts`（`ui/AGENTS.md`「使用引导」）：它把 `constants/consoleTour.ts` / `constants/pageTours.ts` 的步骤解析成 `data-tour` 锚点，动态 `import('driver.js')` 后调用 `driver(config).drive(0)`，并在滚动 / `ResizeObserver` 变化时调用 `driver.refresh()`。

当前实现有三个和本次问题直接相关的特性：

1. **启动即定位**：`start()` 只等锚点「存在且尺寸非零」（`resolveTarget`），拿到元素后立刻 `drive(0)`。页面外层有 `sb-fade` 路由过渡（`transform: translateY(6px)` → `0`），`ProjectScope` 会在项目切换时按 `store.id` 整体重挂载，列表页首屏还要等接口回填卡片高度。这些期间 `getBoundingClientRect()` 返回的是过渡中的坐标，而过渡结束只是移除 `transform`，**不产生 resize**，`ResizeObserver` 观察 `documentElement` 也不会触发，于是整条引导都按启动瞬间的旧坐标定位——这正是「首步位置不对、后续全部偏移」的表现。
2. **driver.js 自己会改布局**：`driver.css` 有 `:not(body):has(>.driver-active-element){overflow:hidden!important}`，切换到某个锚点时会改它父容器的溢出行为；同时它会 `scrollIntoView` 目标。两者的结果是在高亮建立之后才发生位移，driver 只在滚动 / resize 事件里重算，位移可能残留到下一步。
3. **遮罩点击默认关闭**：`buildConfig` 没有设置 `overlayClickBehavior`，driver.js 默认 `'close'`，且 `allowClose: true`，所以点遮罩即退出；页面滚动也没有被拦截。`disableActiveInteraction: true` 只挡住「点击高亮元素」，挡不住遮罩点击与滚动。

`UserMenu.vue` 的「重新查看引导」调用 `tour.replay()`，而 `replay()` 固定启动 `console` 引导，与用户当前所在页面无关。

## Goals / Non-Goals

**Goals:**

- 引导只会在锚点位置稳定后开始，并在每一步展示后再次校正，使首步与后续步骤都对准锚点。
- 引导期间页面锁定：遮罩点击不关闭、高亮元素不响应、滚动不生效；只有气泡按钮与 `Esc` 能结束。
- 手动重放按当前路由取引导内容。
- 所有修复集中在既有封装内，不引入新依赖，不改 driver.js 版本与样式分层约定。

**Non-Goals:**

- 不改引导步骤的文案与语义（`components.tour.*` 只按需微调）。
- 不为新增页面补引导，不改 driver.js 以外的渲染层。
- 不改全局引导的版本与已读记录语义（除重放入口行为外）。
- 不动后端与 API。

## Decisions

### D1 就绪判定：连续稳定采样替代「存在即启动」

`resolveTarget` 增加稳定性要求：得到可见元素后，用两次 `requestAnimationFrame` 间隔采样 `getBoundingClientRect()`，连续两次（含宽高与左上角）在 1px 内一致才视为就绪；期间若检测到 `main-view` 上仍有 `sb-fade-enter-active` / `sb-fade-leave-active`，或 `document.fonts.status !== 'loaded'`，继续等待。等待仍受现有时间窗约束（必选 `REQUIRED_WAIT_MS`、页面可选 `PAGE_OPTIONAL_WAIT_MS`），超时按不可用处理。

理由：这是对「偏移」最直接的根治——定位基准本身必须是终态坐标。备选方案是在 `transitionend` 上挂钩再启动，但过渡可能在锚点渲染前就结束（首次进入页面时内容还没出来），单一事件源不可靠；连续采样对任意来源的布局抖动都成立。

### D2 每步二次校正 + 观察祖先容器

`drive(idx)` 之后追加一次「双帧后 `refresh()`」，并在 `onHighlighted` 里把当前锚点矩形与 driver 记录的舞台位置比较，偏差超过 1px 再 `refresh()` 一次（最多两次，避免自激循环）。`startPositionTracking` 的 `ResizeObserver` 从只观察 `documentElement` 扩展为观察 **documentElement + 当前锚点本身 + 其全部祖先元素**，滚动监听保持捕获阶段，另在 `main-view` 上监听 `transitionend` 触发 `refresh()`。

理由：driver 的 `overflow:hidden` 副作用和 `scrollIntoView` 发生在高亮建立之后，只有「建立后再测一次」能消除；祖先观察覆盖「内容高度变化但 documentElement 尺寸不变」的场景（列表增删行）。备选方案是持续 `requestAnimationFrame` 轮询矩形，成本高且与 driver 的动画帧互相干扰。

### D3 锁定交互：遮罩点击改为空钩子 + 主动锁滚动

- `overlayClickBehavior` 从默认 `'close'` 改为函数钩子（`() => {}`）。driver 在 `allowClose` 为真且行为是函数时只调用钩子、不关闭，因此 `Esc` 与「关闭」按钮仍然可用。
- 引导激活期间在 `documentElement` 加 `sb-tour-active` 类：`body` 溢出隐藏，并在 `window` 上以 capture + `passive: false` 拦截 `wheel` / `touchmove`，`event.target` 位于气泡内时放行（保证气泡自身可滚动查看长文案）。停止时移除类与监听。
- 高亮元素继续使用 `disableActiveInteraction: true`（driver 会加 `pointer-events: none`）。

理由：`allowClose: false` 会连 `Esc` 和关闭按钮一起废掉，不符合「除非关闭」；用钩子只废掉「点遮罩退出」这一条路径。滚动锁用类 + 监听，而不是给每个页面容器加 `overflow-hidden`，避免和 `Sidebar`/页面自己的滚动容器打架。

### D4 重放按当前路由取内容

`useTour` 增加 `replayCurrent()`：读 `router.currentRoute.value.name`，命中 `pageTourFor(name)` 则 `start({ id, replay: true })`，否则 `start({ replay: true })`（全局）。`UserMenu.vue` 的「重新查看引导」改调它；`TourTrigger`（顶栏本页引导）保持不变。

理由：注册表已经是「路由 → 页面引导」的唯一映射，复用它不需要新状态；用 `router.currentRoute` 而不是 `useRoute()`，使该能力在组件上下文之外也可调用（测试与将来的快捷键入口）。

### D5 列表类首步锚点覆盖整张卡片

`SbListCard` 新增 `cardAttrs` 透传到 `Card` 根节点；数据管理、Key-Value、触发器、定时任务、云沙盒的「列表」步骤由 `data-tour="<id>-list"`（卡片头）改为 `data-tour="<id>-card"`（整张卡片），并将 `side` 改为 `right` / `top` 中合适的一项。数据浏览与对象存储的首步锚在工具条上，保持不动。

理由：卡片头只有一行高，`side: right` 的气泡贴着一条细带，视觉上像「没指对地方」；整卡高亮与用户对「这页是干什么的」的预期一致。这也解释了部分「第一步位置不对」的观感，与 D1/D2 的坐标修复互补。

### D6 版本号只升页面引导

`pageTours` 全部 `version: 2`，`consoleTour.version` 保持 1。

理由：页面引导的锚点与定位都变了，已看过旧版的用户需要再看一次修正后的效果；全局引导内容未变，升版会对所有用户重新弹一次，收益不足。`sb_tour_v1` 结构不变，无需迁移。

### D7 启动调度与资源加载并行

自动触发条件满足后立即调用动态 `import('driver.js')` 预取，并用 `requestIdleCallback({ timeout: 200 })` 与 150ms `setTimeout` 竞速；任一路先到时取消另一路，卸载或条件失效仍统一取消。原有的 1500ms 空闲上限会让持续有任务的页面迟迟不启动，而等待结束后才下载 driver.js 又增加一段串行延迟。

理由：锚点是否稳定已有独立判定，启动调度不必等待页面完全空闲。预取仍是动态 chunk，不进入首屏主包；150ms 只限制调度等待，不替代锚点、字体与路由过渡的就绪检查。

## Risks / Trade-offs

- [就绪判定拉长首屏等待，用户可能看不到引导] → 等待沿用现有上限（必选 2s），超时按不可用跳过，等同现状；只在稳定后才多等 2 帧（约 32ms），感知不到。
- [`sb-tour-active` 拦截 `wheel` 可能让长文案气泡无法滚动] → 放行气泡内部滚动，`popover` 内容超出时靠自身滚动查看。
- [每步二次 `refresh()` 与 driver 动画帧叠加导致抖动] → 只在偏差 >1px 时刷新，且最多两次；`animate` 保持开启但 `smoothScroll: false` 不变。
- [祖先 `ResizeObserver` 在复杂页面频繁触发] → 回调复用同一个 `refreshPosition`，driver 内部已用 `requestAnimationFrame` 合并；停止时全部断开。
- [修改首步锚点会让锚点守卫测试与 E2E 断言失效] → 同步更新 `tests/page-tours.test.ts` 的锚点清单与 `tests/e2e/cases/00-global/10-page-tours.sh` 的首步标题断言。

## Migration Plan

纯前端行为修复，无数据迁移：`sb_tour_v1` 结构不变，版本提升后按既有「低于当前版本视为未看过」规则重新提示。回滚只需回退前端代码；已写入的 v2 已读记录在回滚后会被视为「看过更高版本」而不再自动弹出，属可接受影响。

## Open Questions

（无）
