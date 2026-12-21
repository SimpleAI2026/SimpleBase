import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { VueWrapper } from '@vue/test-utils'
import { toast } from 'vue-sonner'
import { setI18nLocale } from '@/locales'
import { useProjectStore } from '@/stores/project'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickText, installJsdomPolyfills, mountWithApp, openPopover, popoverEl, realPopoverStubs, sampleAgent } from '@/test/helpers'
import AgentWorkspace from '@/pages/AgentWorkspace.vue'
import type { AgentPlanDecision, AgentStreamHandlers, AgentTurn, ChatMsg } from '@/services/types'
import { readLastThread } from '@/utils/recent-thread'

const generalTag = {
  id: 'general', builtinKey: 'general', name: '通用', agentIds: ['ag-1', 'general', 'database', 'kv', 's3'], prompts: [],
  unavailableAgentIds: [], routingPrompt: '', threadKinds: ['chat', 'alert', 'statistics', 'scheduled'], version: 0
}

/** 一轮只派一个助手：Plan 帧 → 子 run 上下文 → 任务 running 帧（与 v3 SSE 帧序一致）。 */
function planOneAgent(agentId: string): AgentPlanDecision {
  return {
    action: 'create', goal: '处理请求', complexity: 'simple', steps: [],
    dispatches: [{ ref: 'd1', targetKind: 'agent', targetId: agentId, message: 'test', dependsOn: [], contextFrom: [], stepId: '', risk: 'read', expectedOutput: '' }],
    confirm: { required: false, reason: '', reasons: [], question: '', options: [], editable: true },
    progress: { percent: 0, note: '' },
    findings: [], unknowns: [], shouldSummarize: false
  }
}

function routeOneAgent(handlers: AgentStreamHandlers, agentId = 'ag-1') {
  handlers.onPlan?.({ turnId: 'turn-1', decision: planOneAgent(agentId), confirmRequired: false })
  handlers.onFrameContext?.({ runId: 'run-1', agentId })
  handlers.onTask?.({ taskId: 'turn-1-d1', ref: 'd1', agentId, runId: 'run-1', index: 1, total: 1, status: 'running' })
}

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

const interactionAgentStubs = {
  AgentComposer: {
    props: ['sending', 'mentionAgents', 'modelValue'],
    emits: ['send', 'stop', 'update:modelValue'],
    template:
      '<div class="ai"><button type="button" class="ai-stop" @click="$emit(\'stop\')">stop</button><slot /></div>'
  },
  ConversationView: {
    props: ['messages', 'sending'],
    template: '<div class="conv" />'
  },
  AgentWorkspaceSidebar: {
    props: ['tags', 'groupPages', 'section', 'threadId', 'runningThreadIds', 'pendingByGroup', 'pending', 'error'],
    emits: ['select-section', 'select-thread', 'create-tag', 'create-thread', 'load-more', 'rename-thread', 'remove-thread', 'edit-tag', 'archive-tag', 'add-members', 'create-member-agent', 'reload'],
    template: `
      <div class="ws">
        <button type="button" class="ws-create-thread" @click="$emit('create-thread', section)">新会话</button>
        <button type="button" class="ws-select-thread" @click="$emit('select-thread', firstThread, section)">pick</button>
        <button type="button" class="ws-create-tag" @click="$emit('create-tag')">新建标签</button>
      </div>
    `,
    computed: {
      firstThread(): string {
        const pages = (this as unknown as { groupPages: Record<string, { threads: { id: string }[] }>; section: string }).groupPages
        const page = pages ? pages[(this as unknown as { section: string }).section] : undefined
        return page && page.threads[0] ? page.threads[0].id : ''
      }
    }
  }
}


const agentStubs = {
  AgentComposer: {
    props: ['sending', 'mentionAgents', 'modelValue'],
    emits: ['send', 'stop', 'update:modelValue'],
    template: `
      <div class="ai-chat">
        <button type="button" class="ai-send" @click="$emit('send', 'hello', mentionAgents && mentionAgents[0] ? [{ agent_id: mentionAgents[0].id }] : [])">send</button>
        <button type="button" class="ai-blank" @click="$emit('send', '   ', [])">blank</button>
        <button type="button" class="ai-stop" @click="$emit('stop')">stop</button>
      </div>
    `
  },
  ConversationView: {
    props: ['messages', 'sending', 'canRetry'],
    emits: ['retry'],
    template: '<div class="conv" />'
  },
  AgentWorkspaceSidebar: {
    props: ['tags', 'groupPages', 'section', 'threadId', 'runningThreadIds', 'pendingByGroup', 'pending', 'error'],
    emits: ['select-section', 'select-thread', 'create-tag', 'create-thread', 'load-more', 'rename-thread', 'remove-thread', 'edit-tag', 'archive-tag', 'add-members', 'create-member-agent', 'reload'],
    template: `
      <div class="ws" :data-running-threads="runningThreadIds ? [...runningThreadIds].join(',') : ''" :data-section="section">
        <button type="button" class="ws-create-thread" @click="$emit('create-thread', section)">新会话</button>
        <button type="button" class="ws-select-thread" @click="$emit('select-thread', firstThread, section)">pick</button>
      </div>
    `,
    computed: {
      firstThread(): string {
        const self = this as unknown as {
          groupPages: Record<string, { threads: { id: string }[] }>
          section: string
        }
        const page = self.groupPages ? self.groupPages[self.section] : undefined
        return page && page.threads[0] ? page.threads[0].id : ''
      }
    }
  }
}


/**
 * 只桩输入区，保留真实的 ConversationView / 欢迎页：
 * 这两条用例验证的正是「消息流是否真的渲染出来」。
 */
const composerOnlyStubs = {
  AgentComposer: {
    props: ['sending', 'mentionAgents', 'modelValue', 'planHint', 'planning'],
    emits: ['send', 'stop', 'update:modelValue'],
    template: '<div class="ai"><button type="button" class="ai-send" @click="$emit(\'send\', \'hi\', [], [])">send</button></div>',
    methods: { focus: () => undefined }
  }
}

installJsdomPolyfills()

describe('AgentWorkspace (云助手)', () => {
  beforeEach(() => {
    setI18nLocale('zh-CN')
    resetApiMocks()
    api.agents.list.mockResolvedValue([sampleAgent])
    api.agents.modules.mockResolvedValue([
      { id: 'database', name: 'Database', description: 'd', default_tools: ['list_databases'], team_supported: false },
      { id: 's3', name: 'S3', description: 's', default_tools: ['list_objects'], team_supported: false }
    ])
    api.agentThreads.list.mockResolvedValue([{ id: 'th-1', title: 'T', created_at: 't', updated_at: 't' }])
    api.agentThreads.messages.mockResolvedValue([])
    // 分区制取数走 pageBy，默认分区为 #通用。
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-1', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    api.agentTags.list.mockResolvedValue([generalTag])
    // planv6.6 DC-5：定时摘要改来自 cronjobs（targetKind=agent）。
    api.cronjobs.list.mockResolvedValue([
      {
        id: 'sch-1',
        name: 'sch-1',
        description: '',
        targetKind: 'agent',
        agentId: 'ag-1',
        agentPrompt: 'p',
        scheduleKind: 'cron',
        cronExpr: '0 * * * *',
        funcFile: '',
        funcExport: '',
        inputJson: '{}',
        enabled: true,
        lastStatus: '',
        lastError: '',
        runCount: 0,
        targetMissing: false,
        createdAt: 't',
        updatedAt: 't'
      }
    ])
  })

  it('marks threads with active runs (incl. scheduled) and stops polling when idle', async () => {
    vi.useFakeTimers()
    try {
      api.agentThreads.active.mockResolvedValue([{ run_id: 'r-cron', agent_id: 'ag-1', thread_id: 'th-1' }])
      const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
      await flushPromises()
      expect(api.agentThreads.active).toHaveBeenCalledWith('testprj1')
      expect(wrapper.get('.ws').attributes('data-running-threads')).toBe('th-1')

      // 运行结束：下一轮轮询拿到空列表，转圈消失，之后不再轮询。
      api.agentThreads.active.mockResolvedValue([])
      await vi.advanceTimersByTimeAsync(3000)
      await flushPromises()
      expect(wrapper.get('.ws').attributes('data-running-threads')).toBe('')
      const calls = api.agentThreads.active.mock.calls.length
      await vi.advanceTimersByTimeAsync(10000)
      expect(api.agentThreads.active.mock.calls.length).toBe(calls)
      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('loads workspace sections and selects the first thread', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    expect(api.agentThreads.pageBy).toHaveBeenCalledWith('testprj1', expect.objectContaining({ tagId: 'general' }))
    const vm = wrapper.vm as unknown as { section: string; threadId: string }
    expect(vm.section).toBe('general')
    expect(vm.threadId).toBe('th-1')
    // 会话绑定助手的徽标在头部可见（planv6.7 AGC-NAV）。
    expect(wrapper.find('[data-thread-agent-badge]').exists()).toBe(true)
  })

  it('keeps the composer outside the scrollable message viewport', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    const viewport = wrapper.get('div.overflow-y-auto').element
    const region = viewport.closest('[data-slot="async-region"]')
    expect(region).not.toBeNull()
    expect(Array.from(region!.classList)).toEqual(expect.arrayContaining(['flex', 'flex-1', 'flex-col', 'min-h-0']))
    expect(wrapper.get('.ai').element.parentElement).toBe(region!.parentElement)
    wrapper.unmount()
  })

  it('renders the first message of an empty thread without refreshing', async () => {
    // planv6.0 §0.1 第 3 条回归：此前空会话的 SbAsyncRegion 停在 showEmpty，
    // ConversationView 从未挂载，发完第一条消息也看不到任何内容。
    api.agentThreads.messages.mockResolvedValue([])
    api.agentThreads.streamTurn.mockImplementation((_p: string, _t: string, _r: unknown, h: AgentStreamHandlers) => {
      routeOneAgent(h)
      h.onRun?.('run-1')
      h.onToken?.('第一条回复')
      h.onEnd?.()
      return { close: vi.fn() }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    // 空会话显示欢迎页
    expect(wrapper.text()).toContain('你好，我是')
    await wrapper.get('.ai-send').trigger('click')
    await flushPromises()
    // 消息立即可见，无需刷新或切换会话
    expect(wrapper.text()).toContain('第一条回复')
    expect(wrapper.text()).not.toContain('你好，我是')
    wrapper.unmount()
  })

  // planv6.0 前端简化 C3：锁定加载会话时各消息字段的映射（role/工具卡/错误/取消态）。
  it('maps persisted thread messages into chat bubbles with restored states', async () => {
    api.agents.list.mockResolvedValue([{ ...sampleAgent, id: 'ag-x', module: 's3' }])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-x', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    api.agentThreads.messages.mockResolvedValue([
      { id: 'm1', role: 'user', content: 'u', created_at: 't' },
      {
        id: 'm2', role: 'assistant', content: 'a', agent_id: 'ag-x',
        tool_calls: [{ name: 't', status: 'success' }], created_at: 't',
        run_status: 'canceled', error_code: 'E_TIMEOUT'
      },
      { id: 'm3', role: 'system', content: 's', created_at: 't' }
    ])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    await flushPromises()
    const vm = wrapper.vm as unknown as { chatMessages: Array<Record<string, unknown>> }
    expect(vm.chatMessages).toEqual([
      expect.objectContaining({ id: 'm1', role: 'user', content: 'u', error: undefined, canceled: false }),
      expect.objectContaining({
        id: 'm2', role: 'assistant', content: 'a', module: 's3', agentId: 'ag-x',
        toolCalls: [{ name: 't', status: 'success' }],
        // 现状：传入的是普通对象而非 Error，errorMessage 走 fallback 文案（按现状锁定）。
        error: '运行失败', canceled: true,
        // 未知错误码不给再执行入口。
        retryable: false, resumable: false
      }),
      expect.objectContaining({ id: 'm3', role: 'user', content: 's', error: undefined, canceled: false })
    ])
    wrapper.unmount()
  })

  // fix-agent-skill-rejection-and-plan-output F1/C1：固定助手会话展示 Plan 卡（历史重放）。
  it('固定助手会话：从历史重放 Plan 卡', async () => {
    api.agents.list.mockResolvedValue([{ ...sampleAgent, id: 'ag-x', module: 's3' }])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-x', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    api.agentThreads.messages.mockResolvedValue([
      { id: 'm1', role: 'user', content: '做个应用', created_at: 't' },
      { id: 'm2', role: 'assistant', content: '', agent_id: 'ag-x', created_at: 't',
        tool_calls: [{ name: 'plan', arguments: '{"action":"create","goal":"做个应用","complexity":"complex","steps":[{"id":"s1","title":"schema","status":"completed"}]}', content: '{"ok":true}' }] }
    ])
    api.agentThreads.runs.mockResolvedValue([])
    api.agentThreads.streamRun.mockImplementation((_p: string, _t: string, _r: unknown, h: AgentStreamHandlers) => {
      h.onRun?.('run-1', 'ag-x')
      h.onToken?.('阶段性结论')
      h.onEnd?.('stop')
      return { close: vi.fn() }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    await flushPromises()
    const card = wrapper.find('[data-thread-plan-card]')
    expect(card.exists()).toBe(true)
    expect(card.get('[data-plan-goal]').text()).toBe('做个应用')
    expect(card.get('[data-plan-step="s1"]').attributes('data-plan-step-status')).toBe('done')
    wrapper.unmount()
  })

  it('discards a stale response when the thread changed mid-flight', async () => {
    api.agentThreads.messages.mockImplementation(async (_p: string, id: string) => {
      if (id === 'slow') {
        await new Promise((r) => setTimeout(r, 20))
        return [{ id: 'm', role: 'user', content: 'old', created_at: 't' }]
      }
      return []
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    await flushPromises()
    const vm = wrapper.vm as unknown as {
      chatMessages: Array<Record<string, unknown>>
      loadThreadMessages: (id: string) => Promise<boolean>
      threadId: string
    }
    vm.threadId = 'slow'
    const stale = vm.loadThreadMessages('slow')
    vm.threadId = 'other'
    expect(await stale).toBe(false)
    expect(vm.chatMessages).toEqual([])
    wrapper.unmount()
  })

  it('fills the composer from a welcome prompt without sending', async () => {
    // planv6.0 §3.5：点提示词只写入输入框并聚焦，回车才发送。
    api.agentThreads.messages.mockResolvedValue([])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    const prompt = wrapper.findAll('button[data-prompt-index]')
    expect(prompt.length).toBeGreaterThan(0)
    const text = prompt[0].text()
    await prompt[0].trigger('click')
    await flushPromises()
    expect((wrapper.vm as unknown as { draft: string }).draft).toBe(text)
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('统计群图表动作只打开数据浏览页，不改草稿、不弹确认、不创建轮次', async () => {
    const statsTag = {
      ...generalTag,
      id: 'stats', builtinKey: 'stats', name: '统计',
      prompts: [{ id: 'stats-p1', title: '统计各表行数', content: '统计各表的行数。' }]
    }
    api.agentTags.list.mockResolvedValue([generalTag, statsTag])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-stats', title: '统计会话', tag_id: 'stats', dispatch_mode: 'collaborative', thread_kind: 'statistics', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper, router } = await mountWithApp(AgentWorkspace, {
      stubs: composerOnlyStubs,
      routes: [
        { path: '/', name: 'agents', component: { template: '<div />' } },
        { path: '/console/data', name: 'data-browser', component: { template: '<div>data</div>' } }
      ]
    })
    const vm = wrapper.vm as unknown as { selectSection: (id: string) => Promise<void>; draft: string; replaceDraftOpen: boolean }
    await vm.selectSection('stats')
    await flushPromises()
    expect(wrapper.find('[data-prompt-index="0"]').text()).toContain('统计各表的行数')
    const composer = wrapper.findComponent('.ai') as VueWrapper
    composer.vm.$emit('update:modelValue', '保留草稿')
    await flushPromises()

    await wrapper.get('[data-open-data-browser]').trigger('click')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('data-browser')
    expect(vm.draft).toBe('保留草稿')
    expect(vm.replaceDraftOpen).toBe(false)
    expect(api.agentThreads.streamTurn).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('asks before replacing a non-empty draft with a prompt (ConfirmAction, never window.confirm)', async () => {
    const windowConfirm = vi.spyOn(window, 'confirm').mockImplementation(() => true)
    try {
      api.agentThreads.pageBy.mockResolvedValue({
        threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-1', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }],
        next_cursor: ''
      })
      const confirmStub = {
        props: ['open', 'title', 'controlled'],
        emits: ['confirm', 'cancel', 'update:open'],
        template:
          '<div v-if="open" class="confirm-stub"><button type="button" class="confirm-ok" @click="$emit(\'confirm\')">ok</button><button type="button" class="confirm-cancel" @click="$emit(\'cancel\')">cancel</button></div>'
      }
      const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: { ...composerOnlyStubs, ConfirmAction: confirmStub } })
      await flushPromises()
      const vm = wrapper.vm as unknown as { draft: string; pickPrompt: (t: string) => void }
      const composer = () => wrapper.findComponent('.ai') as VueWrapper
      const setDraft = async (text: string) => {
        // draft 是 script setup 的 const 绑定，只能经 v-model 写入。
        composer().vm.$emit('update:modelValue', text)
        await flushPromises()
      }
      // 空草稿：直接填入，不弹确认。
      vm.pickPrompt('第一条')
      await flushPromises()
      expect(vm.draft).toBe('第一条')
      expect(wrapper.find('.confirm-stub').exists()).toBe(false)
      // 已有草稿：弹确认；取消保留草稿，确认才替换。
      await setDraft('我的草稿')
      vm.pickPrompt('第二条')
      await flushPromises()
      expect(wrapper.find('.confirm-stub').exists()).toBe(true)
      await wrapper.get('.confirm-cancel').trigger('click')
      await flushPromises()
      expect(vm.draft).toBe('我的草稿')
      expect(wrapper.find('.confirm-stub').exists()).toBe(false)
      vm.pickPrompt('第二条')
      await flushPromises()
      await wrapper.get('.confirm-ok').trigger('click')
      await flushPromises()
      expect(vm.draft).toBe('第二条')
      expect(windowConfirm).not.toHaveBeenCalled()
      wrapper.unmount()
    } finally {
      windowConfirm.mockRestore()
    }
  })

  it('shows the plan status bar on collaborative threads: mentions are hard constraints', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'ag-1', name: '数据库', module: 'database', builtin_key: 'database' },
      { ...sampleAgent, id: 'ag-2', name: '通用助手', module: 'general', builtin_key: 'general' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    await flushPromises()
    const composer = () => wrapper.findComponent('.ai') as VueWrapper
  const composerProps = () => composer().props() as unknown as { planHint?: string }
    expect(composerProps().planHint).toContain('分工由 Plan 决定')
    // 草稿里点名「数据库」：状态条提示本轮 @数据库（硬约束），不包含未点名的通用助手。
    composer().vm.$emit('update:modelValue', '@数据库 帮我查订单')
    await flushPromises()
    expect(composerProps().planHint).toContain('@数据库')
    expect(composerProps().planHint).not.toContain('@通用助手')
    wrapper.unmount()
  })

  // fix-agent-skill-rejection-and-plan-output（真实 run 观察）：协作会话的行内确认卡此前从未渲染，
  // 破坏性命令在群轮次里只能等到超时。
  it('协作会话：审批帧渲染行内确认卡，点确认调用 confirm 接口并移除卡片', async () => {
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    api.agentThreads.streamTurn.mockImplementation((_p: string, _t: string, _r: unknown, h: AgentStreamHandlers) => {
      h.onFrameContext?.({ runId: 'run-1', agentId: 'ag-1' })
      h.onConfirmationRequired?.('c1', ['site', 'publish'], '将执行破坏性命令：site publish')
      return { close: vi.fn() }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    await flushPromises()
    await wrapper.get('.ai-send').trigger('click')
    await flushPromises()
    const card = wrapper.find('[data-collab-confirm]')
    expect(card.exists()).toBe(true)
    expect(card.text()).toContain('将执行破坏性命令：site publish')
    const confirmBtn = card.findAll('button').find((b) => b.text() === '确认执行')
    expect(confirmBtn).toBeDefined()
    await confirmBtn!.trigger('click')
    await flushPromises()
    expect(api.agentThreads.confirm).toHaveBeenCalledWith(expect.any(String), 'run-1', 'c1', true)
    expect(wrapper.find('[data-collab-confirm]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps composer focus passthrough after removing header actions', async () => {
    // planv6.7 v2：头部「⋯」菜单已下线（会话操作全部收进左栏会话菜单）；
    // 这里只保留输入区的 focus / draft 透传回归。
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: composerOnlyStubs })
    const vm = wrapper.vm as unknown as { pickPrompt: (t: string) => void; draft: string }
    vm.pickPrompt('填进去')
    await flushPromises()
    expect(vm.draft).toBe('填进去')
    wrapper.unmount()
  })

  it('reloadThread reloads the current agent threads without a thread', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as { reloadThread: () => void; threadId: string }
    vm.reloadThread()
    await flushPromises()
    vm.threadId = ''
    vm.reloadThread()
    await flushPromises()
    wrapper.unmount()
  })

  it('resets the workspace section and threads when switching to a new project', async () => {
    const oldAgent = { ...sampleAgent, id: 'ag-old', builtin_key: 'general' }
    const newAgent = { ...sampleAgent, id: 'ag-new', builtin_key: 'general' }
    api.agents.list.mockImplementation((projectId: string) =>
      Promise.resolve([projectId === 'testprj1' ? oldAgent : newAgent])
    )
    api.agentThreads.pageBy.mockImplementation((_projectId: string, opts?: { tagId?: string }) =>
      Promise.resolve({
        threads: [{ id: `th-${opts?.tagId || 'general'}`, title: 'T', agent_id: 'ag-new', created_at: 't', updated_at: 't' }],
        next_cursor: ''
      })
    )
    const { wrapper, pinia } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as { section: string; tags: { id: string }[] }
    expect(vm.section).toBe('general')

    useProjectStore(pinia).setProject('newproj1', 'New')
    await flushPromises()

    // 分区制：切项目回到 #通用，标签与线程清空重载。
    expect(vm.section).toBe('general')
    expect(api.agentThreads.pageBy).toHaveBeenLastCalledWith('newproj1', expect.objectContaining({ tagId: 'general' }))
    wrapper.unmount()
  })

  it('loads an empty workspace when the new project has no agents', async () => {
    api.agents.list.mockImplementation((projectId: string) =>
      Promise.resolve(projectId === 'testprj1' ? [{ ...sampleAgent, id: 'ag-old' }] : [])
    )
    api.agentThreads.pageBy.mockImplementation((projectId: string) =>
      Promise.resolve(projectId === 'testprj1'
        ? { threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-old', created_at: 't', updated_at: 't' }], next_cursor: '' }
        : { threads: [], next_cursor: '' })
    )
    const { wrapper, pinia } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    useProjectStore(pinia).setProject('newproj1', 'New')
    await flushPromises()

    const vm = wrapper.vm as unknown as { agents: unknown[]; threadId: string; sectionThreads: unknown[] }
    expect(vm.agents).toEqual([])
    expect(vm.threadId).toBe('')
    expect(vm.sectionThreads).toEqual([])
    wrapper.unmount()
  })

  it('ignores an old project agent list that resolves after switching', async () => {
    let resolveOld!: (agents: Array<typeof sampleAgent>) => void
    const oldAgent = { ...sampleAgent, id: 'ag-old', builtin_key: 'general' }
    const newAgent = { ...sampleAgent, id: 'ag-new', builtin_key: 'general' }
    api.agents.list.mockImplementation((projectId: string) => {
      if (projectId === 'testprj1') {
        return new Promise<Array<typeof sampleAgent>>((resolve) => { resolveOld = resolve })
      }
      return Promise.resolve([newAgent])
    })
    const { wrapper, pinia } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    useProjectStore(pinia).setProject('newproj1', 'New')
    await flushPromises()
    resolveOld([oldAgent])
    await flushPromises()

    const vm = wrapper.vm as unknown as { agents: { id: string }[] }
    expect(vm.agents.map((agent) => agent.id)).toEqual(['ag-new'])
    wrapper.unmount()
  })

  it('keeps a separate thread list per section and reloads list after runs', async () => {
    // planv6.7 AGC-NAV：会话归属分区；切换分区换列表，run 结束刷新当前分区。
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'ag-1', name: 'Database', builtin_key: 'general' },
      { ...sampleAgent, id: 'ag-2', name: 'Logs', module: 'logs' }
    ])
    api.agentTags.list.mockResolvedValue([
      { id: 'tag-1', name: '报表', agentIds: ['ag-2'], prompts: [], version: 1 }
    ])
    api.agentThreads.pageBy.mockImplementation((_p: string, opts?: { tagId?: string }) =>
      Promise.resolve(
        opts?.tagId === 'tag-1'
          ? { threads: [{ id: 'th-2', title: '日志会话', agent_id: 'ag-2', tag_id: 'tag-1', created_at: 't', updated_at: 't' }], next_cursor: '' }
          : { threads: [{ id: 'th-1', title: '库会话', agent_id: 'ag-1', created_at: 't', updated_at: 't' }], next_cursor: '' }
      )
    )
    api.agentThreads.messages.mockResolvedValue([])

    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as {
      selectSection: (id: string) => Promise<void>
      section: string
      threadId: string
      sectionThreads: { id: string }[]
    }
    // 初始在 #通用
    expect(vm.section).toBe('general')
    expect(vm.threadId).toBe('th-1')

    await vm.selectSection('tag-1')
    await flushPromises()
    // 切到标签：会话换成该标签的
    expect(vm.section).toBe('tag-1')
    expect(vm.threadId).toBe('th-2')
    expect(vm.sectionThreads.map((t) => t.id)).toEqual(['th-2'])
    expect(api.agentThreads.pageBy).toHaveBeenLastCalledWith('testprj1', expect.objectContaining({ tagId: 'tag-1' }))
    // 重复选同分区不重复请求
    const calls = (api.agentThreads.pageBy as unknown as { mock: { calls: unknown[] } }).mock.calls.length
    await vm.selectSection('tag-1')
    expect((api.agentThreads.pageBy as unknown as { mock: { calls: unknown[] } }).mock.calls.length).toBe(calls)
    wrapper.unmount()
  })

  it('shows built-in names in both locales without changing their stored names or ids', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' },
      { ...sampleAgent, id: 's3', name: 'S3', module: 's3', builtin_key: 's3' },
      { ...sampleAgent, id: 'logs', name: 'Logs', module: 'logs', builtin_key: 'logs' },
      { ...sampleAgent, id: 'kv', name: '键值助手', module: 'kv', builtin_key: 'kv' },
      { ...sampleAgent, id: 'custom', name: '我的报表', module: 'database', builtin_key: '' }
    ])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as { agentNamesById: Record<string, string> }
    expect(vm.agentNamesById.database).toBe('数据库助手')
    expect(vm.agentNamesById.s3).toBe('对象存储助手')
    expect(vm.agentNamesById.logs).toBe('日志助手')
    expect(vm.agentNamesById.custom).toBe('我的报表')
    setI18nLocale('en-US')
    await flushPromises()
    const vmEn = wrapper.vm as unknown as { agentNamesById: Record<string, string> }
    expect(vmEn.agentNamesById.general).toBe('General Assistant')
    expect(vmEn.agentNamesById.database).toBe('Database Assistant')
    expect(vmEn.agentNamesById.s3).toBe('Object Storage Assistant')
    expect(vmEn.agentNamesById.logs).toBe('Logs Assistant')
    expect(vmEn.agentNamesById.kv).toBe('Key-Value Assistant')
    expect(vmEn.agentNamesById.custom).toBe('我的报表')
    expect(api.agents.patch).not.toHaveBeenCalled()
    expect((wrapper.vm as unknown as { agents: { id: string; name: string }[] }).agents[1]).toEqual(expect.objectContaining({ id: 'database', name: 'Database' }))
    wrapper.unmount()
    setI18nLocale('zh-CN')
  })

  it('sends @数据库 from a general thread without treating it as an agent or a skill', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@数据库 查询统计表')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    expect(api.agentThreads.pageBy).toHaveBeenCalledWith('testprj1', expect.objectContaining({ tagId: 'general' }))
    // @ 只点名助手；技能由后端按助手 module 决定，请求体不再携带 skills。
    // planv6.7 AGC-ROUTE：固定助手会话点名别的助手 → 按 mention 路由直接发送。
    expect(api.agentThreads.streamRun).toHaveBeenCalledWith('testprj1', 'general-thread', {
      content: '@数据库 查询统计表',
      mentions: [{ agent_id: 'general' }],
      module: 'general',
      stream: true
    }, expect.any(Object))
    wrapper.unmount()
  })

  it('routes to the mentioned agent directly instead of asking to switch', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@数据库助手 查询统计表')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    // planv6.7 AGC-ROUTE：不再弹「切换助手」条，点名即按 mention 发送。
    expect(api.agentThreads.streamRun).toHaveBeenCalled()
    expect(wrapper.find('[data-agent-switch]').exists()).toBe(false)
    expect((wrapper.vm as unknown as { draft: string }).draft).toBe('')
    wrapper.unmount()
  })

  it('keeps legacy @Database mentions as agent targets after translating the display name', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@Database 查询统计表')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    // 旧名 @Database 仍解析到数据库助手（mention 匹配兼容 legacy 名）。
    expect(api.agentThreads.streamRun).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the routed mention after changing locale with an existing mention draft', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({ threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }], next_cursor: '' })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@数据库助手 查询统计表')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    expect(api.agentThreads.streamRun).toHaveBeenCalled()
    setI18nLocale('en-US')
    await flushPromises()
    expect(api.agentThreads.streamRun).toHaveBeenCalledTimes(1)
    expect((wrapper.vm as unknown as { draft: string }).draft).toBe('')
    wrapper.unmount()
    setI18nLocale('zh-CN')
  })

  it('routes @KV助手 to the kv built-in agent without requiring a custom agent named that', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'kv', name: '键值助手', module: 'kv', builtin_key: 'kv', tool_ids: [] }
    ])
    api.agentThreads.pageBy.mockResolvedValue({ threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }], next_cursor: '' })
    api.agents.modules.mockResolvedValue([{ id: 'kv', name: 'KV', description: '', default_tools: [], team_supported: false }])
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@KV助手 查询缓存')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    // planv6.7 AGC-ROUTE：@KV助手 直接按 mention 路由发送到键值助手。
    expect(api.agentThreads.streamRun).toHaveBeenCalledWith('testprj1', 'general-thread', expect.objectContaining({
      mentions: [{ agent_id: 'kv' }]
    }), expect.any(Object))
    wrapper.unmount()
  })

  it('does not silently send only the first of multiple mentioned agents', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@通用助手 @数据库助手 分析统计表')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    expect((wrapper.vm as unknown as { draft: string }).draft).toContain('@数据库助手')
    wrapper.unmount()
  })

  it('shows the same writable hint for CLI-only assistants', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'kv', name: '键值助手', module: 'kv', builtin_key: 'kv', tool_ids: [] }
    ])
    api.agents.modules.mockResolvedValue([
      { id: 'kv', name: 'Key-Value', description: '', default_tools: [], team_supported: false }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-kv', title: 'KV', agent_id: 'kv', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as { toolsHint: string }
    expect(vm.toolsHint).toContain('工具可读写')
    expect(vm.toolsHint).not.toContain('工具只读')
    wrapper.unmount()
  })

  it('explains why a previously seeded CLI assistant or sandbox assistant cannot run after capability shutdown', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'kv', name: '键值助手', module: 'kv', builtin_key: 'kv', tool_ids: [] },
      { ...sampleAgent, id: 'sandbox', name: '沙盒助手', module: 'sandbox', builtin_key: 'sandbox', tool_ids: ['sandbox_exec'] }
    ])
    api.agents.modules.mockResolvedValue([
      { id: 'general', name: 'General', description: '', default_tools: [], team_supported: false },
      { id: 'sandbox', name: 'Sandbox', description: '', default_tools: [], team_supported: false, sandbox_available: false }
    ])
    // 分区制：#通用 里放两条固定不同助手的线程。
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [
        { id: 'kv-thread', title: 'kv', agent_id: 'kv', created_at: 't', updated_at: 't' },
        { id: 'sandbox-thread', title: 'sandbox', agent_id: 'sandbox', created_at: 't', updated_at: 't' }
      ],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as { selectThread: (id: string) => Promise<void>; onSend: (text: string, mentions: { agent_id: string }[]) => Promise<void>; draft: string }
    await vm.selectThread('kv-thread')
    await flushPromises()
    expect(wrapper.text()).toContain('需启用 CLI 技能')
    vm.draft = '查询缓存'
    await vm.onSend('查询缓存', [])
    await flushPromises()
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    expect(vm.draft).toBe('查询缓存')
    await vm.selectThread('sandbox-thread')
    await flushPromises()
    expect(wrapper.text()).toContain('云沙盒不可用')
    vm.draft = '运行脚本'
    await vm.onSend('运行脚本', [])
    await flushPromises()
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('routes a specialist draft mentioning another agent directly', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' },
      { ...sampleAgent, id: 'kv', name: 'KV助手', module: 'kv', builtin_key: 'kv' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'database-thread', title: 'db', agent_id: 'database', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await wrapper.get('textarea').setValue('@KV助手 查询缓存')
    await wrapper.get('textarea').trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    // planv6.7 AGC-ROUTE：点名即路由，不再要求切换。
    expect(api.agentThreads.streamRun).toHaveBeenCalledWith('testprj1', 'database-thread', expect.objectContaining({
      mentions: [{ agent_id: 'kv' }]
    }), expect.any(Object))
    expect((wrapper.vm as unknown as { draft: string }).draft).toBe('')
    wrapper.unmount()
  })

  it('does not auto-create a thread when the section is empty', async () => {
    api.agents.list.mockResolvedValue([{ ...sampleAgent, id: 'ag-9', builtin_key: 'general' }])
    api.agentThreads.pageBy.mockResolvedValue({ threads: [], next_cursor: '' })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    // planv6.7 AGC-NAV-5：分区无会话展示空态总览，不自动建会话。
    expect(api.agentThreads.create).not.toHaveBeenCalled()
    const vm = wrapper.vm as unknown as { threadId: string }
    expect(vm.threadId).toBe('')
    wrapper.unmount()
  })

  it('sends a stream message, stops it, and starts a new thread', async () => {
    const close = vi.fn()
    api.agentThreads.streamTurn.mockImplementation((_p: string, _t: string, _r: unknown, h: AgentStreamHandlers) => {
      routeOneAgent(h)
      h.onRun?.('run-1')
      h.onToken?.('A')
      h.onEnd?.()
      return { close }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await wrapper.get('.ai-send').trigger('click')
    await flushPromises()
    expect(api.agentThreads.streamTurn).toHaveBeenCalled()
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    await wrapper.get('.ai-stop').trigger('click')
    await clickText(wrapper, '新会话')
    await flushPromises()
    expect(api.agentThreads.create).toHaveBeenCalled()
  })

  it('shows empty-state and reloads on project change', async () => {
    api.agents.list.mockResolvedValueOnce([])
    const { wrapper, pinia } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    // 分区制：无助手时默认通用分区空态文案可见。
    expect(wrapper.text()).toContain('通用')
    api.agents.list.mockResolvedValue([sampleAgent])
    useProjectStore(pinia).setProject('other-proj')
    await flushPromises()
    expect(api.agents.list.mock.calls.length).toBeGreaterThan(1)
  })

  it('handles list load errors', async () => {
    api.agents.list.mockRejectedValueOnce(new Error('agents'))
    await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    expect(toast.error).toHaveBeenCalledWith('agents')
  })

  it('allows sandbox module and shows sandbox hint when available', async () => {
    api.agents.modules.mockResolvedValue([
      { id: 'sandbox', name: 'Sandbox', description: 'isolated sandbox', default_tools: ['sandbox_exec', 'sandbox_shell', 'sandbox_read_file', 'sandbox_write_file'], team_supported: false, sandbox_available: true }
    ])
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, tool_ids: ['sandbox_exec', 'sandbox_shell'] }
    ])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    const vm = wrapper.vm as Record<string, any>
    expect(vm.toolsHint).toContain('沙盒命令在云端隔离环境执行')
    expect(vm.toolsHint).toContain('@Database')
    wrapper.unmount()
  })

  it('reports unavailable model options and swallows failed background thread refresh', async () => {
    api.agents.models.mockRejectedValueOnce(new Error('model-options-offline'))
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('model-options-offline')
    const vm = wrapper.vm as Record<string, any>
    expect(vm.modelOptions).toEqual([])

    // planv6.7：后台刷新失败静默（下一次动作会重新拉列表）。
    api.agentThreads.pageBy.mockRejectedValueOnce(new Error('thread-refresh-offline'))
    vm.refreshThreadsForAgent()
    await flushPromises()
    expect(toast.error).not.toHaveBeenCalledWith('thread-refresh-offline')
  })

  it('manages threads, restores URL selection, and sends selected model', async () => {
    api.agentThreads.pageBy.mockResolvedValue({ threads: [
      { id: 'th-1', title: '旧会话', agent_id: 'ag-1', created_at: 't', updated_at: 't' },
      { id: 'th-2', title: '选中会话', agent_id: 'ag-1', created_at: 't', updated_at: 't' }
    ], next_cursor: '' })
    const { wrapper, router } = await mountWithApp(AgentWorkspace, { stubs: agentStubs, path: '/?thread=th-2' })
    await flushPromises()
    const vm = wrapper.vm as Record<string, any>
    expect(vm.threadId).toBe('th-2')
    expect(readLastThread('testprj1')).toBe('th-2')
    await vm.selectThread('th-1')
    await flushPromises()
    expect(router.currentRoute.value.query.thread).toBe('th-1')
    await vm.renameThread('th-1', '新标题')
    expect(api.agentThreads.rename).toHaveBeenCalledWith(expect.anything(), 'th-1', '新标题')
    await vm.removeThread('th-1')
    expect(api.agentThreads.remove).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('恢复 ?tag= 对应群和群内会话', async () => {
    const alertTag = { ...generalTag, id: 'alerts', builtinKey: 'alerts', name: '告警' }
    api.agentTags.list.mockResolvedValue([generalTag, alertTag])
    api.agentThreads.pageBy.mockImplementation((_projectId: string, opts?: { tagId?: string }) =>
      Promise.resolve({
        threads: opts?.tagId === 'alerts'
          ? [{ id: 'th-alert', title: '告警会话', agent_id: 'ag-1', tag_id: 'alerts', created_at: 't', updated_at: 't' }]
          : [],
        next_cursor: ''
      })
    )
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs, path: '/?tag=alerts' })
    await flushPromises()
    const vm = wrapper.vm as unknown as { section: string; threadId: string }
    expect(vm.section).toBe('alerts')
    expect(vm.threadId).toBe('th-alert')
    expect(api.agentThreads.pageBy).toHaveBeenCalledWith('testprj1', expect.objectContaining({ tagId: 'alerts' }))
    wrapper.unmount()
  })

  it('深链目标会话属于其他群时先切群再选中', async () => {
    const alertTag = { ...generalTag, id: 'alerts', builtinKey: 'alerts', name: '告警' }
    api.agentTags.list.mockResolvedValue([generalTag, alertTag])
    api.agentThreads.pageBy.mockResolvedValue({ threads: [], next_cursor: '' })
    api.agentThreads.get.mockResolvedValue({
      id: 'th-alert', title: '告警会话', tag_id: 'alerts', created_at: 't', updated_at: 't'
    })
    api.agentThreads.messages.mockResolvedValue([])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs, path: '/?thread=th-alert' })
    await flushPromises()
    const vm = wrapper.vm as unknown as { section: string; threadId: string }
    expect(api.agentThreads.get).toHaveBeenCalledWith('testprj1', 'th-alert')
    expect(vm.section).toBe('alerts')
    expect(vm.threadId).toBe('th-alert')
    wrapper.unmount()
  })

  it('matches duplicate tool names by call id in a collaborative turn', async () => {
    let handlers: AgentStreamHandlers = {}
    api.agentThreads.streamTurn.mockImplementation((_p: string, _t: string, _r: unknown, h: AgentStreamHandlers) => {
      handlers = h
      return { close: vi.fn() }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as Record<string, any>
    await vm.onSend('查库', [{ agent_id: 'ag-1' }])
    routeOneAgent(handlers)
    handlers.onRun?.('run-1')
    handlers.onThinking?.(2000, 'thinking')
    handlers.onToolStart?.('list_databases', 'c1')
    handlers.onToolStart?.('list_databases', 'c2')
    handlers.onToolResult?.('list_databases', 'second', 'c2', 20)
    handlers.onToolResult?.('list_databases', 'first', 'c1', 10)
    expect(vm.chatMessages[1].toolCalls.map((card: { content: string }) => card.content)).toEqual(['first', 'second'])
    handlers.onError?.(new Error('retry failed'))
    expect(toast.error).toHaveBeenCalledWith('retry failed')
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
  })

  it('covers thread errors and safe retry guards', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as Record<string, any>
    api.agentThreads.pageBy.mockRejectedValueOnce(new Error('page-error'))
    vm.sectionCursor = 't'
    vm.loadMoreSectionThreads()
    await flushPromises()
    api.agentThreads.rename.mockRejectedValueOnce(new Error('rename-error'))
    await vm.renameThread('t', 'x')
    expect(toast.error).toHaveBeenCalledWith('rename-error')
    api.agentThreads.remove.mockRejectedValueOnce(new Error('remove-error'))
    await vm.removeThread('th-1')
    expect(toast.error).toHaveBeenCalledWith('remove-error')
    await vm.selectThread('')
    api.agentThreads.messages.mockRejectedValueOnce(new Error('messages-error'))
    await vm.selectThread('broken')
    expect(api.agentThreads.messages).not.toHaveBeenCalledWith('testprj1', 'broken')
    await vm.selectThread(vm.threadId)
    expect(toast.error).toHaveBeenCalledWith('messages-error')
    // 无失败 run 时重试是安全的空操作（BUG-03）。
    vm.failedRunId = ''
    vm.retryLast()
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    // 分区制：删除当前会话后分区还有别的线程 → 切到首条而非自动建会话。
    api.agentThreads.remove.mockResolvedValueOnce(undefined)
    await vm.removeThread('broken')
    expect(api.agentThreads.create).not.toHaveBeenCalled()
  })

  it('shows writable hint when active agent has no sandbox tools', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    const vm = wrapper.vm as Record<string, any>
    expect(vm.toolsHint).toContain('工具可读写')
    expect(vm.toolsHint).not.toContain('工具只读')
  })

  it('AgentWorkspace empty-state is safe without agents', async () => {
    api.agents.list.mockResolvedValueOnce([])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: interactionAgentStubs })
    await flushPromises()
    // 分区空态渲染不报错即可（planv6.7 AGC-NAV-5）。
    expect(wrapper.find('.ws').exists()).toBe(true)
    wrapper.unmount()
  })


  it('AgentWorkspace surfaces non-Error failures from list and thread loading', async () => {
    api.agentThreads.pageBy.mockResolvedValue({ threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-1', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }], next_cursor: '' })
    const { wrapper } = await mountWithApp(AgentWorkspace)
    const vm = wrapper.vm as unknown as {
      loadModules: () => Promise<void>
      loadAgents: () => Promise<void>
      loadSectionThreads: () => Promise<void>
      selectThread: (id: string) => Promise<void>
      resetThread: () => Promise<void>
    }
    api.agents.modules.mockRejectedValueOnce('mods')
    await vm.loadModules()
    api.agents.list.mockRejectedValueOnce('agents')
    await vm.loadAgents()
    api.agentThreads.pageBy.mockRejectedValueOnce('threads')
    await vm.loadSectionThreads()
    api.agentThreads.messages.mockRejectedValueOnce('msgs')
    await vm.selectThread('th-x')
    api.agentThreads.create.mockRejectedValueOnce('th')
    await vm.resetThread()
    wrapper.unmount()
  })

  it('covers extended AgentWorkspace helpers', async () => {
    const agents = mount(AgentWorkspace, {
      global: { plugins: [createPinia()], stubs: { default: true } },
      shallow: true
    })
    await flushPromises()
    const avm = agents.vm as any
    await avm.bootstrap?.()
    await avm.selectThread?.('th')
    await avm.loadModules?.()
    await avm.loadAgents?.()
    api.agents.list.mockRejectedValueOnce(new Error('x'))
    await avm.loadAgents?.()
    await avm.loadThreads?.()
    await avm.resetThread?.()
    avm.onStop?.()
    api.agentThreads.streamRun.mockReturnValue({ close: vi.fn() })
    await avm.onSend?.('hi', [{ agent_id: 'a' }])
    agents.unmount()
  })

  it('does not render a manual chat or plan mode switch', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace)
    await flushPromises()
    expect(wrapper.find('[data-chat-plan-mode]').exists()).toBe(false)
    expect(wrapper.find('[data-plan-progress]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps built-in and custom group actions visible and opens both menus', async () => {
    const tags = [
      generalTag,
      { ...generalTag, id: 'alerts', builtinKey: 'alerts', name: '告警' },
      { ...generalTag, id: 'stats', builtinKey: 'stats', name: '统计' },
      { ...generalTag, id: 'scheduled', builtinKey: 'scheduled', name: '定时' },
      { ...generalTag, id: 'custom', builtinKey: undefined, name: '自定义' }
    ]
    api.agentTags.list.mockResolvedValue(tags)
    // 群行的「+」「⋯」是真实 Popover：菜单内容 teleport 到 body，打开前不存在
    const { wrapper } = await mountWithApp(AgentWorkspace, { attachTo: document.body, stubs: realPopoverStubs })
    await flushPromises()
    for (const tag of tags) {
      for (const action of ['add', 'more']) {
        const button = wrapper.get(`[data-sidebar-group-${action}="${tag.id}"]`)
        expect(button.classes()).not.toContain('opacity-0')
        expect(button.classes()).not.toContain('invisible')
        expect(button.classes()).not.toContain('hidden')
        expect(button.classes().some((name) => name.includes('group-hover'))).toBe(false)
      }
    }
    expect(popoverEl('[data-group-add-existing="general"]')).toBeNull()
    await openPopover(wrapper, '[data-sidebar-group-add="general"]')
    expect(popoverEl('[data-group-add-existing="general"]')).not.toBeNull()
    expect(popoverEl('[data-group-create-agent="general"]')).not.toBeNull()
    await wrapper.get('[data-sidebar-group-add="general"]').trigger('click')
    await flushPromises()
    await openPopover(wrapper, '[data-sidebar-group-more="general"]')
    expect(popoverEl('[data-slot="popover-content"]')?.textContent).toContain('群设置')
    wrapper.unmount()
  })

  it('reveals thread actions on row hover or focus and preserves the menu', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { attachTo: document.body, stubs: realPopoverStubs })
    await flushPromises()
    const button = wrapper.get('[data-sidebar-thread-more="th-1"]')
    expect(button.classes()).toEqual(expect.arrayContaining([
      'flex', 'invisible', 'group-hover:visible', 'group-focus-within:visible'
    ]))
    expect(button.classes()).not.toContain('hidden')
    expect(button.classes()).not.toContain('group-hover:flex')
    await openPopover(wrapper, '[data-sidebar-thread-more="th-1"]')
    expect(popoverEl('[data-slot="popover-content"]')?.textContent).toContain('重命名会话')
    expect(popoverEl('[data-slot="popover-content"]')?.textContent).toContain('归档会话')
    wrapper.unmount()
  })

  it('starts home prompts as a collaborative thread in #通用', async () => {
    sessionStorage.clear()
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs, path: '/?starter=jd' })
    await flushPromises()
    expect(api.agentThreads.create).toHaveBeenCalledWith('testprj1', {
      title: '仿 JD 购物商城', tagId: 'general', dispatchMode: 'collaborative', threadKind: 'chat', source: 'starter'
    })
    expect(api.agentThreads.streamTurn).toHaveBeenCalledWith('testprj1', 'th-1', expect.objectContaining({
      content: expect.any(String), mentions: [], threadKind: 'chat'
    }), expect.any(Object))
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('运行引擎明确不可用时 starter 不建会话，并显示同一阻断原因', async () => {
    sessionStorage.clear()
    api.agentThreads.capabilities.mockResolvedValue({
      protocol_version: 4,
      acp_enabled: false,
      acp_ready: false,
      acp_detail: 'disabled',
      llm_configured: true,
      runtime: 'codex-acp'
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs, path: '/?starter=jd' })
    await flushPromises()
    expect(api.agentThreads.create).not.toHaveBeenCalled()
    expect(api.agentThreads.streamTurn).not.toHaveBeenCalled()
    expect(wrapper.find('[data-starter-error]').exists()).toBe(true)
    expect(wrapper.find('[data-starter-error]').text()).toContain('未启用运行引擎')
    wrapper.unmount()
  })

})


describe('AgentWorkspace conversation cleanup', () => {
  beforeEach(() => {
    setI18nLocale('zh-CN')
    resetApiMocks()
    api.agents.list.mockResolvedValue([sampleAgent])
    api.agents.modules.mockResolvedValue([
      { id: 'database', name: 'Database', description: 'd', default_tools: ['list_databases'], team_supported: false }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: 'T', agent_id: 'ag-1', tag_id: 'general', dispatch_mode: 'collaborative', thread_kind: 'chat', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    api.agentTags.list.mockResolvedValue([generalTag])
    api.agentThreads.messages.mockResolvedValue([])
    api.cronjobs.list.mockResolvedValue([])
  })

  it('tracks and resolves a pending confirmation in a collaborative turn', async () => {
    let handlers: AgentStreamHandlers = {}
    api.agentThreads.streamTurn.mockImplementation((_project: string, _thread: string, _body: unknown, next: AgentStreamHandlers) => {
      handlers = next
      return { close: vi.fn() }
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    const vm = wrapper.vm as unknown as {
      collab: { confirmationList: { value: { callId: string }[] } }
      onSend: (text: string, mentions: { agent_id: string }[]) => Promise<void>
    }
    await vm.onSend('hello', [])
    routeOneAgent(handlers)
    handlers.onRun?.('run-1')
    handlers.onConfirmationRequired?.('call-1', ['site', 'publish'], 'confirm')
    expect(vm.collab.confirmationList.value[0]?.callId).toBe('call-1')
    handlers.onConfirmationResolved?.('call-1', true)
    expect(vm.collab.confirmationList.value).toEqual([])
    wrapper.unmount()
  })

  it('sends multiple mentioned agents in a group thread through /turns', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' },
      { ...sampleAgent, id: 's3', name: 'S3', module: 's3', builtin_key: 's3' }
    ])
    // 群会话：服务端把 auto 读成 collaborative，这里直接给新形态。
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [
        {
          id: 'group-thread',
          title: '协作会话',
          tag_id: 'g1',
          dispatch_mode: 'collaborative',
          thread_kind: 'chat',
          created_at: 't',
          updated_at: 't'
        }
      ],
      next_cursor: ''
    })
    api.agentTags.list.mockResolvedValue([
      {
        id: 'g1',
        name: '协作群',
        agentIds: ['general', 'database', 's3'],
        prompts: [],
        unavailableAgentIds: [],
        routingPrompt: '',
        threadKinds: ['chat'],
        version: 1
      }
    ])
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    const vm = wrapper.vm as unknown as {
      selectSection: (id: string) => Promise<void>
      onSend: (text: string, mentions: { agent_id: string }[]) => Promise<void>
    }
    await vm.selectSection('g1')
    await vm.onSend('核对订单和文件', [{ agent_id: 'database' }, { agent_id: 's3' }])
    await flushPromises()
    // v2：多目标走协作轮次，而不是 /runs 的单助手通道。
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    expect(api.agentThreads.streamTurn).toHaveBeenCalledWith(
      'testprj1',
      'group-thread',
      expect.objectContaining({
        content: '核对订单和文件',
        mentions: [
          { kind: 'agent', id: 'database' },
          { kind: 'agent', id: 's3' }
        ]
      }),
      expect.any(Object)
    )
    wrapper.unmount()
  })

  it('rejects multiple mentions in a fixed-agent legacy thread', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'legacy-thread', title: '老会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    const vm = wrapper.vm as unknown as {
      onSend: (text: string, mentions: { agent_id: string }[]) => Promise<void>
    }
    await vm.onSend('两个助手一起看', [{ agent_id: 'general' }, { agent_id: 'database' }])
    await flushPromises()
    // /runs 只支持单目标：明确拒绝，不静默只发第一个。
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()
    expect(api.agentThreads.streamTurn).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('复杂计划默认展开，风险显示本地化文案', async () => {
    api.agents.list.mockResolvedValue([{ ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'group-thread', title: '协作会话', tag_id: 'g1', dispatch_mode: 'collaborative', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: { AgentComposer: agentStubs.AgentComposer } })
    const vm = wrapper.vm as unknown as { collab: { turn: { value: unknown }; syncTasks: (tasks: unknown[]) => void } }
    const decision = planOneAgent('database')
    decision.complexity = 'complex'
    decision.steps = [{ id: 's1', title: '核对', status: 'in_progress', note: '' }]
    decision.dispatches[0].risk = 'destructive'
    decision.dispatches[0].stepId = 's1'
    vm.collab.turn.value = {
      id: 'turn-1', threadId: 'group-thread', status: 'running', version: 1, createdAt: 't', updatedAt: 't',
      tasks: [], lastEventSeq: 0,
      plan: { version: 1, confirmState: '', replans: 0, decision }
    }
    vm.collab.syncTasks([{
      id: 'turn-1-d1', turnId: 'turn-1', seq: 1, targetKind: 'agent', targetId: 'database',
      instruction: '核对订单', status: 'running', attempt: 0, dependsOn: [], stepId: 's1', risk: 'destructive',
      version: 1, createdAt: 't'
    }])
    await flushPromises()
    // complex 计划不折叠：任务明细直接可见。
    expect(wrapper.get('[data-agent-plan-card]').attributes('data-plan-collapsed')).toBe('false')
    expect(wrapper.find('[data-plan-toggle]').exists()).toBe(false)
    const risk = wrapper.get('[data-dispatch-risk="destructive"]')
    expect(risk.text()).toBe('破坏性操作')
    // 计划卡文字不小于 12px（text-xs），不再有 10px 硬编码。
    expect(wrapper.get('[data-agent-plan-card]').html()).not.toContain('text-[10px]')
    wrapper.unmount()
  })

  it('shows the plan card for a collaborative turn', async () => {
    api.agents.list.mockResolvedValue([
      { ...sampleAgent, id: 'general', name: '通用助手', module: 'general', builtin_key: 'general' },
      { ...sampleAgent, id: 'database', name: 'Database', module: 'database', builtin_key: 'database' }
    ])
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [
        {
          id: 'group-thread',
          title: '协作会话',
          tag_id: 'g1',
          dispatch_mode: 'collaborative',
          created_at: 't',
          updated_at: 't'
        }
      ],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: { AgentComposer: agentStubs.AgentComposer } })
    const vm = wrapper.vm as unknown as {
      collab: {
        turn: { value: unknown }
        syncTasks: (tasks: unknown[]) => void
      }
    }
    const tasks = [
      {
        id: 't1', turnId: 'turn-1', seq: 1, targetKind: 'agent', targetId: 'database',
        instruction: '核对订单', status: 'running', attempt: 0, dependsOn: [], version: 1, createdAt: 't'
      },
      {
        id: 't2', turnId: 'turn-1', seq: 2, targetKind: 'human', targetId: 'u1',
        instruction: '确认异常', status: 'waiting_human', assigneeId: 'u1', attempt: 0,
        dependsOn: [], version: 1, createdAt: 't'
      }
    ]
    vm.collab.turn.value = {
      id: 'turn-1', threadId: 'group-thread', status: 'running', version: 1, createdAt: 't', updatedAt: 't',
      tasks: [], lastEventSeq: 0,
      plan: { version: 3, confirmState: 'approved', replans: 0, decision: { ...planOneAgent('database'), goal: '核对订单与异常' } }
    }
    vm.collab.syncTasks(tasks)
    await flushPromises()
    expect(wrapper.find('[data-agent-plan-card]').exists()).toBe(true)
    expect(wrapper.get('[data-plan-goal]').text()).toBe('核对订单与异常')
    // 简单计划默认折叠：先看单行摘要，展开后才显示任务明细。
    expect(wrapper.get('[data-agent-plan-card]').attributes('data-plan-collapsed')).toBe('true')
    expect(wrapper.findAll('[data-dispatch-step]')).toHaveLength(0)
    await wrapper.get('[data-plan-toggle]').trigger('click')
    expect(wrapper.get('[data-agent-plan-card]').attributes('data-plan-collapsed')).toBe('false')
    expect(wrapper.findAll('[data-dispatch-step]')).toHaveLength(2)
    expect(wrapper.find('[data-agent-human-task]').exists()).toBe(true)
    // 卡片头：群成员叠放头像 + 「N 位成员」+ 进度摘要。
    expect(wrapper.find('[data-thread-group-badge]').exists()).toBe(true)
    expect(wrapper.findAll('[data-thread-group-badge] [data-group-avatar]')).toHaveLength(2)
    expect(wrapper.get('[data-thread-group-badge]').text()).toContain('2 位成员')
    // 左栏群行同样叠放成员头像（最多 3 个）。
    expect(wrapper.findAll('[data-sidebar-group] [data-group-avatars] [data-group-avatar]').length).toBeGreaterThan(0)
    // 气泡上方的「来自 Plan」引用（hover 看该助手收到的指令）。
    vm.collab.syncTasks([{ ...tasks[0], status: 'completed' }])
    await flushPromises()
    wrapper.unmount()
  })

  it('failed turn shows 继续本轮 and calls action=resume', async () => {
    const failedTurn = {
      id: 'turn-1', threadId: 'th-1', status: 'failed' as const, errorCode: 'replan_budget_exhausted',
      version: 1, createdAt: 't', updatedAt: 't', tasks: [], lastEventSeq: 0
    }
    api.agentTurns.get.mockResolvedValue(failedTurn)
    api.agentTurns.act.mockResolvedValue({ ...failedTurn, status: 'running' as const })
    api.agentThreads.turns.mockResolvedValue([failedTurn])
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    const vm = wrapper.vm as unknown as {
      collab: { refresh: (id: string) => Promise<unknown> }
    }
    await vm.collab.refresh('turn-1')
    await flushPromises()
    // spec console-ui：提示 MUST 按 error_code 给出可读原因，不是统一文案。
    const notice = wrapper.get('[data-turn-resumable-text]').text()
    expect(notice).toContain('再规划次数已用完')
    expect(notice).not.toContain('本轮中断或失败')
    const btn = wrapper.find('[data-resume-turn]')
    expect(btn.exists()).toBe(true)
    // 失败提示还给出「新建会话」入口（spec：继续 / 重试 / 新建会话）。
    expect(wrapper.find('[data-new-thread-from-failure]').exists()).toBe(true)
    await btn.trigger('click')
    await flushPromises()
    expect(api.agentTurns.act).toHaveBeenCalledWith('testprj1', 'turn-1', { action: 'resume' })
    wrapper.unmount()
  })

  it('协作超时气泡按轮次状态恢复，不使用空的单助手 runId', async () => {
    const failedTurn: AgentTurn = {
      id: 'turn-1', threadId: 'th-1', status: 'failed', version: 1,
      createdAt: 't', updatedAt: 't', tasks: [], lastEventSeq: 0
    }
    api.agentTurns.act.mockResolvedValue({ ...failedTurn, status: 'running' })
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    const vm = wrapper.vm as unknown as {
      chatMessages: ChatMsg[]
      collab: { turn: { value: AgentTurn | null }; running: { value: boolean }; syncTasks: (tasks: AgentTurn['tasks']) => void }
      canRetry: boolean
      canContinue: boolean
      retryLast: () => void
      continueLast: () => void
    }
    vm.chatMessages = [{ role: 'assistant', content: '', error: '运行失败: 模型响应超时', errorCode: 'llm_timeout', retryable: true, resumable: true }]
    vm.collab.turn.value = failedTurn
    await flushPromises()
    expect(vm.canRetry).toBe(true)
    expect(vm.canContinue).toBe(true)
    vm.continueLast()
    await flushPromises()
    expect(api.agentTurns.act).toHaveBeenCalledWith('testprj1', 'turn-1', { action: 'resume' })
    expect(api.agentThreads.streamRun).not.toHaveBeenCalled()

    const waiting: AgentTurn = {
      ...failedTurn,
      status: 'waiting_human',
      tasks: [{
        id: 'human-1', turnId: 'turn-1', seq: 1, targetKind: 'human', targetId: 'user:u1',
        instruction: '接管', status: 'waiting_human', attempt: 0, dependsOn: [], version: 1, createdAt: 't'
      }]
    }
    vm.collab.turn.value = waiting
    vm.collab.running.value = false
    vm.collab.syncTasks(waiting.tasks)
    vm.retryLast()
    await flushPromises()
    expect(api.agentTurns.reply).toHaveBeenCalledWith('testprj1', 'human-1', {
      outcome: 'continue', text: undefined, expectedVersion: 1
    })
    wrapper.unmount()
  })

  it('expands the workspace nav by default when no thread is selected on narrow screens', async () => {
    api.agentThreads.pageBy.mockResolvedValue({ threads: [], next_cursor: '' })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await flushPromises()
    expect(wrapper.find('[data-nav-expand]').exists()).toBe(false)
    expect((wrapper.get('[data-workspace-nav]').element as HTMLElement).style.display).not.toBe('none')
    wrapper.unmount()
  })

  it('collapses the workspace nav after picking a thread on narrow screens and expands on demand', async () => {
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'general-thread', title: '通用会话', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar }
    })
    await flushPromises()
    // jsdom 的 matchMedia 恒 false → isDesktop=false，即窄屏语义；初始化自动选中首会话后收起（异步取数，轮询等待）
    await vi.waitFor(() => {
      expect(wrapper.find('[data-nav-expand]').exists()).toBe(true)
    })
    expect((wrapper.get('[data-workspace-nav]').element as HTMLElement).style.display).toBe('none')
    // 展开导航可再次选择会话，选择后重新收起，对话区不被长列表顶到下方
    await wrapper.get('[data-nav-expand]').trigger('click')
    expect((wrapper.get('[data-workspace-nav]').element as HTMLElement).style.display).not.toBe('none')
    expect(wrapper.find('[data-nav-expand]').exists()).toBe(false)
    await wrapper.get('.ws-select-thread').trigger('click')
    await vi.waitFor(() => {
      expect(wrapper.find('[data-nav-expand]').exists()).toBe(true)
    })
    expect((wrapper.get('[data-workspace-nav]').element as HTMLElement).style.display).toBe('none')
    wrapper.unmount()
  })

  it('starts with the nav collapsed when deep-linked into a thread on narrow screens', async () => {
    api.agentThreads.pageBy.mockResolvedValue({
      threads: [{ id: 'th-1', title: '会话一', agent_id: 'general', created_at: 't', updated_at: 't' }],
      next_cursor: ''
    })
    const { wrapper } = await mountWithApp(AgentWorkspace, {
      stubs: { ConversationView: agentStubs.ConversationView, AgentWorkspaceSidebar: agentStubs.AgentWorkspaceSidebar },
      path: '/?thread=th-1'
    })
    await flushPromises()
    expect(wrapper.find('[data-nav-expand]').exists()).toBe(true)
    expect((wrapper.get('[data-workspace-nav]').element as HTMLElement).style.display).toBe('none')
    wrapper.unmount()
  })

  it('工作台用 flex 壳分配高度，无提示时输入区仍在同一对话卡内', async () => {
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    const shell = wrapper.get('[data-workspace-shell]')
    expect(shell.classes()).toEqual(expect.arrayContaining(['flex', 'flex-col', 'min-h-0']))
    expect(shell.classes().join(' ')).toContain('--agent-tabs-offset')
    const grid = shell.get('.grid')
    expect(grid.classes()).toEqual(expect.arrayContaining(['min-h-0', 'flex-1']))
    expect(wrapper.find('[data-agent-engine-unknown]').exists()).toBe(false)
    expect(wrapper.find('.ai-chat').exists()).toBe(true)
    wrapper.unmount()
  })

  it.each([
    ['unknown', () => api.agentThreads.capabilities.mockRejectedValueOnce(new Error('offline')), '[data-agent-engine-unknown]'],
    ['blocked', () => api.agentThreads.capabilities.mockResolvedValueOnce({
      protocol_version: 4, acp_enabled: false, acp_ready: false, acp_detail: 'disabled',
      llm_configured: true, runtime: 'codex-acp'
    }), '[data-agent-engine-unavailable]']
  ])('能力提示为 %s 时仍保留整屏 flex 布局和输入区', async (_name, arrange, selector) => {
    arrange()
    const { wrapper } = await mountWithApp(AgentWorkspace, { stubs: agentStubs })
    await flushPromises()
    await vi.waitFor(() => expect(wrapper.find(selector).exists()).toBe(true))
    expect(wrapper.find('[data-workspace-shell]').exists()).toBe(true)
    expect(wrapper.find('.ai-chat').exists()).toBe(true)
    wrapper.unmount()
  })
})
