import { flushPromises, type DOMWrapper, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import ApiPreview from '@/pages/ApiPreview.vue'
import ApiPreviewSettings from '@/components/apipreview/ApiPreviewSettings.vue'
import type { RateLimitSettings } from '@/services/types'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickAlertDialog, installJsdomPolyfills, mountWithApp, realAlertDialogStubs } from '@/test/helpers'

vi.mock('@/services/api', async () => {
  const module = await import('@/test/api-mock')
  return { api: module.api }
})

const stubs = { ...realAlertDialogStubs }

type Wrapper = VueWrapper

/** 三个模块、四个端点；data 组两个端点，其中一个没有英文翻译用于验证回退。 */
const groupedDocument = {
  openapi: '3.0.3',
  tags: [
    { name: 'kv', description: 'Key-Value 存储' },
    { name: 'data', description: '数据管理' },
    { name: 'system', description: '系统' },
    { name: 'other', description: '其他' }
  ],
  paths: {
    '/v1/projects/{projectID}/kv': {
      post: {
        operationId: 'kv',
        'x-tryable': true,
        tags: ['kv'],
        summary: '执行 KV 命令',
        description: '对项目内置 KV 存储执行一条 Redis 风格命令。',
        'x-sb-i18n': { 'en-US': { summary: 'Run a KV command', description: 'Run one Redis-style command.' } },
        parameters: [{ name: 'projectID', in: 'path', required: true, 'x-sb-source': { kind: 'project' } }]
      }
    },
    '/v1/projects/{projectID}/databases': {
      get: {
        operationId: 'listDatabases',
        'x-tryable': true,
        tags: ['data'],
        summary: '列出数据库',
        description: '列出项目内的数据库。',
        'x-sb-i18n': { 'en-US': { summary: 'List databases', description: 'List databases in the project.' } },
        parameters: [{ name: 'projectID', in: 'path', required: true, 'x-sb-source': { kind: 'project' } }]
      }
    },
    '/v1/projects/{projectID}/databases/{databaseID}': {
      get: {
        operationId: 'getDatabase',
        'x-tryable': true,
        tags: ['data'],
        summary: '数据库详情',
        description: '返回单个数据库的元数据。',
        parameters: [{ name: 'projectID', in: 'path', required: true, 'x-sb-source': { kind: 'project' } }]
      }
    },
    '/health/live': {
      get: { operationId: 'live', 'x-tryable': true, tags: ['system'], summary: '存活探针', description: '返回进程是否存活。' }
    }
  }
}

installJsdomPolyfills()

function settings(canManage = true, perSecond = 60): RateLimitSettings {
  return {
    enabled: true,
    defaults: { perSecond, perMinute: perSecond * 5 },
    max: { perSecond: 100000, perMinute: 6000000 },
    rules: [],
    canManage
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

function endpointButton(wrapper: Wrapper, method: string, path: string) {
  return wrapper.findAll('button').find((button: DOMWrapper<Element>) => button.attributes('aria-expanded') === undefined && button.text().includes(method) && button.text().includes(path))
}

function groupButton(wrapper: Wrapper, label: string) {
  return wrapper.findAll('button').find((button: DOMWrapper<Element>) => button.attributes('aria-expanded') !== undefined && button.text().includes(label))
}

/** 展开并选中 KV 接口（项目范围内，用于设置页签用例）。 */
async function selectKv(wrapper: Wrapper) {
  const kv = groupButton(wrapper, 'Key-Value')!
  if (kv.attributes('aria-expanded') === 'false') await kv.trigger('click')
  await nextTick()
  await endpointButton(wrapper, 'POST', '/v1/projects/{projectID}/kv')!.trigger('click')
  await flushPromises()
}

/** reka Tabs 以 mousedown 激活页签。 */
async function openTab(wrapper: Wrapper, label: string) {
  const trigger = wrapper.findAll('[data-slot="tabs-trigger"]').find((tab: DOMWrapper<Element>) => tab.text() === label)!
  await trigger.trigger('mousedown')
  await flushPromises()
}

describe('ApiPreview 分组与描述', () => {
  beforeEach(() => {
    sessionStorage.clear()
    resetApiMocks()
    api.preview.document.mockResolvedValue(groupedDocument)
    api.preview.request.mockResolvedValue({ status: 200, body: '{}' })
  })

  it('按文档 tags 顺序分组展示，并显示端点数量', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    const text = wrapper.text()
    expect(text).toContain('Key-Value')
    expect(text).toContain('数据管理')
    expect(text).toContain('系统')
    expect(text).toMatch(/Key-Value\s*1/)
    expect(text).toMatch(/数据管理\s*2/)
    expect(text).toMatch(/系统\s*1/)
    // 分组顺序按 tags：Key-Value 在数据管理之前。
    expect(text.indexOf('Key-Value')).toBeLessThan(text.indexOf('数据管理'))
    // 默认选中按 key 排序的第一个端点（/health/live），所在分组展开。
    expect(groupButton(wrapper, '系统')!.attributes('aria-expanded')).toBe('true')
    expect(endpointButton(wrapper, 'GET', '/health/live')).toBeTruthy()
    expect(groupButton(wrapper, 'Key-Value')!.attributes('aria-expanded')).toBe('false')
  })

  it('使用 Models 同款胶囊页签并保留清晰的纵向间距', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    const tabsList = wrapper.get('[data-slot="tabs-list"]')
    expect(tabsList.attributes('data-variant')).toBe('default')
    expect((tabsList.element.nextElementSibling as HTMLElement).classList).toContain('mt-6')

    const aside = wrapper.get('aside')
    expect(aside.classes()).toContain('p-4')
    expect(aside.classes()).toContain('sm:p-5')
    expect(aside.get('.overflow-y-auto').classes()).toEqual(expect.arrayContaining(['max-h-80', 'sm:max-h-96', 'lg:max-h-[42rem]']))
    expect((aside.element.parentElement as HTMLElement).classList).toContain('gap-6')
    const detail = wrapper.get('section.flex.min-w-0.flex-col')
    expect(detail.classes()).toContain('gap-6')
    const detailCard = (tabsList.element.closest('.rounded-xl.border.bg-card') as HTMLElement).classList
    expect(detailCard).toContain('p-4')
    expect(detailCard).toContain('sm:p-5')
    const snippets = wrapper.findAll('section').find((section) => section.classes().includes('xl:grid-cols-3'))!
    expect(snippets.classes()).toContain('gap-6')
  })

  it('分类行与 API 条目使用相同字号', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    expect(groupButton(wrapper, '系统')!.classes()).toContain('text-xs')
    expect(endpointButton(wrapper, 'GET', '/health/live')!.classes()).toContain('text-xs')
    await groupButton(wrapper, 'Key-Value')!.trigger('click')
    await nextTick()
    expect(groupButton(wrapper, 'Key-Value')!.classes()).toContain('text-xs')
    expect(endpointButton(wrapper, 'POST', '/v1/projects/{projectID}/kv')!.classes()).toContain('text-xs')
  })

  it('折叠分组后隐藏端点，再点击展开', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    // 默认展开的是选中项所在分组；先把它折叠。
    const system = groupButton(wrapper, '系统')!
    await system.trigger('click')
    await nextTick()
    expect(groupButton(wrapper, '系统')!.attributes('aria-expanded')).toBe('false')
    expect(endpointButton(wrapper, 'GET', '/health/live')).toBeFalsy()
    await groupButton(wrapper, '系统')!.trigger('click')
    await nextTick()
    expect(groupButton(wrapper, '系统')!.attributes('aria-expanded')).toBe('true')
    expect(endpointButton(wrapper, 'GET', '/health/live')).toBeTruthy()
  })

  it('选中端点所在分组自动展开，列表项显示摘要', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await groupButton(wrapper, '数据管理')!.trigger('click')
    await nextTick()
    const item = endpointButton(wrapper, 'GET', '/v1/projects/{projectID}/databases/{databaseID}')!
    expect(item.text()).toContain('数据库详情')
    await item.trigger('click')
    await flushPromises()
    // 详情区显示中文描述。
    expect(wrapper.text()).toContain('返回单个数据库的元数据。')
    // 没有英文翻译的端点：切换到英文后回退到中文。
    const i18n = (wrapper.vm as unknown as { $i18n: { locale: string } }).$i18n
    i18n.locale = 'en-US'
    await nextTick()
    expect(wrapper.text()).toContain('返回单个数据库的元数据。')
    // 有英文翻译的端点显示英文（KV 组当前折叠，先展开）。
    await groupButton(wrapper, 'Key-Value')!.trigger('click')
    await nextTick()
    await endpointButton(wrapper, 'POST', '/v1/projects/{projectID}/kv')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Run one Redis-style command.')
    i18n.locale = 'zh-CN'
    await nextTick()
  })

  it('搜索同时匹配路径与描述，只显示命中的分组', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await wrapper.get('input[placeholder="搜索端点"]').setValue('Redis')
    await nextTick()
    const sidebar = wrapper.get('aside').text()
    expect(sidebar).toContain('/v1/projects/{projectID}/kv')
    expect(sidebar).not.toContain('/health/live')
    expect(groupButton(wrapper, '数据管理')).toBeFalsy()
    // 搜索时命中分组全部展开。
    expect(groupButton(wrapper, 'Key-Value')!.attributes('aria-expanded')).toBe('true')
    await wrapper.get('input[placeholder="搜索端点"]').setValue('nothing-matches')
    await nextTick()
    expect(wrapper.text()).toContain('没有符合当前筛选条件的结果')
  })
})

describe('ApiPreview 限频设置页签', () => {
  beforeEach(() => {
    sessionStorage.clear()
    resetApiMocks()
    api.preview.document.mockResolvedValue(groupedDocument)
    api.preview.request.mockResolvedValue({ status: 200, body: '{}' })
    api.rateLimits.get.mockResolvedValue(settings())
  })

  it('读取配置并显示全局默认来源，缓存后切换端点不再请求', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    expect(api.rateLimits.get).toHaveBeenCalledTimes(1)
    expect(api.rateLimits.get).toHaveBeenCalledWith('testprj1')
    const text = wrapper.text()
    expect(text).toContain('全局默认')
    expect(text).toContain('60/s')
    expect(text).toContain('300/min')
    // 切换到另一个端点：不重复请求。
    await openTab(wrapper, '调用')
    await selectKv(wrapper)
    expect(api.rateLimits.get).toHaveBeenCalledTimes(1)
  })

  it('设置控件在手机上单列展示、按钮全宽且纵向间距充足', async () => {
    const path = '/v1/projects/{projectID}/kv'
    const cached = settings()
    cached.rules = [{ method: 'POST', path, perSecond: 10, perMinute: 100, updatedAt: '' }]
    const { wrapper } = await mountWithApp(ApiPreviewSettings, {
      props: { projectId: 'p1', method: 'POST', path, cached },
      stubs
    })
    await flushPromises()
    expect(wrapper.classes()).toContain('gap-6')
    expect(wrapper.get('[data-slot="async-region"]').classes()).toEqual(expect.arrayContaining(['flex', 'flex-col', 'gap-6']))

    const grids = wrapper.findAll('.grid')
    expect(grids[0].classes()).toEqual(expect.arrayContaining(['gap-6', 'sm:grid-cols-2']))
    expect(grids[1].classes()).toEqual(expect.arrayContaining(['gap-5', 'sm:grid-cols-2']))
    const save = wrapper.findAll('button').find((button) => button.text() === '保存')!
    const reset = wrapper.findAll('button').find((button) => button.text() === '恢复默认')!
    for (const button of [save, reset]) {
      expect(button.classes()).toContain('w-full')
      expect(button.classes()).toContain('sm:w-auto')
    }
    expect(Array.from((save.element.parentElement as HTMLElement).classList)).toEqual(expect.arrayContaining(['flex-col', 'gap-3', 'sm:flex-row']))
  })

  it('保存规则后来源变为项目规则，恢复默认后回到全局默认', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    await flushPromises()
    const inputs = wrapper.findAll('input[type="number"]')
    await inputs[0].setValue('10')
    await inputs[1].setValue('100')
    await wrapper.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(api.rateLimits.put).toHaveBeenCalledWith('testprj1', {
      method: 'POST',
      path: '/v1/projects/{projectID}/kv',
      perSecond: 10,
      perMinute: 100
    })
    expect(wrapper.text()).toContain('项目规则')
    expect(wrapper.text()).toContain('10/s')
    // 恢复默认：确认后删除规则并回退到全局默认。
    await wrapper.findAll('button').find((button) => button.text() === '恢复默认')!.trigger('click')
    expect(document.body.textContent).toContain('恢复默认限频')
    await clickAlertDialog('确定')
    await flushPromises()
    expect(api.rateLimits.remove).toHaveBeenCalledWith('testprj1', 'POST', '/v1/projects/{projectID}/kv')
    expect(wrapper.text()).toContain('全局默认')
    expect(wrapper.findAll('button').find((button) => button.text() === '恢复默认')).toBeFalsy()
  })

  it('前端校验非法值并提示', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    const inputs = wrapper.findAll('input[type="number"]')
    await inputs[0].setValue('200')
    await inputs[1].setValue('100')
    await wrapper.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(api.rateLimits.put).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('每分钟上限不能小于每秒上限')
    await inputs[0].setValue('0')
    await inputs[1].setValue('0')
    await wrapper.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('每秒与每分钟上限都必须是正整数')
  })

  it('限频未开启时提示，且仍可保存', async () => {
    api.rateLimits.get.mockResolvedValue({
      enabled: false,
      defaults: { perSecond: 60, perMinute: 300 },
      max: { perSecond: 100000, perMinute: 6000000 },
      rules: [],
      canManage: true
    })
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    expect(wrapper.text()).toContain('当前实例未启用按 API 限频')
    expect(wrapper.findAll('button').find((button) => button.text() === '保存')).toBeTruthy()
  })

  it('服务端判定只读 API Key 或实例时不显示编辑入口', async () => {
    api.rateLimits.get.mockResolvedValue(settings(false))
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    expect(wrapper.text()).toContain('当前账号或实例为只读')
    expect(wrapper.findAll('button').find((button) => button.text() === '保存')).toBeFalsy()
  })

  it('非项目范围接口提示不支持项目级设置', async () => {
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    // 默认选中的 /health/live 不在项目范围：不请求配置，显示提示。
    await openTab(wrapper, '设置')
    expect(api.rateLimits.get).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('该接口不属于当前项目')
  })

  it('配置加载失败时显示错误并可重试', async () => {
    api.rateLimits.get.mockRejectedValueOnce(new Error('boom'))
    const { wrapper } = await mountWithApp(ApiPreview, { stubs })
    await flushPromises()
    await selectKv(wrapper)
    await openTab(wrapper, '设置')
    expect(wrapper.text()).toContain('boom')
    await wrapper.findAll('button').find((button) => button.text() === '重试')!.trigger('click')
    await flushPromises()
    expect(api.rateLimits.get).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('全局默认')
  })

  it('从非项目接口切换到项目接口时自动加载', async () => {
    const { wrapper } = await mountWithApp(ApiPreviewSettings, {
      props: { projectId: 'p1', method: 'GET', path: '/health/live', cached: null },
      stubs
    })
    expect(api.rateLimits.get).not.toHaveBeenCalled()
    await wrapper.setProps({ method: 'POST', path: '/v1/projects/{projectID}/kv' })
    await flushPromises()
    expect(api.rateLimits.get).toHaveBeenCalledWith('p1')
    expect(wrapper.emitted('update:cached')![0][0]).toEqual(settings())
  })

  it('切换项目后重新加载并丢弃旧项目的迟到响应', async () => {
    const first = deferred<RateLimitSettings>()
    const second = deferred<RateLimitSettings>()
    api.rateLimits.get.mockImplementation((projectId: string) => projectId === 'p1' ? first.promise : second.promise)
    const { wrapper } = await mountWithApp(ApiPreviewSettings, {
      props: { projectId: 'p1', method: 'POST', path: '/v1/projects/{projectID}/kv', cached: null },
      stubs
    })
    await flushPromises()
    expect(api.rateLimits.get).toHaveBeenCalledWith('p1')

    await wrapper.setProps({ projectId: 'p2' })
    await flushPromises()
    expect(api.rateLimits.get).toHaveBeenCalledWith('p2')
    first.resolve(settings(true, 11))
    await flushPromises()
    expect(wrapper.emitted('update:cached')).toBeUndefined()

    second.resolve(settings(true, 22))
    await flushPromises()
    const events = wrapper.emitted('update:cached')
    expect(events).toHaveLength(1)
    expect(events![0][0]).toEqual(settings(true, 22))
  })
})
