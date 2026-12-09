import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia, type Pinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { consoleTourSteps, TOUR_VERSION } from '@/constants/consoleTour'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

interface FakeConfig {
  steps: { element: () => Element; popover: { title: string; description: string; side: string; align: string } }[]
  popoverClass: string
  overlayColor: string
  smoothScroll: boolean
  nextBtnText: string
  progressText: string
  disableActiveInteraction: boolean
  overlayClickBehavior: unknown
  onPopoverRender: (dom: unknown) => void
  onHighlighted: (el: unknown, step: unknown, opts: { driver: unknown }) => void
  onNextClick: (el: unknown, step: unknown, opts: { driver: unknown }) => void
  onDestroyStarted: () => void
  onDestroyed: () => void
}

const hoisted = vi.hoisted(() => {
  const state = {
    config: null as unknown,
    created: 0,
    index: 0,
    hasNext: true,
    /** 舞台坐标：null 表示模拟「driver 还没记录舞台位置」 */
    stage: null as { x: number; y: number; width: number; height: number } | null,
    activeElement: null as Element | null
  }
  const fake = {
    drive: vi.fn((i = 0) => {
      state.index = i
    }),
    destroy: vi.fn(() => {
      ;(state.config as { onDestroyed?: () => void } | null)?.onDestroyed?.()
    }),
    refresh: vi.fn(),
    setConfig: vi.fn((cfg: unknown) => {
      state.config = cfg
    }),
    moveNext: vi.fn(),
    getActiveIndex: vi.fn(() => state.index),
    getState: vi.fn((key?: string) => (key === '__activeStagePosition' ? state.stage : undefined)),
    getActiveElement: vi.fn(() => state.activeElement ?? undefined),
    hasNextStep: vi.fn(() => state.hasNext)
  }
  return { state, fake }
})

vi.mock('driver.js', () => ({
  driver: (cfg: unknown) => {
    hoisted.state.config = cfg
    hoisted.state.created += 1
    return hoisted.fake
  }
}))

import { resetTourForTest, useTour, useTourAutoStart } from '@/composables/useTour'
import { pageTours } from '@/constants/pageTours'
import { useAuthStore } from '@/stores/auth'
import { useSettingsStore } from '@/stores/settings'
import { TOUR_STORAGE_KEY, useTourStore } from '@/stores/tour'
import { setI18nLocale } from '@/locales'

const { state, fake } = hoisted

function cfg(): FakeConfig {
  return state.config as FakeConfig
}

function addAnchors(ids: string[], attrs: Record<string, string> = {}) {
  for (const id of ids) {
    const el = document.createElement('div')
    el.setAttribute('data-tour', id)
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v)
    document.body.appendChild(el)
  }
}

const ALL = consoleTourSteps.map((s) => s.target)

function loginUser(pinia: Pinia) {
  useAuthStore(pinia).applyTokens({
    accessToken: 'a',
    refreshToken: 'r',
    user: { id: 'u1', username: 'root', role: 'superadminl1', displayName: 'root', email: '', status: 'active', mustChangePassword: false }
  })
}

describe('useTour', () => {
  let pinia: Pinia

  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''
    document.documentElement.style.removeProperty('--tour-scrim')
    pinia = createPinia()
    setActivePinia(pinia)
    resetTourForTest()
    state.config = null
    state.created = 0
    state.index = 0
    state.hasNext = true
    state.stage = null
    state.activeElement = null
    fake.drive.mockClear()
    fake.destroy.mockClear()
    fake.refresh.mockClear()
    fake.setConfig.mockClear()
    fake.moveNext.mockClear()
    // jsdom 的 getBoundingClientRect 恒为 0：给带 data-tour 的元素一个非零尺寸，data-zero 的保持 0
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const zero = this.hasAttribute('data-zero')
      const size = zero ? 0 : 20
      return { x: 0, y: 0, top: 0, left: 0, right: size, bottom: size, width: size, height: size, toJSON: () => ({}) } as DOMRect
    })
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    setI18nLocale('zh-CN')
    resetTourForTest()
  })

  it('所有锚点可见时按常量顺序生成 6 步，文案与配置符合约定', async () => {
    addAnchors(ALL)
    const tour = useTour()
    await tour.start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledWith(0))

    const c = cfg()
    expect(c.steps).toHaveLength(6)
    expect(c.popoverClass).toBe('sb-tour')
    expect(c.smoothScroll).toBe(false)
    expect(c.disableActiveInteraction).toBe(true)
    expect(c.nextBtnText).toBe('下一步')
    expect(c.progressText).toBe('第 {{current}} / {{total}} 步')
    expect(c.steps[0].popover.title).toBe('功能导航')
    expect(c.steps[0].popover.side).toBe('right')
    expect(c.steps[0].element()).toBe(document.querySelector('[data-tour="sidebar-nav"]'))
    expect(tour.active.value).toBe(true)
  })

  it('可选锚点缺失、零尺寸或被隐藏时被过滤，进度只统计可见步骤', async () => {
    addAnchors(['sidebar-nav', 'main-view'])
    addAnchors(['project-switcher'], { 'data-zero': '1' })
    addAnchors(['header-tools'], { style: 'display:none' })
    addAnchors(['docs-link'], { style: 'visibility:hidden' })
    // user-menu 完全不存在
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    expect(cfg().steps.map((s) => s.popover.title)).toEqual(['功能导航', '工作区'])
  })

  it('必选锚点超时未出现时跳过；没有任何可见步骤时不启动也不记录已读', async () => {
    vi.useFakeTimers()
    const p = useTour().start()
    await vi.advanceTimersByTimeAsync(2500)
    await p
    expect(state.created).toBe(0)
    expect(fake.drive).not.toHaveBeenCalled()
    expect(useTourStore(pinia).shouldAutoStart(TOUR_VERSION)).toBe(true)
    expect(localStorage.getItem(TOUR_STORAGE_KEY)).toBeNull()
  })

  it('必选锚点在等待期内出现则正常纳入', async () => {
    vi.useFakeTimers()
    const p = useTour().start()
    await vi.advanceTimersByTimeAsync(300)
    addAnchors(['sidebar-nav', 'main-view'])
    await vi.advanceTimersByTimeAsync(3000)
    await p
    expect(cfg().steps).toHaveLength(2)
  })

  it('页面引导的可选锚点会等待接口数据渲染；全局引导的可选锚点不等', async () => {
    vi.useFakeTimers()
    addAnchors(['databases-card'])
    const p = useTour().start({ id: 'databases' })
    await vi.advanceTimersByTimeAsync(200)
    addAnchors(['databases-create', 'databases-row-actions']) // 模拟列表数据在静默提前结束前晚到
    await vi.advanceTimersByTimeAsync(3000)
    await p
    expect(cfg().steps).toHaveLength(3)
    useTour().stop()
    state.config = null

    // 全局引导：可选锚点（project-switcher 等）此刻不存在，不应被等待出现
    addAnchors(['sidebar-nav', 'main-view'])
    const q = useTour().start()
    await vi.advanceTimersByTimeAsync(100)
    await q
    expect(cfg().steps).toHaveLength(2)
  })

  it('页面引导的可选锚点超时仍缺失（如空列表）则跳过，必选步骤照常播放', async () => {
    vi.useFakeTimers()
    addAnchors(['databases-card'])
    const p = useTour().start({ id: 'databases' })
    await vi.advanceTimersByTimeAsync(2600)
    await p
    expect(cfg().steps).toHaveLength(1)
  })

  it('等待锚点期间再次 start / stop 会放弃旧的一次', async () => {
    vi.useFakeTimers()
    const p = useTour().start()
    await vi.advanceTimersByTimeAsync(100)
    useTour().stop()
    await vi.advanceTimersByTimeAsync(3000)
    await p
    expect(state.created).toBe(0)
  })

  it('最后一步点「完成」写入 completed；中途关闭写入 skipped', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())

    // 非最后一步：moveNext
    cfg().onNextClick(undefined, {}, { driver: fake })
    expect(fake.moveNext).toHaveBeenCalledTimes(1)
    expect(useTourStore(pinia).console).toBeNull()

    // 最后一步：完成
    state.hasNext = false
    cfg().onNextClick(undefined, {}, { driver: fake })
    expect(useTourStore(pinia).console?.mode).toBe('completed')
    expect(useTourStore(pinia).console?.version).toBe(TOUR_VERSION)
    expect(useTour().active.value).toBe(false)

    localStorage.clear()
    useTourStore(pinia).reset()
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(2))
    cfg().onDestroyStarted()
    expect(useTourStore(pinia).console?.mode).toBe('skipped')
    expect(JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? '{}').console.mode).toBe('skipped')
  })

  it('重放不改写已有已读记录，但从未读过时补写', async () => {
    addAnchors(ALL)
    const store = useTourStore(pinia)
    store.markSeen('completed', TOUR_VERSION)
    const seenAt = store.console!.seenAt
    await useTour().replay()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    cfg().onDestroyStarted()
    expect(store.console?.mode).toBe('completed')
    expect(store.console?.seenAt).toBe(seenAt)

    store.reset()
    await useTour().replay()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(2))
    cfg().onDestroyStarted()
    expect(store.console?.mode).toBe('skipped')
  })

  it('stop 只销毁，不写已读', async () => {
    addAnchors(ALL)
    const tour = useTour()
    await tour.start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    tour.stop()
    expect(fake.destroy).toHaveBeenCalled()
    expect(tour.active.value).toBe(false)
    expect(useTourStore(pinia).console).toBeNull()
  })

  it('driver 未回调 onDestroyed 时关闭引导也会清理 active 状态', async () => {
    addAnchors(ALL)
    const tour = useTour()
    await tour.start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    fake.destroy.mockImplementationOnce(() => undefined)
    cfg().onDestroyStarted()
    expect(tour.active.value).toBe(false)
    expect(tour.activeId.value).toBeNull()
    expect(useTourStore(pinia).console?.mode).toBe('skipped')
  })

  it('重复 start 会先销毁旧实例', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(state.created).toBe(1))
    await useTour().start()
    await vi.waitFor(() => expect(state.created).toBe(2))
    expect(fake.destroy).toHaveBeenCalled()
  })

  it('气泡按钮追加 buttonVariants class，关闭按钮带无障碍标签', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    const dom = {
      nextButton: document.createElement('button'),
      previousButton: document.createElement('button'),
      closeButton: document.createElement('button')
    }
    cfg().onPopoverRender(dom)
    expect(dom.nextButton.className).toContain('bg-primary')
    expect(dom.previousButton.className).toContain('border')
    expect(dom.previousButton.className).not.toContain('bg-primary')
    expect(dom.closeButton.getAttribute('aria-label')).toBe('关闭引导')
  })

  it('每步高亮后播报进度，结束后移除播报节点', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    state.index = 1
    cfg().onHighlighted(undefined, {}, { driver: fake })
    const live = document.querySelector('[aria-live="polite"]')
    expect(live?.textContent).toBe('第 2 步，共 6 步：先选项目')
    cfg().onHighlighted(undefined, {}, { driver: fake })
    expect(document.querySelectorAll('[aria-live="polite"]')).toHaveLength(1)
    useTour().stop()
    expect(document.querySelector('[aria-live="polite"]')).toBeNull()
  })

  it('关闭后焦点回到原元素；原元素已卸载时回到主内容区', async () => {
    addAnchors(['sidebar-nav'])
    const main = document.createElement('div')
    main.setAttribute('data-tour', 'main-view')
    document.body.appendChild(main)
    const trigger = document.createElement('button')
    document.body.appendChild(trigger)
    trigger.focus()

    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    useTour().stop()
    expect(document.activeElement).toBe(trigger)

    trigger.focus()
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(2))
    trigger.remove()
    useTour().stop()
    // 兜底时临时加 tabindex 才能聚焦，失焦后移除（常驻 tabindex 会影响自动化定位）
    expect(document.activeElement).toBe(main)
    expect(main.getAttribute('tabindex')).toBe('-1')
    main.blur()
    expect(main.hasAttribute('tabindex')).toBe(false)
  })

  it('主内容区本身已有 tabindex 时兜底聚焦不改动它', async () => {
    addAnchors(['sidebar-nav'])
    const main = document.createElement('div')
    main.setAttribute('data-tour', 'main-view')
    main.tabIndex = 0
    document.body.appendChild(main)
    const trigger = document.createElement('button')
    document.body.appendChild(trigger)
    trigger.focus()
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    trigger.remove()
    useTour().stop()
    expect(document.activeElement).toBe(main)
    main.blur()
    expect(main.getAttribute('tabindex')).toBe('0')
  })

  it('遮罩色取自 --tour-scrim 计算值，缺失时回退', async () => {
    addAnchors(ALL)
    document.documentElement.style.setProperty('--tour-scrim', 'rgb(1 2 3 / 40%)')
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    expect(cfg().overlayColor).toBe('rgb(1 2 3 / 40%)')

    document.documentElement.style.removeProperty('--tour-scrim')
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(2))
    expect(cfg().overlayColor).toBe('rgb(0 0 0 / 50%)')
  })

  it('引导中切换语言或主题，用新配置重绘当前步骤', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    state.index = 2
    useSettingsStore(pinia).setLocale('en-US')
    await vi.waitFor(() => expect(fake.setConfig).toHaveBeenCalled())
    expect(cfg().nextBtnText).toBe('Next')
    expect(cfg().steps[0].popover.title).toBe('Navigation')
    expect(fake.drive).toHaveBeenLastCalledWith(2)

    fake.setConfig.mockClear()
    useSettingsStore(pinia).setTheme('dark')
    await vi.waitFor(() => expect(fake.setConfig).toHaveBeenCalled())
    useTour().stop()
  })

  it('文案里的 HTML 会被转义（driver.js 以 innerHTML 渲染）', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    for (const s of cfg().steps) {
      expect(s.popover.title).not.toMatch(/[<>]/)
      expect(s.popover.description).not.toMatch(/[<>]/)
    }
  })

  it('路由切换时刷新高亮位置，stop 后不再刷新', async () => {
    addAnchors(ALL)
    const { default: appRouter } = await import('@/router')
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    await appRouter.push('/console/dashboard').catch(() => undefined)
    expect(fake.refresh).toHaveBeenCalled()
    useTour().stop()
    fake.refresh.mockClear()
    await appRouter.push('/console/databases').catch(() => undefined)
    expect(fake.refresh).not.toHaveBeenCalled()
  })

  it('嵌套滚动与锚点尺寸变化会刷新定位，停止后释放监听和观察者', async () => {
    let resizeCallback: (() => void) | undefined
    const observe = vi.fn()
    const unobserve = vi.fn()
    const disconnect = vi.fn()
    class FakeResizeObserver {
      constructor(callback: () => void) {
        resizeCallback = callback
      }
      observe = observe
      unobserve = unobserve
      disconnect = disconnect
    }
    vi.stubGlobal('ResizeObserver', FakeResizeObserver)
    addAnchors(ALL)
    const tour = useTour()
    await tour.start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    const target = document.querySelector('[data-tour="sidebar-nav"]')!
    cfg().onHighlighted(target, {}, { driver: fake })
    expect(observe).toHaveBeenCalledWith(document.documentElement)
    expect(observe).toHaveBeenCalledWith(target)

    const scroller = document.createElement('div')
    document.body.appendChild(scroller)
    scroller.dispatchEvent(new Event('scroll'))
    expect(fake.refresh).toHaveBeenCalledTimes(1)
    resizeCallback?.()
    expect(fake.refresh).toHaveBeenCalledTimes(2)

    tour.stop()
    expect(disconnect).toHaveBeenCalledTimes(1)
    fake.refresh.mockClear()
    scroller.dispatchEvent(new Event('scroll'))
    resizeCallback?.()
    expect(fake.refresh).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  it('点击遮罩不关闭引导也不推进步骤，Esc 与关闭按钮仍可退出', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())

    const behavior = cfg().overlayClickBehavior
    expect(typeof behavior).toBe('function')
    ;(behavior as () => void)()
    expect(fake.destroy).not.toHaveBeenCalled()
    expect(fake.moveNext).not.toHaveBeenCalled()
    expect(useTour().active.value).toBe(true)

    cfg().onDestroyStarted()
    expect(useTour().active.value).toBe(false)
  })

  it('引导期间锁滚动：滚轮被拦截、气泡内放行，结束后解锁', async () => {
    addAnchors(ALL)
    const tour = useTour()
    await tour.start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    expect(document.documentElement.classList.contains('sb-tour-lock')).toBe(true)

    const outside = new Event('wheel', { cancelable: true })
    document.body.dispatchEvent(outside)
    expect(outside.defaultPrevented).toBe(true)

    const popover = document.createElement('div')
    popover.className = 'driver-popover'
    document.body.appendChild(popover)
    const inside = new Event('wheel', { cancelable: true })
    popover.dispatchEvent(inside)
    expect(inside.defaultPrevented).toBe(false)

    const touch = new Event('touchmove', { cancelable: true })
    document.body.dispatchEvent(touch)
    expect(touch.defaultPrevented).toBe(true)

    tour.stop()
    expect(document.documentElement.classList.contains('sb-tour-lock')).toBe(false)
    const after = new Event('wheel', { cancelable: true })
    document.body.dispatchEvent(after)
    expect(after.defaultPrevented).toBe(false)
  })

  it('路由淡入过渡期间不启动，过渡结束后才定位', async () => {
    vi.useFakeTimers()
    addAnchors(ALL)
    const fading = document.createElement('div')
    fading.className = 'sb-fade-enter-active'
    document.body.appendChild(fading)

    const p = useTour().start()
    await vi.advanceTimersByTimeAsync(400)
    expect(fake.drive).not.toHaveBeenCalled()

    fading.remove()
    await vi.advanceTimersByTimeAsync(400)
    await p
    expect(fake.drive).toHaveBeenCalledTimes(1)
  })

  it('每步高亮后按舞台偏差补一次定位刷新', async () => {
    addAnchors(ALL)
    await useTour().start()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalled())
    const target = document.querySelector('[data-tour="sidebar-nav"]')!
    state.activeElement = target

    // 舞台记录与锚点（20×20，stagePadding 6）一致：不刷新
    state.stage = { x: 0 - 6, y: 0 - 6, width: 32, height: 32 }
    fake.refresh.mockClear()
    cfg().onHighlighted(target, {}, { driver: fake })
    await vi.waitFor(() => expect(fake.getState).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 80))
    expect(fake.refresh).not.toHaveBeenCalled()

    // 舞台仍是旧坐标：补一次刷新
    state.stage = { x: 100, y: 100, width: 32, height: 32 }
    cfg().onHighlighted(target, {}, { driver: fake })
    await vi.waitFor(() => expect(fake.refresh).toHaveBeenCalled())
    state.activeElement = null
    useTour().stop()
  })

  it('replayCurrent 按当前路由选页面引导，无页面引导时回落到全局引导', async () => {
    const { default: appRouter } = await import('@/router')
    const dbTargets = pageTours.find((p) => p.id === 'databases')!.steps.map((s) => s.target)
    addAnchors([...ALL, ...dbTargets])
    const tour = useTour()

    await appRouter.push('/console/databases').catch(() => undefined)
    await tour.replayCurrent()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(tour.activeId.value).toBe('databases')
    tour.stop()

    await appRouter.push('/console/dashboard').catch(() => undefined)
    await tour.replayCurrent()
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(2))
    expect(tour.activeId.value).toBe('console')
    tour.stop()
  })
})

describe('useTourAutoStart', () => {
  let pinia: Pinia

  function mountHost(path: string) {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: { template: '<div />' } },
        { path: '/console', component: { template: '<div />' } }
      ]
    })
    void router.push(path)
    return router.isReady().then(() => {
      const Host = defineComponent({
        setup() {
          useTourAutoStart()
          return () => h('div')
        }
      })
      return mount(Host, { global: { plugins: [pinia, router] } })
    })
  }

  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''
    pinia = createPinia()
    setActivePinia(pinia)
    resetTourForTest()
    state.config = null
    state.created = 0
    fake.drive.mockClear()
    fake.destroy.mockClear()
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(
      () => ({ x: 0, y: 0, top: 0, left: 0, right: 20, bottom: 20, width: 20, height: 20, toJSON: () => ({}) }) as DOMRect
    )
    // jsdom 没有 requestIdleCallback：走 setTimeout 150ms 降级路径
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    resetTourForTest()
  })

  it('已登录、在控制台且未看过时，空闲后自动启动一次', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const w = await mountHost('/console')
    expect(fake.drive).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(400)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    w.unmount()
  })

  it('空闲回调可用时优先使用 requestIdleCallback，卸载时取消', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const ric = vi.fn((cb: () => void) => {
      setTimeout(cb, 10)
      return 7
    })
    const cic = vi.fn()
    Object.assign(window, { requestIdleCallback: ric, cancelIdleCallback: cic })
    const w = await mountHost('/console')
    expect(ric).toHaveBeenCalled()
    w.unmount()
    expect(cic).toHaveBeenCalledWith(7)
    delete (window as unknown as Record<string, unknown>).requestIdleCallback
    delete (window as unknown as Record<string, unknown>).cancelIdleCallback
  })

  it('空闲回调先到时立即启动，不额外等 150ms', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const ric = vi.fn((cb: () => void) => {
      setTimeout(cb, 10)
      return 8
    })
    Object.assign(window, { requestIdleCallback: ric, cancelIdleCallback: vi.fn() })
    const w = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(40)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    await vi.advanceTimersByTimeAsync(200)
    expect(fake.drive).toHaveBeenCalledTimes(1)
    w.unmount()
    delete (window as unknown as Record<string, unknown>).requestIdleCallback
    delete (window as unknown as Record<string, unknown>).cancelIdleCallback
  })

  it('页面持续忙碌时 150ms 兜底启动，并取消冗余空闲回调', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const ric = vi.fn(() => 11)
    const cic = vi.fn()
    Object.assign(window, { requestIdleCallback: ric, cancelIdleCallback: cic })
    const w = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(149)
    expect(state.created).toBe(0)
    await vi.advanceTimersByTimeAsync(50)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(ric).toHaveBeenCalledWith(expect.any(Function), { timeout: 200 })
    expect(cic).toHaveBeenCalledWith(11)
    w.unmount()
    delete (window as unknown as Record<string, unknown>).requestIdleCallback
    delete (window as unknown as Record<string, unknown>).cancelIdleCallback
  })

  it('未登录、非控制台路由、已看过当前版本时不启动', async () => {
    addAnchors(ALL)
    const w1 = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(500)
    expect(fake.drive).not.toHaveBeenCalled()
    w1.unmount()

    loginUser(pinia)
    const w2 = await mountHost('/')
    await vi.advanceTimersByTimeAsync(500)
    expect(fake.drive).not.toHaveBeenCalled()
    w2.unmount()

    useTourStore(pinia).markSeen('completed', TOUR_VERSION)
    const w3 = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(500)
    expect(fake.drive).not.toHaveBeenCalled()
    w3.unmount()
  })

  it('登录弹窗、改密或设置弹窗打开时不启动，关闭后再启动', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const auth = useAuthStore(pinia)
    auth.openSettings()
    const w = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(500)
    expect(fake.drive).not.toHaveBeenCalled()
    auth.closeSettings()
    await vi.advanceTimersByTimeAsync(500)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    w.unmount()
  })

  it('引导中弹出登录框或会话失效会立即停止且不写已读', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const w = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(500)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))

    useAuthStore(pinia).markUnauthorized()
    await flushPromises()
    expect(fake.destroy).toHaveBeenCalled()
    expect(useTourStore(pinia).console).toBeNull()
    w.unmount()
  })

  it('卸载布局时停止引导', async () => {
    addAnchors(ALL)
    loginUser(pinia)
    const w = await mountHost('/console')
    await vi.advanceTimersByTimeAsync(500)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    w.unmount()
    expect(fake.destroy).toHaveBeenCalled()
  })
})
