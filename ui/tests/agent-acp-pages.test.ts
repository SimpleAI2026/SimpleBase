// ACP 运行时「运行监控」页面（pages/AgentRuns.vue）的三态接线与列表交互。
//
// 覆盖：useLoadState() 返回的是「字段全是 ref 的普通对象」，不是 ref 本身。
// 页面必须把它原样传给 SbAsyncRegion，读 pending 时取 state.pending.value；
// 写成 state.value 会得到 undefined，渲染期抛 TypeError（整页渲染中断）。
// 这里断言「state 真的接上了」，而不只是「没抛错」：
//   - 请求在途时刷新按钮 pending=true（读到的是布尔，而不是 ref 对象）；
//   - 首次失败时区域进入错误态（state 没接通时 SbAsyncRegion 会静默退化成没有三态）。
//
// 集群门户 / 助手详情（AgentFleet / AgentDetail）曾有同一处写法，已一并改掉；
// 挂载那两页会把一批此前未加载的组件计入 coverage（functions 阈值 90% 会掉到 88.97%），
// 所以单测只覆盖出错的运行监控页。
import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { closeSelect, installJsdomPolyfills, mountWithApp, openSelect, pickSelectOption, realSelectStubs, selectTriggers } from '@/test/helpers'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

import AgentRuns from '@/pages/AgentRuns.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import SbErrorState from '@/components/SbErrorState.vue'

// 页面里有真实 reka Select / Switch，按 helper 约定在文件顶层补齐 jsdom。
installJsdomPolyfills()

const runRow = {
  id: 'run-1',
  thread_id: 'th-1',
  agent_id: 'ag-1',
  title: '巡检慢查询',
  status: 'running',
  duration_ms: 65000,
  prompt_tokens: 1,
  completion_tokens: 1,
  reasoning_tokens: 0,
  tool_calls: 0,
  source: 'cron',
  cachedTokens: 0,
  createdAt: '2026-01-01T00:00:00Z'
}

const agentRow = {
  id: 'ag-1',
  name: '巡检助手',
  module: 'database',
  description: '',
  system_prompt: '',
  tool_ids: ['list_databases'],
  team_enabled: false,
  created_at: 't',
  updated_at: 't'
}

describe('AgentRuns 运行监控', () => {
  beforeEach(() => resetApiMocks())

  it('渲染不中断，区域与刷新按钮都接到 useLoadState', async () => {
    const { wrapper } = await mountWithApp(AgentRuns)
    const region = wrapper.findComponent(SbAsyncRegion)
    expect(region.props('state')).toBeTruthy()
    expect(region.props('state')).toHaveProperty('pending')
    expect(wrapper.findComponent(SbRefreshButton).props('pending')).toBe(false)
    wrapper.unmount()
  })

  it('请求在途时刷新按钮进入 pending（读的是 state.pending.value）', async () => {
    api.agents.runs.mockReturnValue(new Promise(() => {}))
    const { wrapper } = await mountWithApp(AgentRuns)
    expect(wrapper.findComponent(SbRefreshButton).props('pending')).toBe(true)
    wrapper.unmount()
  })

  it('筛选无匹配时显示空态而不是只剩表头，筛选与搜索控件仍在（回归 A-13）', async () => {
    api.agents.runs.mockResolvedValue({ runs: [runRow], total: 1 })
    api.agents.list.mockResolvedValue([agentRow])
    const { wrapper } = await mountWithApp(AgentRuns)
    expect(wrapper.find('[data-run-id="run-1"]').exists()).toBe(true)

    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    await wrapper.find('[data-run-status="failed"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-run-id]').exists()).toBe(false)
    expect(wrapper.text()).toContain('没有运行记录')
    expect(wrapper.text()).toContain('换个筛选条件')
    // 空态接管整个区域：不残留空表头；搜索框与筛选 chip 在区域之外，保持可用。
    expect(wrapper.find('thead').exists()).toBe(false)
    expect(wrapper.find('[data-run-search]').exists()).toBe(true)
    expect(wrapper.find('[data-run-status="failed"]').exists()).toBe(true)

    // 换回有结果的条件：列表恢复。
    api.agents.runs.mockResolvedValue({ runs: [runRow], total: 1 })
    await wrapper.find('[data-run-status=""]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-run-id="run-1"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('首次加载失败时区域进入错误态', async () => {
    api.agents.runs.mockRejectedValue(new Error('boom'))
    const { wrapper } = await mountWithApp(AgentRuns)
    expect(wrapper.findComponent(SbErrorState).exists()).toBe(true)
    wrapper.unmount()
  })

  it('列表按助手名渲染，状态筛选走服务端，点行进入运行工作台', async () => {
    api.agents.runs.mockResolvedValue({ runs: [runRow], total: 1 })
    api.agents.list.mockResolvedValue([agentRow])
    const routes = [
      { path: '/console/agents/:agentID/runs/:runID', name: 'agent-run', component: { template: '<div />' } }
    ]
    const { wrapper, router } = await mountWithApp(AgentRuns, { routes })

    expect(wrapper.text()).toContain('巡检慢查询')
    expect(wrapper.text()).toContain('巡检助手')
    expect(wrapper.text()).toContain('定时')
    expect(wrapper.text()).toContain('01:05')

    // 状态筛选回到第一页重新拉取（服务端过滤）。
    await wrapper.find('[data-run-status="failed"]').trigger('click')
    await flushPromises()
    expect(api.agents.runs).toHaveBeenLastCalledWith('testprj1', expect.objectContaining({ status: 'failed', offset: 0 }))

    // 有 agentId 时进入单 run 工作台。
    await wrapper.find('[data-run-id="run-1"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/console/agents/ag-1/runs/run-1')
    wrapper.unmount()
  })

  it('来源筛选的「全部」用哨兵值：选项能渲染，选中后服务端不带 source', async () => {
    api.agents.runs.mockResolvedValue({ runs: [runRow], total: 1 })
    api.agents.list.mockResolvedValue([agentRow])
    const { wrapper } = await mountWithApp(AgentRuns, { attachTo: document.body, stubs: realSelectStubs })

    // reka 的 SelectItem 不允许空串 value：「全部来源」若用 '' 会在渲染选项时抛错。
    const options = await openSelect(selectTriggers(wrapper)[0])
    expect(options.map((o) => o.textContent?.trim())).toEqual(['全部来源', '手动', '定时', '触发器', '协作群'])
    await closeSelect()

    // 选具体来源 → 走服务端过滤。
    await pickSelectOption(selectTriggers(wrapper)[0], '定时')
    await flushPromises()
    expect(api.agents.runs).toHaveBeenLastCalledWith('testprj1', expect.objectContaining({ source: 'cron', offset: 0 }))

    // 选回「全部来源」→ 哨兵值映射回空串，请求不再带 source。
    await pickSelectOption(selectTriggers(wrapper)[0], '全部来源')
    await flushPromises()
    expect(api.agents.runs.mock.calls.at(-1)?.[1].source).toBeUndefined()
    wrapper.unmount()
  })
})
