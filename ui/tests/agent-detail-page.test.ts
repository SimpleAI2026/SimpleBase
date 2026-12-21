// 助手详情页：运行引擎阻断与配置向导 MCP 数据传递。
import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { installJsdomPolyfills, mountWithApp } from '@/test/helpers'
import AgentDetail from '@/pages/AgentDetail.vue'
import { DEFAULT_GUARDRAILS } from '@/components/agent/agent-view'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

installJsdomPolyfills()

const builderStub = {
  props: ['open', 'agent', 'mcpServers', 'builtinServers'],
  emits: ['saved', 'update:open'],
  template: '<div v-if="open" data-detail-builder :data-mcp="mcpServers && mcpServers[0] ? mcpServers[0].name : \'\'" :data-builtin="builtinServers && builtinServers[0] ? builtinServers[0].name : \'\'"><button type="button" data-detail-builder-saved @click="$emit(\'saved\', \'ag-1\')">saved</button><button type="button" data-detail-builder-close @click="$emit(\'update:open\', false)">close</button></div>'
}

const stubs = {
  AgentBuilderModal: builderStub,
  AgentOverviewTab: { template: '<div />' },
  AgentRunsTab: { template: '<div />' },
  AgentTriggersTab: { template: '<div />' },
  AgentGuardrailsForm: { template: '<div />' },
  AgentMcpToolTree: { template: '<div />' },
  SbModal: { props: ['open'], template: '<div v-if="open" data-detail-modal><slot /></div>' }
}

const routes = [
  { path: '/console/agents/:agentID', name: 'agent-detail', component: AgentDetail },
  { path: '/console/agents', name: 'agents', component: { template: '<div />' } },
  { path: '/console/agents/:agentID/runs/:runID', name: 'agent-run-view', component: { template: '<div />' } }
]

beforeEach(() => resetApiMocks())

describe('AgentDetail 详情页', () => {
  it('明确不可用时禁用「运行」按钮', async () => {
    api.agentThreads.capabilities.mockResolvedValue({
      protocol_version: 4, acp_enabled: false, acp_ready: false, acp_detail: 'disabled',
      llm_configured: true, runtime: 'codex-acp'
    })
    const { wrapper } = await mountWithApp(AgentDetail, { path: '/console/agents/ag-1', routes, stubs })
    await flushPromises()
    expect(wrapper.get('[data-detail-run]').attributes('disabled')).toBeDefined()
  })

  it('配置向导收到 MCP 与内置 Server', async () => {
    api.mcpServers.list.mockResolvedValue({
      servers: [{ id: 'srv-1', name: '外部检索', transport: 'http', url: 'https://example.test/mcp', timeout_s: 30, enabled: true, tools_policy: {}, header_names: [], has_credential: false, created_at: 't', updated_at: 't' }],
      builtin: [{ name: 'simplebase', enabled: true, transport: 'http', url: '', tools: [] }]
    })
    const { wrapper } = await mountWithApp(AgentDetail, { path: '/console/agents/ag-1', routes, stubs })
    await flushPromises()
    await wrapper.get('[data-detail-configure]').trigger('click')
    const builder = wrapper.get('[data-detail-builder]')
    expect(builder.attributes('data-mcp')).toBe('外部检索')
    expect(builder.attributes('data-builtin')).toBe('simplebase')
    await wrapper.get('[data-detail-builder-close]').trigger('click')
    expect(wrapper.find('[data-detail-builder]').exists()).toBe(false)
  })

  it('就绪时可发起运行，并覆盖返回、状态筛选、保存护栏与保存助手回调', async () => {
    const { wrapper, router } = await mountWithApp(AgentDetail, { path: '/console/agents/ag-1', routes, stubs })
    await flushPromises()
    const vm = wrapper.vm as unknown as {
      onRunsStatus: (value: string) => void
      saveGuardrails: (payload: { identityMode: 'autonomous'; guardrails: typeof DEFAULT_GUARDRAILS }) => Promise<void>
      onAgentSaved: () => void
    }

    await wrapper.get('[data-detail-run]').trigger('click')
    await wrapper.get('[data-detail-modal] button').trigger('click')
    expect(wrapper.find('[data-detail-modal]').exists()).toBe(false)
    await wrapper.get('[data-detail-run]').trigger('click')
    await wrapper.get('[data-detail-modal] textarea').setValue('执行巡检')
    await wrapper.get('[data-detail-launch-confirm]').trigger('click')
    await flushPromises()
    expect(api.agents.startRun).toHaveBeenCalledWith('testprj1', 'ag-1', { content: '执行巡检', stream: false })

    vm.onRunsStatus('failed')
    await vm.saveGuardrails({ identityMode: 'autonomous', guardrails: { ...DEFAULT_GUARDRAILS } })
    vm.onAgentSaved()
    await flushPromises()
    await wrapper.get('[data-detail-back]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('agents')
  })
})
