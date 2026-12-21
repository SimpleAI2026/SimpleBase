import { nextTick, ref, watch, computed, onBeforeUnmount, type WatchStopHandle } from 'vue'
import { useRoute } from 'vue-router'
import type { Config, Driver, DriveStep, PopoverDOM } from 'driver.js'
import { buttonVariants } from '@/components/ui/button'
import { t } from '@/locales'
import router from '../router'
import { useAuthStore } from '../stores/auth'
import { useSettingsStore } from '../stores/settings'
import { useTourStore } from '../stores/tour'
import { consoleTour, TOUR_ID_CONSOLE, type Tour, type TourStep } from '../constants/consoleTour'
import { pageTours, pageTourFor } from '../constants/pageTours'

/**
 * 使用引导的唯一 driver.js 调用方（ui/AGENTS.md「使用引导」）。
 * 调用架构：DefaultLayout → useTourAutoStart / usePageTourAutoStart / TourTrigger / UserMenu
 *           → useTour().start|replay|replayCurrent|stop → 动态 import('driver.js')；样式在 style.css。
 * 页面与业务组件不得直接 import 'driver.js'。
 */

/** 必选锚点最多等待渲染的时长；超时按不可用处理。 */
const REQUIRED_WAIT_MS = 2000
/**
 * 页面引导里可选锚点的等待上限：表格行 / 看板要等接口返回才渲染，不等就会被误判为缺失而跳步。
 * 全局引导的可选锚点（窄屏隐藏、未登录）不会因等待而出现，所以不等。各锚点并行等待，总时长不叠加。
 * 实际等待通常远小于上限：页面 DOM 安静超过 QUIET_MS 仍没出现就提前放弃（空列表的行锚点永远不会出现）。
 */
const PAGE_OPTIONAL_WAIT_MS = 1800
/** 锚点尚未出现时的轮询间隔；锚点已出现、等待位置稳定时改为逐帧采样。 */
const POLL_MS = 50
/** 页面 DOM 连续这么久没有新增 / 移除节点，就认为数据已渲染完毕，缺失的可选锚点不再等待。 */
const QUIET_MS = 300
/**
 * 就绪判定的最小预算：位置必须连续两次采样一致才开始定位。
 * 全局引导的可选锚点不等数据，但仍要给它这几帧，否则会被当成「已超时」直接丢掉。
 */
const STABLE_MIN_MS = 64
/** 高亮与舞台位置的容差（px）：超过它才认为 driver 的定位已经过时。 */
const POSITION_EPSILON = 1
/** 高亮外扩（driver 的 stagePadding），用于把锚点矩形换算成舞台矩形做比对。 */
const STAGE_PADDING = 6
/** 引导期间挂在 <html> 上的锁滚动标记类，样式在 style.css。 */
const SCROLL_LOCK_CLASS = 'sb-tour-lock'

interface ResolvedStep {
  step: TourStep
  el: HTMLElement
}

interface StageRect {
  x: number
  y: number
  width: number
  height: number
}

const active = ref(false)
/** 当前正在播放的引导 id（null = 未播放）。 */
const activeId = ref<string | null>(null)

let driverInstance: Driver | null = null
let runId = 0
let replayMode = false
let currentTour: Tour | null = null
let returnFocus: HTMLElement | null = null
let liveRegion: HTMLElement | null = null
let stopRouterHook: (() => void) | null = null
let stopWatchers: WatchStopHandle | null = null
let positionObserver: ResizeObserver | null = null
let observedElements = new Set<Element>()
let transitionTarget: HTMLElement | null = null
/** 本会话里用户是否主动关掉过全局引导：关过就不再连环弹页面引导。 */
let consoleDismissedThisSession = false

function findTarget(target: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`[data-tour="${target}"]`)
}

/** 零尺寸或被隐藏（窄屏 `hidden`、折叠）的锚点视为不可用，避免 driver.js 回退成居中的空气泡。 */
function isVisible(el: HTMLElement): boolean {
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return false
  const style = getComputedStyle(el)
  return style.display !== 'none' && style.visibility !== 'hidden'
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function nextFrame(): Promise<void> {
  // rAF 与 16ms 定时器竞速：任一先到即继续，jsdom / 假定时器环境下也不会卡住
  return new Promise((resolve) => {
    let settled = false
    const finish = () => {
      if (settled) return
      settled = true
      resolve()
    }
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(finish)
    setTimeout(finish, 16)
  })
}

function rectOf(el: Element): StageRect {
  const r = el.getBoundingClientRect()
  return { x: r.left, y: r.top, width: r.width, height: r.height }
}

/** 两次采样是否落在同一位置（容差 1px）：过渡中的 transform、字体重排、数据回填都会让矩形持续变化。 */
function sameRect(a: StageRect, b: StageRect): boolean {
  return (
    Math.abs(a.x - b.x) <= POSITION_EPSILON &&
    Math.abs(a.y - b.y) <= POSITION_EPSILON &&
    Math.abs(a.width - b.width) <= POSITION_EPSILON &&
    Math.abs(a.height - b.height) <= POSITION_EPSILON
  )
}

/** 路由淡入 / 淡出仍在进行：此时锚点坐标是过渡中的中间值，定位会整体偏移。 */
function layoutTransitioning(): boolean {
  return Boolean(document.querySelector('.sb-fade-enter-active, .sb-fade-leave-active'))
}

/** 字体还在加载：换字体会改变行高与卡片高度。 */
function fontsLoading(): boolean {
  const fonts = (document as Document & { fonts?: { status?: string } }).fonts
  return fonts?.status === 'loading'
}

/** driver.js 只加载一次：启动时就并行预取，不要等锚点就绪后才开始下载。 */
let driverModule: Promise<typeof import('driver.js')> | null = null
function loadDriver(): Promise<typeof import('driver.js')> {
  if (!driverModule) {
    driverModule = import('driver.js').catch((err) => {
      driverModule = null
      throw err
    })
  }
  return driverModule
}

/** 页面「安静度」：记录最近一次节点增删的时间，用来判断异步数据是否已经渲染完。 */
interface QuietTracker {
  idleFor: () => number
  dispose: () => void
}

function createQuietTracker(): QuietTracker {
  if (typeof MutationObserver === 'undefined' || !document.body) {
    // 无法观察时视为「永远不安静」，退回按上限等待，行为与优化前一致
    return { idleFor: () => 0, dispose: () => undefined }
  }
  let last = Date.now()
  const observer = new MutationObserver(() => {
    last = Date.now()
  })
  observer.observe(document.body, { childList: true, subtree: true, characterData: true })
  return { idleFor: () => Date.now() - last, dispose: () => observer.disconnect() }
}

/**
 * 位置是否已稳定：连续两帧矩形一致，且没有正在进行的路由过渡或字体加载。
 * 这是「首步定位不准、后续整体偏移」的根因——过渡结束只移除 transform，不触发 resize，
 * ResizeObserver 观察 documentElement 也收不到通知，于是整条引导都沿用启动瞬间的旧坐标。
 *
 * 速度：锚点已出现时逐帧采样（约 33ms 即可确认稳定）；锚点缺失时 50ms 轮询；
 * 可选锚点缺失且页面已安静（QUIET_MS 内无 DOM 增删）就立刻放弃，不再白等到上限。
 */
async function stableTarget(
  step: TourStep,
  id: number,
  optionalWaitMs: number,
  quiet: QuietTracker
): Promise<HTMLElement | null> {
  const startedAt = Date.now()
  const deadline = startedAt + Math.max(step.required ? REQUIRED_WAIT_MS : optionalWaitMs, STABLE_MIN_MS)
  let prev: StageRect | null = null
  let prevEl: HTMLElement | null = null
  // 用对象承载：TS 的控制流分析会把循环内赋值的局部变量收窄成 never
  const seen: { stable: HTMLElement | null } = { stable: null }
  for (;;) {
    if (id !== runId) return null
    const el = findTarget(step.target)
    const usable = Boolean(el && isVisible(el))
    if (el && usable) {
      if (prevEl === el && prev && !layoutTransitioning() && !fontsLoading() && sameRect(prev, rectOf(el))) {
        seen.stable = el
        return el
      }
      prev = rectOf(el)
      prevEl = el
    } else {
      prev = null
      prevEl = null
    }
    const now = Date.now()
    if (now >= deadline) {
      // 从未稳定过 = 锚点不可用；稳定过又动了 = 交给每步校正
      return seen.stable?.isConnected && isVisible(seen.stable) ? seen.stable : null
    }
    if (!usable && !step.required && now - startedAt > STABLE_MIN_MS && quiet.idleFor() >= QUIET_MS) {
      // 页面已渲染完毕仍没有这个可选锚点（如空列表的行操作）：不必等到上限
      return seen.stable?.isConnected && isVisible(seen.stable) ? seen.stable : null
    }
    // 锚点已出现：逐帧采样以尽快确认稳定；还没出现：低频轮询，减少无谓的布局读取
    if (usable) await nextFrame()
    else {
      await nextFrame()
      await sleep(POLL_MS)
    }
  }
}

/**
 * 单步校正：双帧后再测一次。driver.js 在建立高亮后才给祖先加 overflow:hidden 并 scrollIntoView，
 * 位移发生在这之后；位置已对齐就不再刷新，避免与 driver 自己的动画帧互相拉扯。
 */
async function settleCurrentStep(): Promise<void> {
  for (let attempt = 0; attempt < 2; attempt++) {
    await nextFrame()
    await nextFrame()
    const drv = driverInstance
    if (!drv?.getState || !drv.getActiveElement) return
    const stage = drv.getState('__activeStagePosition') as StageRect | undefined
    const el = drv.getActiveElement()
    if (!stage || !el) return
    const rect = rectOf(el)
    const aligned =
      Math.abs(rect.x - STAGE_PADDING - stage.x) <= POSITION_EPSILON &&
      Math.abs(rect.y - STAGE_PADDING - stage.y) <= POSITION_EPSILON &&
      Math.abs(rect.width + STAGE_PADDING * 2 - stage.width) <= POSITION_EPSILON &&
      Math.abs(rect.height + STAGE_PADDING * 2 - stage.height) <= POSITION_EPSILON
    if (aligned) return
    drv.refresh()
  }
}

function escapeHtml(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

/** `--tour-scrim` 是 color-mix 表达式，driver.js 把它写进 SVG fill，所以取计算值而不是 var()。 */
function scrimColor(): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue('--tour-scrim').trim()
  return v || 'rgb(0 0 0 / 50%)'
}

function splitClass(cls: string): string[] {
  return cls.split(/\s+/).filter(Boolean)
}

function ensureLiveRegion(): HTMLElement {
  if (!liveRegion) {
    liveRegion = document.createElement('div')
    liveRegion.className = 'sr-only'
    liveRegion.setAttribute('aria-live', 'polite')
    liveRegion.setAttribute('role', 'status')
    document.body.appendChild(liveRegion)
  }
  return liveRegion
}

function refreshPosition() {
  driverInstance?.refresh()
}

function stopPositionTracking() {
  window.removeEventListener('scroll', refreshPosition, true)
  positionObserver?.disconnect()
  positionObserver = null
  observedElements = new Set()
  if (transitionTarget) {
    transitionTarget.removeEventListener('transitionend', refreshPosition)
    transitionTarget = null
  }
}

function startPositionTracking() {
  window.addEventListener('scroll', refreshPosition, true)
  // 内容高度变化但 documentElement 尺寸不变（列表增删行）时只有祖先与自己会 resize
  if (typeof ResizeObserver !== 'undefined') {
    positionObserver = new ResizeObserver(refreshPosition)
    positionObserver.observe(document.documentElement)
  }
  // 路由淡入 / 淡出结束的瞬间不会触发 resize，只移除 transform，需要单独补一次定位
  transitionTarget = findTarget('main-view')
  transitionTarget?.addEventListener('transitionend', refreshPosition)
}

/** 观察当前锚点本身与其全部祖先：driver 施加 overflow 与 scrollIntoView 的影响落在这些节点上。 */
function observeHighlightedElement(el: Element | undefined) {
  if (!positionObserver) return
  const next = new Set<Element>()
  if (el) {
    next.add(el)
    for (let node = el.parentElement; node; node = node.parentElement) next.add(node)
  }
  next.add(document.documentElement)
  for (const node of observedElements) if (!next.has(node)) positionObserver.unobserve(node)
  for (const node of next) if (!observedElements.has(node)) positionObserver.observe(node)
  observedElements = next
}

function buildSteps(resolved: ResolvedStep[]): DriveStep[] {
  return resolved.map(({ step, el }) => ({
    // 重渲染后锚点可能换了节点：优先重新查询，失败退回启动时解析到的元素
    element: () => findTarget(step.target) ?? el,
    popover: {
      title: escapeHtml(t(step.titleKey)),
      description: escapeHtml(t(step.bodyKey)),
      side: step.side,
      align: step.align
    }
  }))
}

function buildConfig(tour: Tour, resolved: ResolvedStep[]): Config {
  const total = resolved.length
  return {
    steps: buildSteps(resolved),
    animate: true,
    // 平滑滚动期间 driver.js 只按滚动前坐标定位，嵌套表格滚动后可能不再刷新，气泡会与锚点错位。
    smoothScroll: false,
    allowClose: true,
    allowKeyboardControl: true,
    disableActiveInteraction: true,
    // 默认 'close' 会让「点遮罩」直接退出引导，用户以为「开启引导会卡住页面」并没有生效。
    // 用空钩子只废掉这一条路径：allowClose 仍为 true，Esc 与「关闭」按钮照常可退出。
    overlayClickBehavior: () => {},
    showProgress: true,
    showButtons: ['next', 'previous', 'close'],
    stagePadding: STAGE_PADDING,
    stageRadius: 12,
    popoverOffset: 10,
    overlayColor: scrimColor(),
    overlayOpacity: 1,
    popoverClass: 'sb-tour',
    nextBtnText: escapeHtml(t('components.tour.next')),
    prevBtnText: escapeHtml(t('components.tour.prev')),
    doneBtnText: escapeHtml(t('components.tour.done')),
    progressText: t('components.tour.progress', { current: '{{current}}', total: '{{total}}' }),
    onPopoverRender: (dom: PopoverDOM) => {
      dom.nextButton.classList.add(...splitClass(buttonVariants({ size: 'sm' })))
      dom.previousButton.classList.add(...splitClass(buttonVariants({ variant: 'outline', size: 'sm' })))
      dom.closeButton.setAttribute('aria-label', t('components.tour.close'))
    },
    onHighlighted: (el, _step, { driver }) => {
      observeHighlightedElement(el)
      const idx = driver.getActiveIndex() ?? 0
      const title = t(resolved[idx]?.step.titleKey ?? '')
      ensureLiveRegion().textContent = t('components.tour.live', { current: idx + 1, total, title })
      // driver 建立高亮后才施加 overflow / scrollIntoView，位移发生在这之后，需要再校正一次
      void settleCurrentStep()
    },
    onNextClick: (_el, _step, { driver }) => {
      if (driver.hasNextStep()) driver.moveNext()
      else finish('completed')
    },
    onDestroyStarted: () => finish('skipped'),
    onDestroyed: cleanup
  }
}

/** 关闭引导：首次观看（含跳过）写入已读；重放只在从未读过时补写。 */
function finish(mode: 'completed' | 'skipped') {
  const tour = currentTour
  const store = useTourStore()
  if (tour && (!replayMode || !store.hasSeen(tour.id, tour.version))) {
    store.markSeen(mode, tour.version, tour.id)
  }
  if (tour?.id === TOUR_ID_CONSOLE) consoleDismissedThisSession = true
  driverInstance?.destroy()
  cleanup()
}

/** 引导期间的滚动锁：滚轮 / 触摸滑动 / 翻页键不改变页面位置，气泡内部放行以便查看长文案。 */
function blockScroll(event: Event) {
  const target = event.target
  if (target instanceof Element && target.closest('.driver-popover')) return
  if (event.cancelable) event.preventDefault()
}

/** 翻页键同样会滚动页面；方向键留给 driver 的「上一步 / 下一步」，不拦。 */
const SCROLL_KEYS = new Set([' ', 'PageUp', 'PageDown', 'Home', 'End'])

function blockScrollKeys(event: KeyboardEvent) {
  if (!SCROLL_KEYS.has(event.key)) return
  const target = event.target
  if (target instanceof Element && (target.closest('.driver-popover') || target.closest('input, textarea, [contenteditable="true"]'))) return
  event.preventDefault()
}

function lockPage() {
  document.documentElement.classList.add(SCROLL_LOCK_CLASS)
  window.addEventListener('wheel', blockScroll, { capture: true, passive: false })
  window.addEventListener('touchmove', blockScroll, { capture: true, passive: false })
  window.addEventListener('keydown', blockScrollKeys, true)
}

function unlockPage() {
  document.documentElement.classList.remove(SCROLL_LOCK_CLASS)
  window.removeEventListener('wheel', blockScroll, true)
  window.removeEventListener('touchmove', blockScroll, true)
  window.removeEventListener('keydown', blockScrollKeys, true)
}

function cleanup() {
  // 幂等：onDestroyed 与 stop() 都会走到这里，只有真正处于引导中才还焦点
  if (!active.value && !driverInstance) return
  unlockPage()
  active.value = false
  activeId.value = null
  driverInstance = null
  stopRouterHook?.()
  stopRouterHook = null
  stopWatchers?.()
  stopWatchers = null
  stopPositionTracking()
  liveRegion?.remove()
  liveRegion = null
  const target = returnFocus
  returnFocus = null
  if (target?.isConnected) target.focus()
  else focusMainFallback()
}

/**
 * 原焦点元素已卸载时把焦点放回主内容区。tabindex 只在此刻临时加上、失焦即移除：
 * 常驻的 tabindex="-1" 会改变无障碍树里 combobox 等控件的排序，影响自动化测试的角色定位。
 */
function focusMainFallback() {
  const main = findTarget('main-view')
  if (!main) return
  const had = main.hasAttribute('tabindex')
  if (!had) main.setAttribute('tabindex', '-1')
  main.focus()
  if (!had) main.addEventListener('blur', () => main.removeAttribute('tabindex'), { once: true })
}

/** 语言 / 主题变化：用新文案与遮罩色重绘当前步骤。 */
function rebuild(resolved: ResolvedStep[]) {
  const drv = driverInstance
  const tour = currentTour
  if (!drv || !tour) return
  const idx = drv.getActiveIndex() ?? 0
  drv.setConfig(buildConfig(tour, resolved))
  drv.drive(idx)
}

async function start(opts: { id?: string; replay?: boolean } = {}): Promise<void> {
  stop()
  const id = ++runId
  const tour = opts.id === undefined || opts.id === TOUR_ID_CONSOLE ? consoleTour : pageTours.find((p) => p.id === opts.id)
  if (!tour) return
  replayMode = Boolean(opts.replay)
  // driver.js 与锚点解析并行：先发下载请求，别让网络/解析串在锚点等待后面
  const driverPromise = loadDriver()
  driverPromise.catch(() => undefined)
  await nextTick()

  // 并行解析：必选锚点共用同一个等待窗口，最坏情况也只等 REQUIRED_WAIT_MS
  const optionalWait = tour.id === TOUR_ID_CONSOLE ? 0 : PAGE_OPTIONAL_WAIT_MS
  const quiet = createQuietTracker()
  let found: (HTMLElement | null)[]
  try {
    found = await Promise.all(tour.steps.map((step) => stableTarget(step, id, optionalWait, quiet)))
  } finally {
    quiet.dispose()
  }
  if (id !== runId) return
  const resolved: ResolvedStep[] = []
  tour.steps.forEach((step, i) => {
    const el = found[i]
    if (el) resolved.push({ step, el })
  })
  // 没有任何可见锚点：不弹、不记已读，下次再试
  if (resolved.length === 0) return

  const { driver } = await driverPromise
  if (id !== runId) return

  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  currentTour = tour
  driverInstance = driver(buildConfig(tour, resolved))
  active.value = true
  activeId.value = tour.id
  startPositionTracking()
  lockPage()

  const settings = useSettingsStore()
  stopWatchers = watch(
    () => [settings.locale, settings.effectiveTheme],
    async () => {
      await nextTick()
      rebuild(resolved)
    }
  )
  stopRouterHook = router.afterEach((to) => {
    // 页面引导跟着页面走：路由离开目标页就结束（不写已读）；全局引导常驻元素上，只需跟随刷新
    const page = currentTour?.id === TOUR_ID_CONSOLE ? undefined : pageTours.find((p) => p.id === currentTour?.id)
    if (page && page.route !== to.name) stop()
    else driverInstance?.refresh()
  })
  driverInstance.drive(0)
}

/** 主动停止（弹窗打开 / 会话失效 / 卸载 / 离开页面）：不写已读，下次进入仍会自动提示。 */
function stop() {
  runId++
  // 直接 destroy（不触发 onDestroyStarted，因此不写已读）；库在没有高亮元素时不会回调 onDestroyed，这里兜底清理
  driverInstance?.destroy()
  cleanup()
}

/** 按当前路由重放：本页有页面引导就重放页面引导，否则重放全局引导。 */
function replayCurrent() {
  const page = pageTourFor(router.currentRoute.value.name)
  return page ? start({ id: page.id, replay: true }) : start({ replay: true })
}

export function useTour() {
  return {
    active,
    activeId,
    start,
    replay: () => start({ replay: true }),
    /** 「重新查看引导」：按用户当前所在页面决定内容。 */
    replayCurrent,
    /** 重放某条页面引导。 */
    replayPage: (id: string) => start({ id, replay: true }),
    stop
  }
}

let autoStarted = false

/**
 * 首帧之后启动（requestIdleCallback，降级 setTimeout）；返回取消函数。
 * 上限压到 200ms 并额外挂一个 150ms 兜底定时器：页面一直有任务时 rIC 会拖到 timeout 才回调，
 * 之前的 1500ms 上限正是「引导框出现很慢」的直接原因之一。锚点就绪本身有独立判定，不必等「完全空闲」。
 */
const START_DELAY_MS = 150

function scheduleIdle(fn: () => void): () => void {
  // 动态 chunk 不进首屏主包；调度等待与下载 / 解析并行，启动时通常无需再等资源。
  void loadDriver().catch(() => undefined)
  let idle: number | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let done = false
  const clearScheduled = () => {
    if (idle !== undefined) {
      if (typeof window.cancelIdleCallback === 'function') window.cancelIdleCallback(idle)
      idle = undefined
    }
    if (timer !== undefined) {
      clearTimeout(timer)
      timer = undefined
    }
  }
  const run = () => {
    if (done) return
    done = true
    clearScheduled()
    fn()
  }
  if (typeof window.requestIdleCallback === 'function') {
    idle = window.requestIdleCallback(run, { timeout: 200 })
  }
  timer = setTimeout(run, START_DELAY_MS)
  return () => {
    done = true
    clearScheduled()
  }
}

function useTourAutoStartBase(buildReady: (blocked: { readonly value: boolean }) => { readonly value: boolean }, launch: () => void, resetCancelOnReady = false) {
  const auth = useAuthStore()
  const blocked = computed(
    () => auth.loginOpen || auth.mustChangePassword || auth.passwordDialogOpen || auth.settingsOpen
  )
  const ready = buildReady(blocked)
  let cancel: (() => void) | null = null

  const runLaunch = () => {
    cancel = null
    launch()
  }

  watch(
    () => ready.value,
    (ok) => {
      if (resetCancelOnReady) {
        cancel?.()
        cancel = ok ? scheduleIdle(runLaunch) : null
      } else if (ok && !autoStarted) {
        if (!cancel) cancel = scheduleIdle(runLaunch)
      } else {
        cancel?.()
        cancel = null
      }
    },
    { immediate: true }
  )

  watch([blocked, () => auth.isAuthenticated], ([isBlocked, authed]) => {
    if (isBlocked || !authed) stop()
  })

  onBeforeUnmount(() => {
    cancel?.()
    stop()
  })
}

/** 在 DefaultLayout 里调用：满足条件时空闲后自动启动一次全局引导，弹窗 / 会话失效时立即停止。 */
export function useTourAutoStart() {
  const auth = useAuthStore()
  const route = useRoute()
  const tourStore = useTourStore()
  useTourAutoStartBase(
    (blocked) =>
      computed(
        () =>
          auth.isAuthenticated &&
          route.path.startsWith('/console') &&
          !blocked.value &&
          tourStore.shouldAutoStart(consoleTour.version)
      ),
    () => {
      if (autoStarted || !auth.isAuthenticated || !route.path.startsWith('/console') || !tourStore.shouldAutoStart(consoleTour.version)) return
      autoStarted = true
      void start({ id: TOUR_ID_CONSOLE })
    }
  )
}

/**
 * 页面引导自动触发：已登录 + 开关开 + 无弹窗 + 全局已看过 + 本会话没关过全局 + 该页未看过 + 没有引导在放。
 * 路由切换时上一条页面引导会被 stop（不写已读）。
 */
export function usePageTourAutoStart() {
  const auth = useAuthStore()
  const route = useRoute()
  const tourStore = useTourStore()
  const tour = useTour()
  const pageTour = computed(() => pageTourFor(route.name))
  useTourAutoStartBase(
    (blocked) =>
      computed(() => {
        const pt = pageTour.value
        return Boolean(
          auth.isAuthenticated &&
          tourStore.autoPage &&
          !blocked.value &&
          tourStore.hasSeen(TOUR_ID_CONSOLE, consoleTour.version) &&
          !consoleDismissedThisSession &&
          pt &&
          !tourStore.hasSeen(pt.id, pt.version) &&
          !tour.active.value
        )
      }),
    () => {
      const pt = pageTour.value
      const blocked = auth.loginOpen || auth.mustChangePassword || auth.passwordDialogOpen || auth.settingsOpen
      // ready 仍为真才启动：调度期间用户可能已离开页面 / 打开弹窗 / 看完
      if (!pt || !auth.isAuthenticated || !tourStore.autoPage || blocked || !tourStore.hasSeen(TOUR_ID_CONSOLE, consoleTour.version) || consoleDismissedThisSession || tourStore.hasSeen(pt.id, pt.version) || tour.active.value) return
      void start({ id: pt.id })
    },
    true
  )
}

/** 仅测试使用：重置模块级状态。 */
export function resetTourForTest() {
  stop()
  autoStarted = false
  consoleDismissedThisSession = false
  runId = 0
  replayMode = false
}
