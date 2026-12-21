// 云助手门户页面行为：六页签面板切换、单行头部、名称统一、卡片精简、空态、能力阻断与时间窗口。
import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import {
  clickTab,
  installJsdomPolyfills,
  mountWithApp,
  pickSelectOption,
  realSelectStubs,
  selectTriggers
} from '@/test/helpers'
import { setI18nLocale } from '@/locales'
import AgentFleet from '@/pages/AgentFleet.vue'
import { rememberLastThread } from '@/utils/recent-thread'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

installJsdomPolyfills()

const pageStubs = {
  AgentBuilderModal: {
    props: ['open', 'mcpServers', 'builtinServers', 'agent'],
    emits: ['saved', 'update:open'],
    template: '<div v-if="open" data-builder :data-mcp="mcpServers && mcpServers[0] ? mcpServers[0].name : \'\'" :data-builtin="builtinServers && builtinServers[0] ? builtinServers[0].name : \'\'" :data-agent="agent && agent.id"><button type="button" data-builder-saved @click="$emit(\'saved\', \'ag-1\')">saved</button><button type="button" data-builder-close @click="$emit(\'update:open\', false)">close</button></div>'
  },
  SbModal: {
    props: ['open'],
    emits: ['update:open'],
    template: '<div v-if="open" data-page-modal><button type="button" data-page-modal-close @click="$emit(\'update:open\', false)">x</button><slot /></div>'
  },
  ModelDefaultsPanel: { template: '<div class="panel-models" />' },
  McpServersPanel: { template: '<div class="panel-mcp" />' },
  ApprovalsPanel: { template: '<div class="panel-approvals" />' },
  ModelTraceList: {
    emits: ['open-detail'],
    template: '<div class="panel-traces"><button type="button" data-open-trace @click="$emit(\'open-detail\', \'trace-9\')">detail</button></div>'
  },
  TraceDetailModal: {
    props: ['traceId'],
    emits: ['close'],
    template: '<div v-if="traceId" class="trace-modal" :data-trace="traceId" @click="$emit(\'close\')" />'
  }
}

const agentRow = {
  id: 'ag-1',
  name: '巡检助手',
  module: 'database',
  description: '巡检数据库',
  system_prompt: '只巡检',
  tool_ids: ['list_databases'],
  model_override: 'gpt-5',
  enabled: true,
  identity_mode: 'delegated',
  framework: 'codex-acp',
  guardrails: { repeat_warn: 4, repeat_pause: 8, max_concurrency: 3, idle_timeout_seconds: 300, hard_timeout_seconds: 1800 }
}

const insightsWithAgent = {
  period: '7d',
  stats: { total: 1, running: 0, queued: 0, completed: 1, failed: 0, canceled: 0 },
  agentCount: 1,
  tokens: 10,
  successRate: 1,
  agents: [{
    agentId: 'ag-1',
    name: '巡检助手',
    module: 'database',
    identityMode: 'delegated',
    framework: 'codex-acp',
    totalTokens: 10
  }]
}

const fleetRoutes = [
  { path: '/console/agents', name: 'agents', component: AgentFleet },
  { path: '/console/threads', name: 'agent-threads', component: { template: '<div />' } },
  { path: '/console/agents/:agentID/runs/:runID', name: 'agent-run-view', component: { template: '<div />' } }
]

beforeEach(() => {
  resetApiMocks()
  setI18nLocale('zh-CN')
  localStorage.clear()
  sessionStorage.clear()
})

describe('AgentFleet 云助手页', () => {
  it('空项目显示空态与新建入口，且头部说明、日期与新建助手在同一行紧凑排布', async () => {
    api.agents.insights.mockResolvedValue({
      ...insightsWithAgent,
      stats: { total: 0, running: 0, queued: 0, completed: 0, failed: 0, canceled: 0 },
      agentCount: 0,
      agents: []
    })
    const { wrapper } = await mountWithApp(AgentFleet, {
      path: '/console/agents',
      routes: fleetRoutes,
      attachTo: document.body,
      stubs: { ...pageStubs, ...realSelectStubs }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('还没有助手')
    expect(wrapper.find('.empty-state').exists()).toBe(true)
    expect(wrapper.find('[data-fleet-create]').exists()).toBe(true)
    expect(wrapper.find('[data-fleet-collab]').exists()).toBe(false)
    // 默认模型为空时仍必须完成能力探测。
    expect(api.agentThreads.capabilities).toHaveBeenCalledWith('testprj1')

    // 说明文字、统计窗口与新建助手同属一个单行容器，不使用 ms-auto 拉开间距。
    const header = wrapper.get('[data-fleet-header]')
    expect(header.classes()).toContain('flex-wrap')
    expect(header.classes()).not.toContain('justify-between')
    expect(header.find('.ms-auto').exists()).toBe(false)
    expect(header.text()).toContain('管理与观测项目内的 Codex Agent')
    expect(header.find('[data-fleet-create]').exists()).toBe(true)
  })

  it('内置助手卡片与列表按通用映射表本地化显示，卡片不展示占比进度条或活跃计数', async () => {
    api.agents.insights.mockResolvedValue(insightsWithAgent)
    api.agents.list.mockResolvedValue([
      { ...agentRow, id: 'ag-db', name: 'Database', builtin_key: 'database', module: 'database', enabled: false }
    ])
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    expect(wrapper.text()).toContain('数据库助手')
    expect(wrapper.text()).not.toContain('占比')
    expect(wrapper.text()).not.toContain('活跃 ·')
    setI18nLocale('en-US')
    await flushPromises()
    expect(wrapper.text()).toContain('Database Assistant')
    setI18nLocale('zh-CN')
    await flushPromises()

    await wrapper.get('[data-fleet-filter="autonomous"]').trigger('click')
    expect(wrapper.find('[data-fleet-no-match]').exists()).toBe(true)

    await wrapper.get('[data-fleet-filter="all"]').trigger('click')
    await wrapper.get('[data-fleet-view="cards"]').trigger('click')
    expect(wrapper.findAll('[data-agent-id]')).toHaveLength(1)
    await wrapper.get('[data-fleet-view="list"]').trigger('click')
    expect(wrapper.find('[data-agent-row="ag-db"] [data-agent-run]').attributes('disabled')).toBeDefined()
    await wrapper.find('[data-agent-row="ag-db"] button:nth-of-type(2)').trigger('click')
    expect(wrapper.find('[data-builder]').exists()).toBe(true)
  })

  it('支持在审批队列 / 模型 / MCP / Trace 日志四个页签间切换及打开 Trace 详情', async () => {
    const { wrapper, router } = await mountWithApp(AgentFleet, {
      path: '/console/agents?tab=approvals',
      routes: fleetRoutes,
      stubs: pageStubs
    })
    await flushPromises()
    expect(wrapper.find('.panel-approvals').exists()).toBe(true)

    await clickTab(wrapper, 'models')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBe('models')
    expect(wrapper.find('.panel-models').exists()).toBe(true)

    await clickTab(wrapper, 'mcp')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBe('mcp')
    expect(wrapper.find('.panel-mcp').exists()).toBe(true)

    await clickTab(wrapper, 'traces')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBe('traces')
    expect(wrapper.find('.panel-traces').exists()).toBe(true)

    await wrapper.get('[data-open-trace]').trigger('click')
    expect(wrapper.get('.trace-modal').attributes('data-trace')).toBe('trace-9')
    await wrapper.get('.trace-modal').trigger('click')
    expect(wrapper.find('.trace-modal').exists()).toBe(false)
  })

  it('能力明确不可用时集群页运行入口禁用', async () => {
    api.agents.insights.mockResolvedValue(insightsWithAgent)
    api.agents.list.mockResolvedValue([agentRow])
    api.agentThreads.capabilities.mockResolvedValue({
      protocol_version: 4,
      acp_enabled: false,
      acp_ready: false,
      acp_detail: 'disabled',
      llm_configured: true,
      runtime: 'codex-acp'
    })
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    expect(wrapper.find('[data-agent-run]').attributes('disabled')).toBeDefined()
  })

  it('时间窗口「全部」发送 all，不发送后端不接受的 90d', async () => {
    api.agents.insights.mockResolvedValue(insightsWithAgent)
    api.agents.list.mockResolvedValue([agentRow])
    const { wrapper } = await mountWithApp(AgentFleet, {
      path: '/console/agents',
      routes: fleetRoutes,
      attachTo: document.body,
      stubs: { ...pageStubs, ...realSelectStubs }
    })
    await flushPromises()

    await pickSelectOption(selectTriggers(wrapper)[0], '全部')
    await flushPromises()
    expect(api.agents.insights).toHaveBeenLastCalledWith('testprj1', 'all')
  })

  it('继续上次会话只使用当前项目且会先校验会话仍存在', async () => {
    rememberLastThread('testprj1', 'th-last')
    api.agentThreads.get.mockResolvedValue({ id: 'th-last', title: '上次会话', tag_id: 'general', created_at: 't', updated_at: 't' })
    const { wrapper, router } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    const continueButton = wrapper.find('[data-fleet-continue]')
    expect(continueButton.exists()).toBe(true)
    await continueButton.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('agent-threads')
    expect(router.currentRoute.value.query.thread).toBe('th-last')
  })

  it('不读取其他项目保存的上次会话', async () => {
    rememberLastThread('other-project', 'th-other')
    api.agentThreads.get.mockResolvedValue({ id: 'th-other', title: '别的项目', tag_id: 'general', created_at: 't', updated_at: 't' })
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    expect(wrapper.find('[data-fleet-continue]').exists()).toBe(false)
    expect(api.agentThreads.get).not.toHaveBeenCalled()
  })

  it('新建助手向导收到当前项目的 MCP 与内置 Server 列表', async () => {
    api.mcpServers.list.mockResolvedValue({
      servers: [{ id: 'srv-1', name: '外部检索', transport: 'http', url: 'https://example.test/mcp', timeout_s: 30, enabled: true, tools_policy: {}, header_names: [], has_credential: false, created_at: 't', updated_at: 't' }],
      builtin: [{ name: 'simplebase', enabled: true, transport: 'http', url: '', tools: [] }]
    })
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    await wrapper.get('[data-fleet-create]').trigger('click')
    const builder = wrapper.get('[data-builder]')
    expect(builder.attributes('data-mcp')).toBe('外部检索')
    expect(builder.attributes('data-builtin')).toBe('simplebase')
  })

  it('运行按钮可发起 run', async () => {
    api.agents.insights.mockResolvedValue(insightsWithAgent)
    api.agents.list.mockResolvedValue([agentRow])
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    await wrapper.get('[data-fleet-view="list"]').trigger('click')
    await wrapper.get('[data-agent-row="ag-1"] [data-agent-run]').trigger('click')
    expect(wrapper.find('[data-page-modal]').exists()).toBe(true)
    await wrapper.get('[data-page-modal-close]').trigger('click')
    expect(wrapper.find('[data-page-modal]').exists()).toBe(false)
    await wrapper.get('[data-agent-row="ag-1"] [data-agent-run]').trigger('click')
    await wrapper.get('[data-page-modal] textarea').setValue('执行巡检')
    await wrapper.get('[data-fleet-launch-confirm]').trigger('click')
    await flushPromises()
    expect(api.agents.startRun).toHaveBeenCalledWith('testprj1', 'ag-1', { content: '执行巡检', stream: false })
  })

  it('空项目空态的按钮可打开新建向导，向导保存后刷新', async () => {
    const { wrapper } = await mountWithApp(AgentFleet, { path: '/console/agents', routes: fleetRoutes, stubs: pageStubs })
    await flushPromises()
    await wrapper.get('.empty-action').trigger('click')
    expect(wrapper.find('[data-builder]').exists()).toBe(true)
    await wrapper.get('[data-builder-saved]').trigger('click')
    await flushPromises()
    expect(api.agents.list).toHaveBeenCalledTimes(2)
    await wrapper.get('[data-builder-close]').trigger('click')
    expect(wrapper.find('[data-builder]').exists()).toBe(false)
  })
})
