// 云助手能力三态、胶囊页签导航与监控大盘「Agent 运行监控」卡。
//
// 覆盖（refine-agent-console-tabs-and-runtime-monitor）：
//   - useAgentCapabilities：请求失败 = unknown（不是 blocked）；成功但 acp_ready=false = blocked；
//     未启用与内核缺失用 acp_detail 区分；重试成功后恢复。
//   - AgentCapabilityNotice：未知时显示可重试提示，不渲染「运行引擎不可用」。
//   - AgentConsoleTabs：按路由名推导选中态，点击切换路由。
//   - AgentRuntimeCard：有数据渲染状态条与消耗；空数据渲染空态；窗口切换重拉。
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref } from 'vue'
import { api, resetApiMocks } from '@/test/api-mock'
import {
  clickTab,
  installJsdomPolyfills,
  mountWithApp,
  pickSelectOption,
  realSelectStubs,
  selectTriggers
} from '@/test/helpers'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

import { useAgentCapabilities } from '@/composables/useAgentCapabilities'
import AgentCapabilityNotice from '@/components/agent/AgentCapabilityNotice.vue'
import AgentConsoleTabs from '@/components/agent/AgentConsoleTabs.vue'
import AgentRuntimeCard from '@/components/dashboard/AgentRuntimeCard.vue'

installJsdomPolyfills()

const baseCaps = { protocol_version: 4, collaboration: true, llm_configured: true, runtime: 'codex-acp' }

describe('useAgentCapabilities 四态', () => {
  beforeEach(() => resetApiMocks())

  it('初始是 loading，不提前呈现未知或不可用', () => {
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    expect(caps.state.value.kind).toBe('loading')
    expect(caps.engineUnavailable.value).toBe(false)
    expect(caps.blockReason.value).toBe('')
    scope.stop()
  })

  it('请求失败是 unknown，不是 blocked', async () => {
    api.agentThreads.capabilities.mockRejectedValue(new Error('network'))
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    await caps.reload()
    expect(caps.state.value.kind).toBe('unknown')
    expect(caps.engineUnavailable.value).toBe(false)
    expect(caps.modelConfigured.value).toBe(true)
    scope.stop()
  })

  it('成功且 acp_ready=true 是 ready', async () => {
    api.agentThreads.capabilities.mockResolvedValue({ ...baseCaps, acp_enabled: true, acp_ready: true })
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    await caps.reload()
    expect(caps.state.value.kind).toBe('ready')
    expect(caps.engineUnavailable.value).toBe(false)
    scope.stop()
  })

  it('成功但 acp_ready=false 才是 blocked，并保留 acp_detail', async () => {
    api.agentThreads.capabilities.mockResolvedValue({ ...baseCaps, acp_enabled: false, acp_ready: false, acp_detail: 'disabled' })
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    await caps.reload()
    expect(caps.state.value.kind).toBe('blocked')
    expect(caps.engineUnavailable.value).toBe(true)
    expect(caps.caps.value?.acpDetail).toBe('disabled')
    scope.stop()
  })

  it('先失败后重试成功，恢复到 ready', async () => {
    api.agentThreads.capabilities.mockRejectedValueOnce(new Error('boom'))
    api.agentThreads.capabilities.mockResolvedValueOnce({ ...baseCaps, acp_enabled: true, acp_ready: true })
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    await caps.reload()
    expect(caps.state.value.kind).toBe('unknown')
    await caps.reload()
    expect(caps.state.value.kind).toBe('ready')
    scope.stop()
  })

  it('协议版本不匹配只在拿到响应后判定', async () => {
    api.agentThreads.capabilities.mockResolvedValue({ ...baseCaps, protocol_version: 3, acp_ready: true })
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => 'p1' }))!
    expect(caps.versionMismatch.value).toBe(false)
    await caps.reload()
    expect(caps.versionMismatch.value).toBe(true)
    scope.stop()
  })

  it('切换项目后旧项目的迟到响应不会覆盖当前能力状态', async () => {
    let resolveOld!: (value: unknown) => void
    const project = ref('p1')
    api.agentThreads.capabilities.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve }))
    api.agentThreads.capabilities.mockResolvedValueOnce({ ...baseCaps, acp_enabled: true, acp_ready: true })
    const scope = effectScope()
    const caps = scope.run(() => useAgentCapabilities({ projectId: () => project.value }))!

    const oldRequest = caps.reload()
    project.value = 'p2'
    await caps.reload()
    resolveOld({ ...baseCaps, acp_enabled: false, acp_ready: false, acp_detail: 'disabled' })
    await oldRequest
    expect(caps.state.value.kind).toBe('ready')
    expect(caps.engineUnavailable.value).toBe(false)
    scope.stop()
  })
})

describe('AgentCapabilityNotice', () => {
  it('unknown 显示可重试提示且不显示「运行引擎不可用」', async () => {
    const wrapper = mount(AgentCapabilityNotice, { props: { unknown: true } })
    expect(wrapper.find('[data-agent-engine-unknown]').exists()).toBe(true)
    expect(wrapper.find('[data-agent-engine-unavailable]').exists()).toBe(false)
    await wrapper.get('[data-agent-engine-retry]').trigger('click')
    expect(wrapper.emitted('reload')).toHaveLength(1)
  })

  it('unavailable 按 detail 区分未启用与通用不可用', () => {
    const disabled = mount(AgentCapabilityNotice, { props: { unavailable: true, detail: 'disabled' } })
    expect(disabled.text()).toContain('未启用')
    const missing = mount(AgentCapabilityNotice, { props: { unavailable: true, detail: 'acp agent binary not found: codex-acp' } })
    expect(missing.text()).toContain('运行引擎不可用')
  })

  it('版本不匹配优先于其他提示', () => {
    const wrapper = mount(AgentCapabilityNotice, { props: { versionMismatch: true, unavailable: true, unknown: true } })
    expect(wrapper.find('[data-agent-version-mismatch]').exists()).toBe(true)
    expect(wrapper.find('[data-agent-engine-unavailable]').exists()).toBe(false)
    expect(wrapper.find('[data-agent-engine-unknown]').exists()).toBe(false)
  })

  it('全部为假时不渲染任何提示', () => {
    const wrapper = mount(AgentCapabilityNotice)
    expect(wrapper.find('p').exists()).toBe(false)
    expect(wrapper.find('div').exists()).toBe(false)
  })
})

describe('AgentConsoleTabs', () => {
  const routes = [
    { path: '/console/agents', name: 'agents', component: { template: '<div />' } },
    { path: '/console/threads', name: 'agent-threads', component: { template: '<div />' } },
    { path: '/console/threads/:threadID', name: 'agent-thread', component: { template: '<div />' } }
  ]

  it('按固定顺序渲染六个胶囊页签，并在路由与 query 间切换', async () => {
    const { wrapper, router } = await mountWithApp(AgentConsoleTabs, { path: '/console/agents', routes, stubs: {} })
    const triggers = wrapper.findAll('[role="tab"]')
    expect(triggers.map((x) => x.text())).toEqual(['协作群', '助手', '审批队列', '模型', 'MCP', 'Trace 日志'])
    expect(wrapper.get('[data-agent-tab="fleet"]').attributes('data-state')).toBe('active')

    await clickTab(wrapper, 'models')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?tab=models')
    expect(wrapper.get('[data-agent-tab="models"]').attributes('data-state')).toBe('active')

    await clickTab(wrapper, 'traces')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?tab=traces')
    // 重复点击当前页签不重复导航
    await clickTab(wrapper, 'traces')
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?tab=traces')

    await clickTab(wrapper, 'workspace')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/console/threads')
  })

  it('深链直达会话或模型子页签时选中对应页签', async () => {
    const { wrapper, router } = await mountWithApp(AgentConsoleTabs, { path: '/console/threads/t1', routes, stubs: {} })
    expect(wrapper.get('[data-agent-tab="workspace"]').attributes('data-state')).toBe('active')
    await clickTab(wrapper, 'approvals')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/console/agents?tab=approvals')

    await clickTab(wrapper, 'fleet')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/console/agents')
  })
})

describe('AgentRuntimeCard', () => {
  beforeEach(() => resetApiMocks())

  it('有数据时渲染状态分段条与消耗分布', async () => {
    api.agents.insights.mockResolvedValue({
      period: '7d',
      stats: { total: 4, running: 1, queued: 0, completed: 2, failed: 1, canceled: 0 },
      agentCount: 1,
      tokens: 300,
      successRate: 0.5,
      agents: [{
        agentId: 'a1', name: '巡检助手', module: 'database', identityMode: 'delegated', framework: 'codex-acp',
        totalTokens: 300
      }]
    })
    const { wrapper } = await mountWithApp(AgentRuntimeCard, { props: { projectId: 'p1' } })
    await flushPromises()
    expect(api.agents.insights).toHaveBeenCalledWith('p1', '7d')
    expect(wrapper.find('[data-agent-run-status-bar]').exists()).toBe(true)
    expect(wrapper.text()).toContain('巡检助手')
    expect(wrapper.text()).toContain('300')
  })

  it('窗口内没有运行时显示空态，不渲染全零分段条', async () => {
    const { wrapper } = await mountWithApp(AgentRuntimeCard, { props: { projectId: 'p1' } })
    await flushPromises()
    expect(wrapper.find('[data-agent-run-status-bar]').exists()).toBe(false)
    expect(wrapper.text()).toContain('还没有运行记录')
  })

  it('窗口「全部」发送 all', async () => {
    api.agents.insights.mockResolvedValue({
      period: '7d',
      stats: { total: 1, running: 0, queued: 0, completed: 1, failed: 0, canceled: 0 },
      agentCount: 1,
      tokens: 10,
      successRate: 1,
      agents: []
    })
    const { wrapper } = await mountWithApp(AgentRuntimeCard, {
      props: { projectId: 'p1' },
      attachTo: document.body,
      stubs: { ...realSelectStubs }
    })
    await flushPromises()
    await pickSelectOption(selectTriggers(wrapper)[0], '全部')
    await flushPromises()
    expect(api.agents.insights).toHaveBeenLastCalledWith('p1', 'all')
  })
})
