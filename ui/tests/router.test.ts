import { describe, expect, it } from 'vitest'
import router from '@/router/index'
import { setI18nLocale, t } from '@/locales'

describe('router', () => {
  it('registers console pages, docs, and legacy redirects', () => {
    const names = router.getRoutes().map((r) => r.name).filter(Boolean)
    expect(names).toEqual(
      expect.arrayContaining([
        'home',
        'dashboard',
        'databases',
        's3',
        'gofunctions',
        'cron-jobs',
        'agents',
        'settings',
        'logs',
        'users',
        'docs',
        'docs-module',
        'docs-page'
      ])
    )
    const sql = router.getRoutes().find((r) => r.path === '/sql' || r.path.endsWith('/sql'))
    const data = router.getRoutes().find((r) => r.path === '/data' || r.path.endsWith('/data'))
    const llm = router.getRoutes().find((r) => r.path === '/llm' || r.path.endsWith('/llm'))
    expect(sql?.redirect || data?.redirect || llm?.redirect).toBeTruthy()
    const settings = router.getRoutes().find((r) => r.name === 'settings')
    expect(settings?.redirect).toBeTruthy()
    expect(settings?.components?.default).toBeUndefined()
    const docs = router.getRoutes().find((r) => r.path === '/docs')
    expect(docs?.meta?.hidden).toBe(true)
  })

  it('separates the public homepage from the existing console', async () => {
    await router.push('/')
    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.matched.some((record) => record.path === '/console')).toBe(false)
    await router.push('/console')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.path).toBe('/console/agents')
    await router.push('/console?settings=1')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?settings=1')
    await router.push({ name: 'dashboard' })
    expect(router.currentRoute.value.path).toBe('/console/dashboard')
    expect(router.currentRoute.value.name).toBe('dashboard')
  })

  it('redirects the legacy /runs root path to the run monitor and keeps query and hash', async () => {
    // 回归（G-23）：/runs 无根级映射时 router-view 无内容，页面空白。
    await router.push('/runs?status=failed#top')
    expect(router.currentRoute.value.name).toBe('agent-runs')
    expect(router.currentRoute.value.fullPath).toBe('/console/agent-runs?status=failed#top')
    await router.push('/console/runs?status=failed')
    expect(router.currentRoute.value.fullPath).toBe('/console/agent-runs?status=failed')
  })

  it('未知路径落到兜底页：控制台内保留布局，根级无布局，且不进菜单', async () => {
    // 回归（G-27）：未匹配任何路由时 router-view 无内容，页面空白。
    await router.push('/console/does-not-exist?x=1')
    expect(router.currentRoute.value.name).toBe('console-not-found')
    expect(router.currentRoute.value.params.pathMatch).toEqual(['does-not-exist'])
    // 留在控制台布局内（DefaultLayout 是 /console 的父记录）。
    expect(router.currentRoute.value.matched.some((record) => record.path === '/console')).toBe(true)

    await router.push('/console/a/b/c')
    expect(router.currentRoute.value.name).toBe('console-not-found')

    await router.push('/no-such-page')
    expect(router.currentRoute.value.name).toBe('not-found')
    expect(router.currentRoute.value.matched.some((record) => record.path === '/console')).toBe(false)

    // 两条兜底都 hidden 且有标题 key，不会出现在侧栏，也不会让面包屑为空。
    for (const name of ['console-not-found', 'not-found']) {
      const meta = router.getRoutes().find((r) => r.name === name)?.meta
      expect(meta?.hidden).toBe(true)
      expect(meta?.titleKey).toBe('nav.notFound')
    }
    expect(t('nav.notFound')).toBeTruthy()
  })

  // 会真实导航到多个懒加载页面，全量并发 + 覆盖率下超过默认 5s；与下一条同样放宽。
  it('兜底路由不吞掉旧路径重定向、文档站与控制台已登记页面', { timeout: 15000 }, async () => {
    await router.push('/gofunctions?x=1')
    expect(router.currentRoute.value.fullPath).toBe('/console/gofunctions?x=1')
    await router.push('/runs')
    expect(router.currentRoute.value.name).toBe('agent-runs')
    await router.push('/docs/no-such-module/no-such-slug')
    expect(router.currentRoute.value.name).toBe('docs-page')
    await router.push('/docs')
    expect(router.currentRoute.value.name).toBe('docs')
    await router.push('/console/dashboard')
    expect(router.currentRoute.value.name).toBe('dashboard')
    await router.push('/')
    expect(router.currentRoute.value.name).toBe('home')
  })

  it('keeps old console links and settings deep-links working', { timeout: 15000 }, async () => {
    const oldPaths = ['databases', 'key-value', 's3', 'gofunctions', 'cron-jobs', 'agents', 'logs', 'users']
    for (const path of oldPaths) {
      await router.push(`/${path}?from=bookmark`)
      expect(router.currentRoute.value.fullPath).toBe(`/console/${path}?from=bookmark`)
    }
    for (const [source, target] of [
      ['/sql', '/console/databases'],
      ['/data', '/console/data'],
      ['/llm', '/console/agents']
    ]) {
      await router.push(`${source}?from=bookmark`)
      expect(router.currentRoute.value.fullPath).toBe(`${target}?from=bookmark`)
    }
    await router.push('/console/databases?from=bookmark')
    expect(router.currentRoute.value.fullPath).toBe('/console/databases?from=bookmark')
    await router.push('/console/dashboard?from=bookmark')
    expect(router.currentRoute.value.name).toBe('dashboard')
    expect(router.currentRoute.value.fullPath).toBe('/console/dashboard?from=bookmark')
    await router.push('/settings?settings=appearance&from=bookmark')
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?settings=appearance&from=bookmark')
    // 模型 / 审批队列 / Trace 已合并进云助手胶囊页签：旧路径统一重定向到 ?tab=。
    await router.push('/?settings=models&from=bookmark')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?tab=models')
    await router.push('/settings?settings=models')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.query.tab).toBe('models')
    await router.push('/console/models')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.query.tab).toBe('models')
    await router.push('/console/approvals')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.query.tab).toBe('approvals')
    await router.push('/approvals')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.query.tab).toBe('approvals')
    await router.push('/console/traces')
    expect(router.currentRoute.value.name).toBe('agents')
    expect(router.currentRoute.value.query.tab).toBe('traces')
    await router.push('/')
    expect(router.currentRoute.value.name).toBe('home')
  })

  it('normalizes agent session/history deep links onto the workspace query routes', async () => {
    await router.push('/console/threads/th-1')
    expect(router.currentRoute.value.name).toBe('agent-threads')
    expect(router.currentRoute.value.query.thread).toBe('th-1')

    await router.push('/console/agents?thread=th-2')
    expect(router.currentRoute.value.name).toBe('agent-threads')
    expect(router.currentRoute.value.query.thread).toBe('th-2')

    await router.push('/console/agents?starter=jd')
    expect(router.currentRoute.value.name).toBe('agent-threads')
    expect(router.currentRoute.value.query.starter).toBe('jd')

    await router.push('/console/agents')
    expect(router.currentRoute.value.name).toBe('agents')
  })

  it('assigns i18n title keys to the seven console feature areas', () => {
    const keyOf = (name: string) => router.getRoutes().find((r) => r.name === name)?.meta?.titleKey
    expect(keyOf('dashboard')).toBe('nav.dashboard')
    expect(keyOf('databases')).toBe('nav.databases')
    expect(keyOf('s3')).toBe('nav.s3')
    expect(keyOf('gofunctions')).toBe('nav.gofunctions')
    expect(keyOf('cron-jobs')).toBe('nav.cronJobs')
    expect(keyOf('agents')).toBe('nav.agents')
    expect(keyOf('logs')).toBe('nav.logs')
    // 路由只存 key，标题文案在语言包里；中文界面下求值就是原来的中文标题。
    setI18nLocale('zh-CN')
    expect(t(keyOf('dashboard') as string)).toBe('监控大盘')
    expect(t(keyOf('databases') as string)).toBe('数据管理')
    setI18nLocale('en-US')
    expect(t(keyOf('dashboard') as string)).toBe('Dashboard')
    setI18nLocale('zh-CN')
  })

  it('resolves lazy page loaders', async () => {
    const loaders = router.getRoutes()
      .map((r) => r.components?.default)
      .filter((fn): fn is () => Promise<unknown> => typeof fn === 'function')
    expect(loaders.length).toBeGreaterThan(0)
    const loaded = await Promise.all(loaders.map((fn) => fn()))
    expect(loaded.every(Boolean)).toBe(true)
  }, 20000)
})
