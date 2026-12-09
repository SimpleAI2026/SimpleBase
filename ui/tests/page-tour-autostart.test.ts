import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia, type Pinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import { TooltipProvider } from '@/components/ui/tooltip'
import { consoleTour } from '@/constants/consoleTour'
import { pageTours } from '@/constants/pageTours'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

const hoisted = vi.hoisted(() => {
  const state = { config: null as unknown, created: 0, index: 0 }
  const fake = {
    drive: vi.fn((i = 0) => {
      state.index = i
    }),
    destroy: vi.fn(() => {
      ;(state.config as { onDestroyed?: () => void } | null)?.onDestroyed?.()
    }),
    refresh: vi.fn(),
    setConfig: vi.fn(),
    moveNext: vi.fn(),
    getActiveIndex: vi.fn(() => state.index),
    hasNextStep: vi.fn(() => true)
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

import { resetTourForTest, useTour, usePageTourAutoStart, useTourAutoStart } from '@/composables/useTour'
import TourTrigger from '@/components/TourTrigger.vue'
import { useAuthStore } from '@/stores/auth'
import { useTourStore } from '@/stores/tour'

const { state, fake } = hoisted

interface TourCfg {
  steps: { popover: { title: string } }[]
  onDestroyStarted: () => void
}
const cfg = () => state.config as TourCfg

function addAnchors(ids: string[]) {
  for (const id of ids) {
    const el = document.createElement('div')
    el.setAttribute('data-tour', id)
    document.body.appendChild(el)
  }
}
const DB_ANCHORS = pageTours.find((p) => p.id === 'databases')!.steps.map((s) => s.target)
const FN_ANCHORS = pageTours.find((p) => p.id === 'gofunctions')!.steps.map((s) => s.target)
/** 页面引导当前版本：改步骤会升版本，用例按注册表取，避免硬编码失效。 */
const PAGE_VERSION = pageTours.find((p) => p.id === 'databases')!.version

function loginUser(pinia: Pinia) {
  useAuthStore(pinia).applyTokens({
    accessToken: 'a',
    refreshToken: 'r',
    user: { id: 'u1', username: 'root', role: 'superadminl1', displayName: 'root', email: '', status: 'active', mustChangePassword: false }
  })
}

describe('页面引导自动触发与手动入口', () => {
  let pinia: Pinia
  let router: Router

  async function mountHost(path: string) {
    router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/console/databases', name: 'databases', component: { template: '<div />' } },
        { path: '/console/gofunctions', name: 'gofunctions', component: { template: '<div />' } },
        { path: '/console/dashboard', name: 'dashboard', component: { template: '<div />' } }
      ]
    })
    void router.push(path)
    await router.isReady()
    const Host = defineComponent({
      setup() {
        usePageTourAutoStart()
        return () => h(TooltipProvider, null, { default: () => [h(TourTrigger)] })
      }
    })
    return mount(Host, { global: { plugins: [pinia, router] } })
  }

  /** 全局引导已看过（completed）。 */
  function seenConsole(mode: 'completed' | 'skipped' = 'completed') {
    useTourStore(pinia).markSeen(mode, consoleTour.version)
  }

  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''
    pinia = createPinia()
    setActivePinia(pinia)
    resetTourForTest()
    state.config = null
    state.created = 0
    state.index = 0
    for (const f of Object.values(fake)) f.mockClear()
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(
      () => ({ x: 0, y: 0, top: 0, left: 0, right: 20, bottom: 20, width: 20, height: 20, toJSON: () => ({}) }) as DOMRect
    )
    addAnchors([...DB_ANCHORS, ...FN_ANCHORS])
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    resetTourForTest()
  })

  it('全局已看过、该页未看过时自动播放，写入该页已读且不影响全局记录', async () => {
    loginUser(pinia)
    seenConsole()
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(500)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(cfg().steps[0].popover.title).toBe('数据库列表')
    expect(useTour().activeId.value).toBe('databases')

    const consoleSeenAt = useTourStore(pinia).console!.seenAt
    cfg().onDestroyStarted()
    const store = useTourStore(pinia)
    expect(store.hasSeen('databases', PAGE_VERSION)).toBe(true)
    expect(store.pages.databases.mode).toBe('skipped')
    expect(store.console!.seenAt).toBe(consoleSeenAt)
    w.unmount()
  })

  it('同一页面已看过后不再自动播放', async () => {
    loginUser(pinia)
    seenConsole()
    useTourStore(pinia).markSeen('completed', PAGE_VERSION, 'databases')
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()
    w.unmount()
  })

  it('页面引导改版（version 提升）后对看过旧版的用户重新播放', async () => {
    loginUser(pinia)
    seenConsole()
    useTourStore(pinia).markSeen('completed', 0, 'databases')
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    w.unmount()
  })

  it.each([
    ['未登录', () => undefined],
    ['全局引导还没看过', () => loginUser(pinia)],
    ['总开关关闭', () => { loginUser(pinia); seenConsole(); useTourStore(pinia).setAutoPage(false) }],
    ['设置弹窗打开', () => { loginUser(pinia); seenConsole(); useAuthStore(pinia).openSettings() }]
  ])('%s时不自动播放', async (_name, arrange) => {
    arrange()
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()
    w.unmount()
  })

  it('没有页面引导的路由不播放，顶栏入口也不渲染', async () => {
    loginUser(pinia)
    seenConsole()
    const w = await mountHost('/console/dashboard')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()
    expect(w.find('button[aria-label="本页引导"]').exists()).toBe(false)
    w.unmount()
  })

  it('本会话里关掉过全局引导后不再自动弹页面引导', async () => {
    loginUser(pinia)
    // 本会话内真实走一遍全局引导并关闭
    addAnchors(['sidebar-nav', 'main-view'])
    const consoleHost = defineComponent({
      setup() {
        useTourAutoStart()
        return () => h('div')
      }
    })
    const r = createRouter({ history: createMemoryHistory(), routes: [{ path: '/console', component: { template: '<div />' } }] })
    await r.push('/console')
    await r.isReady()
    const g = mount(consoleHost, { global: { plugins: [pinia, r] } })
    await vi.advanceTimersByTimeAsync(600)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    cfg().onDestroyStarted() // 用户关闭
    g.unmount()
    fake.drive.mockClear()

    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(800)
    expect(fake.drive).not.toHaveBeenCalled()
    w.unmount()
  })

  it('已有引导在播放时不启动页面引导', async () => {
    loginUser(pinia)
    seenConsole()
    addAnchors(['sidebar-nav', 'main-view'])
    // 就绪判定要等位置连续稳定，假定时器下需显式推进
    const playing = useTour().start()
    await vi.advanceTimersByTimeAsync(300)
    await playing
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).toHaveBeenCalledTimes(1)
    w.unmount()
  })

  it('页面引导播放中离开该页面会停止且不写已读', async () => {
    loginUser(pinia)
    seenConsole()
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    const { default: appRouter } = await import('@/router')
    await appRouter.push('/console/dashboard').catch(() => undefined)
    expect(fake.destroy).toHaveBeenCalled()
    expect(useTour().active.value).toBe(false)
    expect(useTourStore(pinia).hasSeen('databases', PAGE_VERSION)).toBe(false)
    w.unmount()
  })

  it('顶栏入口：重放本页引导，不受已读与总开关限制，且不改已读记录', async () => {
    loginUser(pinia)
    seenConsole()
    const store = useTourStore(pinia)
    store.markSeen('completed', PAGE_VERSION, 'databases')
    store.setAutoPage(false)
    const seenAt = store.pages.databases.seenAt
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()

    const btn = w.get('button[aria-label="本页引导"]')
    expect(btn.attributes('disabled')).toBeUndefined()
    await btn.trigger('click')
    await vi.advanceTimersByTimeAsync(300)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(cfg().steps[0].popover.title).toBe('数据库列表')
    await flushPromises()
    expect(w.get('button[aria-label="本页引导"]').attributes('disabled')).toBeDefined()

    cfg().onDestroyStarted()
    expect(store.pages.databases.seenAt).toBe(seenAt)
    w.unmount()
  })

  it('重新打开总开关会清空页面已读并重播当前页，全局记录不变', async () => {
    loginUser(pinia)
    seenConsole()
    const store = useTourStore(pinia)
    store.markSeen('skipped', PAGE_VERSION, 'databases')
    store.markSeen('completed', PAGE_VERSION, 'gofunctions')
    const consoleSeenAt = store.console!.seenAt
    store.setAutoPage(false)
    const w = await mountHost('/console/databases')
    store.setAutoPage(true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(600)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(useTour().activeId.value).toBe('databases')
    expect(store.pages).toEqual({})
    expect(store.console!.seenAt).toBe(consoleSeenAt)
    w.unmount()
  })

  it('切换到另一个未看过的页面时自动播放新页面的引导', async () => {
    loginUser(pinia)
    seenConsole()
    useTourStore(pinia).markSeen('completed', PAGE_VERSION, 'databases')
    const w = await mountHost('/console/databases')
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()
    await router.push('/console/gofunctions')
    await flushPromises()
    await vi.advanceTimersByTimeAsync(600)
    await vi.waitFor(() => expect(fake.drive).toHaveBeenCalledTimes(1))
    expect(useTour().activeId.value).toBe('gofunctions')
    w.unmount()
  })

  it('弹窗在调度期间打开会取消待启动的页面引导', async () => {
    loginUser(pinia)
    seenConsole()
    const w = await mountHost('/console/databases')
    useAuthStore(pinia).openSettings()
    await vi.advanceTimersByTimeAsync(600)
    expect(fake.drive).not.toHaveBeenCalled()
    w.unmount()
  })

  it('空闲回调可用时使用 requestIdleCallback，卸载时取消', async () => {
    loginUser(pinia)
    seenConsole()
    const ric = vi.fn((cb: () => void) => {
      setTimeout(cb, 10)
      return 9
    })
    const cic = vi.fn()
    Object.assign(window, { requestIdleCallback: ric, cancelIdleCallback: cic })
    const w = await mountHost('/console/databases')
    expect(ric).toHaveBeenCalled()
    w.unmount()
    expect(cic).toHaveBeenCalledWith(9)
    delete (window as unknown as Record<string, unknown>).requestIdleCallback
    delete (window as unknown as Record<string, unknown>).cancelIdleCallback
  })
})
