// 首页样例确认 → 真实路由 → 云助手工作台消费 starter 的端到端组件集成。
import { flushPromises } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { installJsdomPolyfills, mountWithApp } from '@/test/helpers'
import { useAuthStore } from '@/stores/auth'
import Home from '@/pages/Home.vue'
import AgentWorkspace from '@/pages/AgentWorkspace.vue'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

installJsdomPolyfills()

const homeStubs = {
  HomeDemo: { template: '<div data-home-demo />' },
  LocaleSelect: { template: '<div />' },
  LoginModal: { template: '<div />' },
  StarterLaunchModal: {
    props: ['open', 'templateId'],
    emits: ['update:open', 'confirm'],
    template: `
      <div v-if="open" data-starter-modal>
        <button type="button" data-starter-confirm @click="$emit('confirm', { name: '集成测试项目', engine: 'duckdb' })">confirm</button>
      </div>
    `
  }
}

const workspaceStubs = {
  AgentComposer: {
    props: ['sending', 'mentionAgents', 'modelValue'],
    emits: ['send', 'stop', 'update:modelValue'],
    template: '<div class="ai-chat" />'
  },
  ConversationView: {
    props: ['messages', 'sending', 'canRetry'],
    emits: ['retry'],
    template: '<div class="conv" />'
  },
  AgentWorkspaceSidebar: {
    props: ['tags', 'groupPages', 'section', 'threadId', 'runningThreadIds', 'pendingByGroup', 'pending', 'error'],
    emits: ['select-section', 'select-thread', 'create-tag', 'create-thread', 'load-more', 'rename-thread', 'remove-thread', 'edit-tag', 'archive-tag', 'add-members', 'create-member-agent', 'reload'],
    template: '<div class="ws" />'
  }
}

const Host = { template: '<router-view />' }

describe('首页 starter → 云助手工作台', () => {
  it('确认样例后进入工作台并自动创建协作会话、发送种子提示词', async () => {
    resetApiMocks()
    api.agentThreads.pageBy.mockResolvedValue({ threads: [], next_cursor: '' })
    api.agentTags.list.mockResolvedValue([{
      id: 'general', builtinKey: 'general', name: '通用', agentIds: [], prompts: [],
      unavailableAgentIds: [], routingPrompt: '', threadKinds: ['chat', 'alert', 'statistics', 'scheduled'], version: 0
    }])

    const routes = [
      { path: '/', name: 'home', component: Home },
      { path: '/console/agents', name: 'agents', component: { template: '<div />' } },
      { path: '/console/threads', name: 'agent-threads', component: AgentWorkspace },
      { path: '/console/threads/:threadID', name: 'agent-thread', component: AgentWorkspace }
    ]
    const { wrapper, router, pinia } = await mountWithApp(Host, {
      routes,
      path: '/',
      stubs: { ...homeStubs, ...workspaceStubs }
    })
    await flushPromises()

    useAuthStore(pinia).apiKey = 'test-key'
    await wrapper.get('[data-starter="jd"]').trigger('click')
    await wrapper.get('[data-starter-confirm]').trigger('click')
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('agent-threads'))
    await flushPromises()

    expect(api.projects.create).toHaveBeenCalledTimes(1)
    expect(api.agentThreads.create).toHaveBeenCalledWith('p-new', expect.objectContaining({
      tagId: 'general', dispatchMode: 'collaborative', threadKind: 'chat', source: 'starter'
    }))
    expect(api.agentThreads.streamTurn).toHaveBeenCalledWith('p-new', expect.any(String), expect.objectContaining({
      content: expect.any(String), mentions: [], threadKind: 'chat'
    }), expect.any(Object))
  })
})
