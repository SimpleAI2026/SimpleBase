import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { mountWithApp, realAlertDialogStubs, realDialogStubs, sampleCron, sampleGoFn } from '@/test/helpers'
import { pageTourFor, pageTours } from '@/constants/pageTours'
import { consoleTour } from '@/constants/consoleTour'
import zhCN from '@/locales/zh-CN'
import enUS from '@/locales/en-US'
import router from '@/router'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

import GoFunctions from '@/pages/GoFunctions.vue'
import CronJobs from '@/pages/CronJobs.vue'
import FunctionTriggers from '@/pages/FunctionTriggers.vue'
import Sandboxes from '@/pages/Sandboxes.vue'

/** 取点路径对应的文案；缺失返回 undefined。 */
function lookup(tree: unknown, path: string): unknown {
  return path.split('.').reduce<unknown>((o, k) => (o && typeof o === 'object' ? (o as Record<string, unknown>)[k] : undefined), tree)
}

// 所有 .vue 源码：用于静态锚点守卫（行操作类锚点是条件表达式，静态扫描只认字符串字面量）
const sources = import.meta.glob('/src/**/*.vue', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
const allSource = Object.values(sources).join('\n')

describe('页面引导注册表', () => {
  it('id 与路由唯一，步数 3–4，锚点带页面 id 前缀', () => {
    const ids = pageTours.map((t) => t.id)
    expect(new Set(ids).size).toBe(ids.length)
    const routes = pageTours.map((t) => t.route)
    expect(new Set(routes).size).toBe(routes.length)
    for (const tour of pageTours) {
      expect(tour.steps.length, tour.id).toBeGreaterThanOrEqual(3)
      expect(tour.steps.length, tour.id).toBeLessThanOrEqual(4)
      expect(tour.version).toBeGreaterThanOrEqual(1)
      for (const step of tour.steps) expect(step.target.startsWith(`${tour.id}-`), step.target).toBe(true)
      // 每条引导至少有一个必选锚点，保证进入页面后能等到至少一步
      expect(tour.steps.some((s) => s.required), tour.id).toBe(true)
    }
  })

  it('route 都是真实存在的路由名', () => {
    const names = new Set(router.getRoutes().map((r) => r.name).filter(Boolean))
    for (const tour of pageTours) expect(names.has(tour.route), tour.route).toBe(true)
  })

  it('锚点 target 在所有引导里唯一，且不与全局引导冲突', () => {
    const targets = [...pageTours, consoleTour].flatMap((t) => t.steps.map((s) => s.target))
    expect(new Set(targets).size).toBe(targets.length)
  })

  it('每个步骤的标题与正文在中英文两棵树里都存在且非空', () => {
    for (const tour of [consoleTour, ...pageTours]) {
      for (const step of tour.steps) {
        for (const key of [step.titleKey, step.bodyKey]) {
          const zh = lookup(zhCN, key)
          const en = lookup(enUS, key)
          expect(typeof zh === 'string' && zh.length > 0, `zh ${key}`).toBe(true)
          expect(typeof en === 'string' && en.length > 0, `en ${key}`).toBe(true)
        }
      }
    }
  })

  it('pageTourFor 按路由名查找，未知或非字符串返回 undefined', () => {
    expect(pageTourFor('databases')?.id).toBe('databases')
    expect(pageTourFor('dashboard')).toBeUndefined()
    expect(pageTourFor(undefined)).toBeUndefined()
    expect(pageTourFor(Symbol('x'))).toBeUndefined()
  })
})

describe('锚点守卫：每个步骤的 data-tour 都能在页面源码里找到', () => {
  for (const tour of pageTours) {
    for (const step of tour.steps) {
      it(`${tour.id} → ${step.target}`, () => {
        // 属性写法 data-tour="x"，或条件表达式 'x'（首行锚点）
        const re = new RegExp(`data-tour="${step.target}"|['"]${step.target}['"]`)
        expect(re.test(allSource)).toBe(true)
      })
    }
  }
})

describe('锚点守卫：真实挂载页面，锚点确实渲染到 DOM', () => {
  const stubs = { ...realDialogStubs, ...realAlertDialogStubs, Badge: false }
  const has = (w: { find: (s: string) => { exists: () => boolean } }, t: string) => w.find(`[data-tour="${t}"]`).exists()

  beforeEach(() => resetApiMocks())

  it('gofunctions', async () => {
    api.gofunctions.list.mockResolvedValue([sampleGoFn])
    const { wrapper } = await mountWithApp(GoFunctions, { stubs })
    for (const s of pageTourFor('gofunctions')!.steps) expect(has(wrapper, s.target), s.target).toBe(true)
  })

  it('cron-jobs', async () => {
    api.cronjobs.list.mockResolvedValue([sampleCron])
    const { wrapper } = await mountWithApp(CronJobs, { stubs })
    await flushPromises()
    for (const s of pageTourFor('cron-jobs')!.steps) expect(has(wrapper, s.target), s.target).toBe(true)
  })

  it('function-triggers', async () => {
    api.triggers.list.mockResolvedValue([
      { id: 't1', projectId: 'p1', kind: 'http', target: '', events: ['http'], funcFile: 'handler', funcExport: 'Handle', filter: '', enabled: true, createdAt: '', updatedAt: '' }
    ])
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    for (const s of pageTourFor('function-triggers')!.steps) expect(has(wrapper, s.target), s.target).toBe(true)
  })

  it('sandboxes', async () => {
    api.sandboxes.capabilities.mockResolvedValue({
      available: true, backend: 'fake', images: ['python:3.12-slim'], defaultImage: 'python:3.12-slim', cpus: 1, memoryMiB: 512,
      timeoutDefaultS: 300, timeoutMaxS: 3600, maxFileBytes: 1048576, maxOutputBytes: 65536, maxPerProject: 5, terminal: true
    })
    api.sandboxes.list.mockResolvedValue([
      { id: 'sbx-1', name: 'ci', templateId: 'python:3.12-slim', state: 'running', status: 'running', source: 'api', cpuCount: 1, memoryMB: 256, idleTimeoutS: 300, metadata: {}, createdAt: '2026-10-04T00:00:00Z', lastActiveAt: '2026-10-04T00:10:00Z' }
    ])
    const { wrapper } = await mountWithApp(Sandboxes, { stubs: { ...stubs, SandboxCreateModal: { template: '<div />' }, SandboxDrawer: { template: '<div />' } } })
    for (const s of pageTourFor('sandboxes')!.steps) expect(has(wrapper, s.target), s.target).toBe(true)
  })

  it('空列表时首行锚点缺失（引导会自动跳过这些步骤），列表与新建锚点仍在', async () => {
    api.cronjobs.list.mockResolvedValue([])
    const { wrapper } = await mountWithApp(CronJobs, { stubs })
    await flushPromises()
    expect(has(wrapper, 'cron-jobs-card')).toBe(true)
    expect(has(wrapper, 'cron-jobs-create')).toBe(true)
    expect(has(wrapper, 'cron-jobs-enabled')).toBe(false)
    expect(has(wrapper, 'cron-jobs-row-actions')).toBe(false)
  })

  it('云函数首行没有导出函数时不展示导出步骤，其他有效步骤保留', async () => {
    api.gofunctions.list.mockResolvedValue([{ ...sampleGoFn, exports: [] }])
    const { wrapper } = await mountWithApp(GoFunctions, { stubs })
    await flushPromises()
    expect(has(wrapper, 'gofunctions-endpoint')).toBe(true)
    expect(has(wrapper, 'gofunctions-exports')).toBe(false)
    expect(has(wrapper, 'gofunctions-versions')).toBe(true)
    expect(has(wrapper, 'gofunctions-row-actions')).toBe(true)
  })
})
