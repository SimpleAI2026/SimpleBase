// 单 run 观测页：不再提供名不副实的「新建会话」入口，会话列表跳到工作台 query。
import { flushPromises } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { installJsdomPolyfills, mountWithApp } from '@/test/helpers'
import AgentRunView from '@/pages/AgentRunView.vue'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

installJsdomPolyfills()

const stubs = {
  ConversationView: { template: '<div data-conversation />' },
  AgentRunRail: { template: '<div data-run-rail />' },
  AgentCapabilityNotice: { template: '<div />' }
}

const routes = [
  { path: '/console/agents/:agentID/runs/:runID', name: 'agent-run-view', component: AgentRunView },
  { path: '/console/threads', name: 'agent-threads', component: { template: '<div data-threads />' } }
]

describe('AgentRunView 页面', () => {
  it('点击左栏会话进入工作台 query；不再暴露「新建会话」按钮', async () => {
    resetApiMocks()
    api.agentThreads.list.mockResolvedValue([{ id: 'th-1', title: '巡检会话', created_at: 't', updated_at: 't' }])
    api.agentThreads.messages.mockResolvedValue([{ id: 'm-1', role: 'assistant', content: '巡检完成', created_at: 't' }])
    const { wrapper, router } = await mountWithApp(AgentRunView, {
      path: '/console/agents/ag-1/runs/run-1',
      routes,
      stubs
    })
    await flushPromises()
    expect(wrapper.find('[data-runview-new-thread]').exists()).toBe(false)
    expect(wrapper.find('[data-runview-collab]').exists()).toBe(true)
    if (wrapper.find('[data-nav-expand]').exists()) {
      await wrapper.get('[data-nav-expand]').trigger('click')
    }
    if (wrapper.find('[data-runview-open-rail]').exists()) {
      await wrapper.get('[data-runview-open-rail]').trigger('click')
      await flushPromises()
    }

    await wrapper.get('[data-runview-collab]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/console/threads')

    await wrapper.get('[data-thread-id="th-1"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('agent-threads')
    expect(router.currentRoute.value.query.thread).toBe('th-1')
  })
})
