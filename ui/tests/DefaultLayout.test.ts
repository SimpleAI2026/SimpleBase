import { flushPromises } from '@vue/test-utils'
import type { VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { defaultRoutes, mountWithApp } from '@/test/helpers'
import { clearTokens, setTokens } from '@/services/http'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return {
    api: m.api,
  }
})

vi.mock('@/components/NavMenu.vue', async () => {
  // 桩组件位于真实 SidebarProvider 之下，暴露注入的上下文供用例观察抽屉状态
  const { useSidebar } = await import('@/components/ui/sidebar/utils')
  return {
    default: {
      template: '<nav class="nav-stub">menu</nav>',
      setup: () => ({ sidebarCtx: useSidebar() })
    }
  }
})
vi.mock('@/components/SettingsModal.vue', () => ({
  default: { template: '<div class="settings-modal" />' }
}))
vi.mock('@/components/GlobalProjectSwitcher.vue', () => ({
  default: { template: '<div class="switcher" />' }
}))
vi.mock('@/components/UserMenu.vue', () => ({
  default: { template: '<div class="user-menu" />' }
}))
vi.mock('@/components/platform/LoginModal.vue', () => ({
  default: { template: '<div class="login-modal" />' }
}))

import RealSidebarProvider from '@/components/ui/sidebar/SidebarProvider.vue'
import DefaultLayout from '@/layouts/DefaultLayout.vue'

// DefaultLayout 现在经 useSidebar() 关闭移动抽屉，需要真实 SidebarProvider 提供上下文；
// 其余 Sidebar 组件仍走 uiStubs 展示桩。
const layoutStubs = { SidebarProvider: RealSidebarProvider }
const protectedRoutes = [
  ...defaultRoutes,
  { path: '/users', name: 'users', component: { template: '<div>users</div>' }, meta: { requiresProjectAdmin: true } }
]
import { useAuthStore } from '@/stores/auth'

describe('DefaultLayout', () => {
  beforeEach(() => {
    resetApiMocks()
    setTokens('a', 'r')
  })

  it('does not mount project data or pages before authentication', async () => {
    clearTokens()
    const { wrapper, pinia } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    expect(wrapper.find('.switcher').exists()).toBe(false)
    expect(wrapper.find('.nav-stub').exists()).toBe(true)
    expect(wrapper.find('.settings-modal').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('dash')

    useAuthStore(pinia).applyTokens({
      accessToken: 'a',
      refreshToken: 'r',
      user: {
        id: 'u1',
        username: 'root',
        role: 'superadminl1',
        displayName: 'root',
        email: '',
        status: 'active',
        mustChangePassword: false
      }
    })
    await flushPromises()
    expect(wrapper.find('.switcher').exists()).toBe(true)
    expect(wrapper.find('.nav-stub').exists()).toBe(true)
    expect(wrapper.text()).toContain('dash')
  })

  it('re-evaluates a protected deep link after asynchronous bootstrap', async () => {
    api.auth.me.mockResolvedValue({
      id: 'u1', username: 'member', role: 'user', displayName: '', email: '', status: 'active',
      mustChangePassword: false, projects: []
    })
    const { router } = await mountWithApp(DefaultLayout, {
      stubs: layoutStubs,
      path: '/users',
      routes: protectedRoutes
    })
    expect(router.currentRoute.value.name).toBe('agents')
  })

  it('keeps an authorized deep link and re-evaluates it after project changes', async () => {
    api.auth.me.mockResolvedValue({
      id: 'u1', username: 'owner', role: 'user', displayName: '', email: '', status: 'active',
      mustChangePassword: false,
      projects: [{ id: 'testprj1', name: 'Test', owner: true }]
    })
    const { router, pinia } = await mountWithApp(DefaultLayout, {
      stubs: layoutStubs,
      path: '/users',
      routes: protectedRoutes
    })
    expect(router.currentRoute.value.name).toBe('users')
    const { useProjectStore } = await import('@/stores/project')
    useProjectStore(pinia).setProject('other-project')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('agents')
  })

  it('shows the route title, mock badge, and opens settings', async () => {
    const { wrapper, pinia } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    expect(wrapper.text()).toContain('监控大盘')
    expect(wrapper.text()).toContain('使用文档')
    const auth = useAuthStore(pinia)
    // 按无障碍标签定位，避免按钮增删（语言下拉）影响位置断言
    await wrapper.get('button[aria-label="设置"]').trigger('click')
    expect(auth.settingsOpen).toBe(true)
    auth.markUnauthorized()
    await flushPromises()
    expect(auth.settingsTab).toBe('connection')
    expect(wrapper.find('.switcher').exists()).toBe(false)
  })

  it('provides a mobile navigation trigger in the header', async () => {
    const { wrapper } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    const trigger = wrapper.get('header button[aria-label="打开导航"]')
    expect(trigger.classes()).toContain('md:hidden')
  })

  it('closes the mobile drawer when NavMenu emits navigate', async () => {
    const { wrapper } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    // 点击当前已选中项时路由不变，也必须关闭抽屉（事件路径而非路由 watch）
    // 外层匹配到的是内部包装组件 SidebarNav，需再向下找到 NavMenu 桩
    const nav = wrapper.findComponent('.nav-stub').findComponent('.nav-stub') as VueWrapper
    const ctx = (nav.vm as unknown as { sidebarCtx: { openMobile: { value: boolean } } }).sidebarCtx
    ctx.openMobile.value = true
    nav.vm.$emit('navigate')
    await flushPromises()
    expect(ctx.openMobile.value).toBe(false)
    wrapper.unmount()
  })

  it('opens settings from the settings query deep-link', async () => {
    // 旧书签 ?settings=appearance 已下线：只打开弹窗，回退默认 connection tab
    const { wrapper, pinia, router } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/?settings=appearance' })
    const auth = useAuthStore(pinia)
    expect(auth.settingsOpen).toBe(true)
    expect(auth.settingsTab).toBe('connection')
    expect(router.currentRoute.value.query.settings).toBeUndefined()
    wrapper.unmount()

    const generic = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/?settings=1' })
    expect(useAuthStore(generic.pinia).settingsOpen).toBe(true)
    generic.wrapper.unmount()
    // 「模型」deep-link 落到 /console/models 的跳转语义由 router.test 覆盖
    // （真实路由表带 beforeEnter；本测试的 defaultRoutes 无重定向逻辑）。
  })

  it('falls back to SimpleBase when the route has no name', async () => {
    const { wrapper } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/unnamed' })
    expect(wrapper.text()).toContain('SimpleBase')
  })

  it('toggles theme from the header icon button', async () => {
    const { wrapper, pinia } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    const { useSettingsStore } = await import('@/stores/settings')
    const settings = useSettingsStore(pinia)
    expect(settings.effectiveTheme).toBe('light')
    const btn = wrapper.get('button[aria-label="切换为深色主题"]')
    await btn.trigger('click')
    expect(settings.theme).toBe('dark')
    await flushPromises()
    const btnBack = wrapper.get('button[aria-label="切换为浅色主题"]')
    await btnBack.trigger('click')
    expect(settings.theme).toBe('light')
    wrapper.unmount()
  })

  it('first click resolves a stored system theme to an explicit mode', async () => {
    const { wrapper, pinia } = await mountWithApp(DefaultLayout, { stubs: layoutStubs, path: '/' })
    const { useSettingsStore } = await import('@/stores/settings')
    const settings = useSettingsStore(pinia)
    settings.setTheme('system')
    await flushPromises()
    const label = settings.effectiveTheme === 'dark' ? '切换为浅色主题' : '切换为深色主题'
    await wrapper.get(`button[aria-label="${label}"]`).trigger('click')
    expect(settings.theme).not.toBe('system')
    expect(['light', 'dark']).toContain(settings.theme)
    wrapper.unmount()
  })
})
