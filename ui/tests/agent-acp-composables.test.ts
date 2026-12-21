// ACP 运行时前端：门户 / 运行流 / 详情 / 向导的数据层与关键表单。
//
// 覆盖：useAgentFleet（窗口汇总 + 助手合并 + 身份筛选）、useGlobalRunsFeed
// （筛选 + 防抖搜索 + 分页）、useAgentDetail（概览 / 运行记录 / 护栏保存 /
// 版本与引擎判定）、useAgentBuilder（5 步向导与保存），以及护栏表单与概览页签。
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { api, resetApiMocks } from '@/test/api-mock'
import { dialogTitle, inDialog, installJsdomPolyfills, mountDialog, realDialogStubs, uiStubs } from '@/test/helpers'
import { useAgentFleet } from '@/composables/useAgentFleet'
import { RUNS_POLL_MS, useGlobalRunsFeed } from '@/composables/useGlobalRunsFeed'
import { useAgentDetail } from '@/composables/useAgentDetail'
import { useAgentBuilder } from '@/composables/useAgentBuilder'
import AgentGuardrailsForm from '@/components/agent/detail/AgentGuardrailsForm.vue'
import AgentOverviewTab from '@/components/agent/detail/AgentOverviewTab.vue'
import AgentBuilderModal from '@/components/agent/fleet/AgentBuilderModal.vue'
import type { AgentOverview } from '@/services/types/agent'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

// 真实 reka 弹层（向导跑在 SbModal 里）需要的 jsdom 补齐；按 helper 约定在文件顶层调用一次。
installJsdomPolyfills()

// reka Select 在 jsdom 里要先点开弹层再点选项；这里换成原生 select 桩，只验证向导与状态机的接线。
const nativeSelectStubs = {
  Select: {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>'
  },
  SelectTrigger: { template: '<span class="select-trigger"><slot /></span>' },
  SelectValue: { template: '<span class="select-value" />' },
  SelectContent: { template: '<slot />' },
  SelectItem: { props: ['value'], template: '<option :value="value"><slot /></option>' }
}

const insightRow = {
  agentId: 'ag-1',
  name: 'SQL 分析助手',
  module: 'database',
  identityMode: 'delegated' as const,
  framework: 'codex-acp',
  totalTokens: 150
}

const insightsPayload = {
  period: '7d',
  stats: { total: 10, running: 2, queued: 1, completed: 6, failed: 1, canceled: 0 },
  agentCount: 2,
  tokens: 150,
  successRate: 0.6,
  agents: [insightRow]
}

const agentRow = {
  id: 'ag-1',
  name: 'SQL 分析助手',
  module: 'database',
  description: '只读查询',
  system_prompt: '',
  tool_ids: [],
  team_enabled: false,
  created_at: 't',
  updated_at: 't',
  identityMode: 'delegated' as const,
  framework: 'codex-acp',
  guardrails: { repeatWarn: 4, repeatPause: 8, maxConcurrency: 3, idleTimeoutSeconds: 300, hardTimeoutSeconds: 1800 }
}

const overviewPayload: AgentOverview = {
  agent: agentRow,
  stats: { total: 4, running: 1, queued: 0, completed: 3, failed: 0, canceled: 0 },
  runs: 4,
  tokens: 150,
  avgDurationMs: 1200,
  durations: [{ label: '<5s', count: 2 }],
  sources: [{ source: 'manual', count: 3 }],
  models: [{ model: 'gpt-5.3-codex', runs: 4, promptTokens: 100, completionTokens: 50, cachedTokens: 10 }]
}

beforeEach(() => {
  resetApiMocks()
})

afterEach(() => {
  vi.useRealTimers()
})

describe('useAgentFleet', () => {
  it('加载窗口统计与助手清单，并支持身份模式筛选', async () => {
    api.agents.insights.mockResolvedValue(insightsPayload)
    api.agents.list.mockResolvedValue([agentRow])
    const scope = effectScope()
    const fleet = scope.run(() => useAgentFleet({ projectId: () => 'p1' }))!

    await fleet.load()

    expect(api.agents.insights).toHaveBeenCalledWith('p1', '7d')
    expect(fleet.stats.value.total).toBe(10)
    expect(fleet.rows.value).toHaveLength(1)
    expect(fleet.rows.value[0].description).toBe('只读查询')

    fleet.identityFilter.value = 'autonomous'
    expect(fleet.filteredRows.value).toHaveLength(0)
    fleet.identityFilter.value = 'delegated'
    expect(fleet.filteredRows.value).toHaveLength(1)

    scope.stop()
  })
})

describe('useGlobalRunsFeed', () => {
  it('按筛选条件拉取运行流并分页', async () => {
    api.agents.runs.mockResolvedValue({
      runs: [
        {
          id: 'run-1',
          thread_id: 'th-1',
          agent_id: 'ag-1',
          status: 'running',
          duration_ms: 1000,
          prompt_tokens: 1,
          completion_tokens: 1,
          reasoning_tokens: 0,
          tool_calls: 0,
          source: 'manual',
          cachedTokens: 0,
          createdAt: '2026-01-01T00:00:00Z'
        }
      ],
      total: 45
    })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!

    await feed.load()
    expect(api.agents.runs).toHaveBeenCalledWith('p1', expect.objectContaining({ limit: 20, offset: 0 }))
    expect(feed.runs.value).toHaveLength(1)
    expect(feed.total.value).toBe(45)
    expect(feed.pageCount.value).toBe(3)

    scope.stop()
  })

  /** 受控的 api.agents.runs 响应：让测试能在「请求在途」时断言状态。 */
  function deferredRuns() {
    let resolve!: (value: unknown) => void
    const promise = new Promise((r) => { resolve = r })
    return { promise, resolve }
  }
  const wireRun = (id: string) => ({
    id, thread_id: 'th-1', agent_id: 'ag-1', status: 'completed', duration_ms: 1, prompt_tokens: 0,
    completion_tokens: 0, reasoning_tokens: 0, tool_calls: 0, source: 'manual', cachedTokens: 0,
    createdAt: '2026-01-01T00:00:00Z'
  })

  it('请求成功但没有记录时进入空态（回归 A-13：此前恒视为有数据，空表只剩表头）', async () => {
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!

    await feed.load()
    expect(feed.state.hasData.value).toBe(false)
    expect(feed.state.showEmpty.value).toBe(true)

    // 有记录 → 列表；搜索无匹配 → 回到空态；清空条件 → 列表恢复。
    api.agents.runs.mockResolvedValue({ runs: [wireRun('r1')], total: 1 })
    await feed.load()
    expect(feed.state.showEmpty.value).toBe(false)
    expect(feed.runs.value).toHaveLength(1)
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    feed.query.value = '没有的关键字'
    await feed.reload()
    expect(feed.state.showEmpty.value).toBe(true)
    expect(feed.runs.value).toHaveLength(0)
    api.agents.runs.mockResolvedValue({ runs: [wireRun('r1')], total: 1 })
    feed.query.value = ''
    await feed.reload()
    expect(feed.state.showEmpty.value).toBe(false)

    scope.stop()
  })

  it('空态下的轮询是静默的：不进入 pending、空态不闪；取回新记录后切到列表', async () => {
    vi.useFakeTimers()
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!
    await feed.load()
    expect(feed.state.showEmpty.value).toBe(true)

    const tick = deferredRuns()
    api.agents.runs.mockReturnValueOnce(tick.promise as never)
    feed.startPolling()
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)
    // 请求在途：不能进入 pending（否则空态会被换成不可见占位），空态保持可见。
    expect(api.agents.runs).toHaveBeenCalledTimes(2)
    expect(feed.state.pending.value).toBe(false)
    expect(feed.state.showEmpty.value).toBe(true)

    // 仍为空：什么都不变。
    tick.resolve({ runs: [], total: 0 })
    await vi.advanceTimersByTimeAsync(0)
    expect(feed.state.showEmpty.value).toBe(true)

    // 下一个周期取回记录：切换为列表。
    api.agents.runs.mockResolvedValueOnce({ runs: [wireRun('r2')], total: 1 })
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)
    expect(feed.state.showEmpty.value).toBe(false)
    expect(feed.state.hasData.value).toBe(true)
    expect(feed.runs.value.map((run) => run.id)).toEqual(['r2'])

    feed.stopPolling()
    scope.stop()
  })

  it('空态下的静默轮询失败时不弹错、不进入错误态', async () => {
    vi.useFakeTimers()
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!
    await feed.load()

    api.agents.runs.mockRejectedValueOnce(new Error('boom'))
    feed.startPolling()
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)
    expect(feed.state.showError.value).toBe(false)
    expect(feed.state.showEmpty.value).toBe(true)

    feed.stopPolling()
    scope.stop()
  })

  it('有数据时轮询仍走 state.run（刷新态），不走静默分支', async () => {
    vi.useFakeTimers()
    api.agents.runs.mockResolvedValue({ runs: [wireRun('r1')], total: 1 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!
    await feed.load()

    const tick = deferredRuns()
    api.agents.runs.mockReturnValueOnce(tick.promise as never)
    feed.startPolling()
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)
    expect(feed.state.pending.value).toBe(true)
    expect(feed.state.refreshing.value).toBe(true)

    tick.resolve({ runs: [], total: 0 })
    await vi.advanceTimersByTimeAsync(0)
    // 记录被清空后的这一次刷新结果走空态。
    expect(feed.state.showEmpty.value).toBe(true)

    feed.stopPolling()
    scope.stop()
  })

  it('静默轮询的结果在筛选条件变化或有前台加载在途时被丢弃', async () => {
    vi.useFakeTimers()
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!
    await feed.load()

    const stale = deferredRuns()
    const foreground = deferredRuns()
    api.agents.runs.mockReturnValueOnce(stale.promise as never)
    feed.startPolling()
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)

    // 轮询在途时用户切换了筛选：前台加载接管，旧的静默结果不能覆盖。
    api.agents.runs.mockReturnValueOnce(foreground.promise as never)
    feed.status.value = 'failed'
    await nextTick()
    expect(feed.state.pending.value).toBe(true)
    stale.resolve({ runs: [wireRun('stale')], total: 1 })
    await vi.advanceTimersByTimeAsync(0)
    expect(feed.runs.value).toHaveLength(0)

    // 前台加载在途时，新的 tick 直接跳过，不再发请求。
    const calls = api.agents.runs.mock.calls.length
    await vi.advanceTimersByTimeAsync(RUNS_POLL_MS)
    expect(feed.state.pending.value).toBe(true)
    expect(api.agents.runs.mock.calls.length).toBe(calls)

    foreground.resolve({ runs: [wireRun('fresh')], total: 1 })
    await vi.advanceTimersByTimeAsync(0)
    expect(feed.runs.value.map((run) => run.id)).toEqual(['fresh'])

    feed.stopPolling()
    scope.stop()
  })

  it('搜索输入 300ms 防抖后才生效', async () => {
    vi.useFakeTimers()
    api.agents.runs.mockResolvedValue({ runs: [], total: 0 })
    const scope = effectScope()
    const feed = scope.run(() => useGlobalRunsFeed({ projectId: () => 'p1' }))!

    feed.searchInput.value = '慢查询'
    await nextTick()
    vi.advanceTimersByTime(299)
    expect(api.agents.runs).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    await nextTick()
    expect(feed.query.value).toBe('慢查询')
    expect(api.agents.runs).toHaveBeenCalledWith('p1', expect.objectContaining({ q: '慢查询' }))

    scope.stop()
  })
})

describe('useAgentDetail', () => {
  it('加载概览与运行记录，并识别版本不匹配与引擎不可用', async () => {
    api.agents.overview.mockResolvedValue(overviewPayload)
    api.agents.runsForAgent.mockResolvedValue({ runs: [], total: 0 })
    api.agentThreads.capabilities.mockResolvedValue({ protocolVersion: 3, collaboration: true, maxTasks: 4, maxDepth: 2, maxInstruction: 2000, confirmPolicies: [], threadKinds: [] })

    const scope = effectScope()
    const detail = scope.run(() => useAgentDetail({ projectId: () => 'p1', agentId: () => 'ag-1' }))!

    await detail.loadAll()
    expect(detail.overview.value?.runs).toBe(4)
    expect(detail.agent.value?.name).toBe('SQL 分析助手')
    expect(detail.versionMismatch.value).toBe(true)
    expect(detail.engineUnavailable.value).toBe(true)

    scope.stop()
  })

  it('协议版本为 4 且引擎就绪时不阻断', async () => {
    api.agents.overview.mockResolvedValue(overviewPayload)
    api.agents.runsForAgent.mockResolvedValue({ runs: [], total: 0 })
    api.agentThreads.capabilities.mockResolvedValue({ protocolVersion: 4, collaboration: true, maxTasks: 4, maxDepth: 2, maxInstruction: 2000, confirmPolicies: [], threadKinds: [], acpReady: true, llmConfigured: true })

    const scope = effectScope()
    const detail = scope.run(() => useAgentDetail({ projectId: () => 'p1', agentId: () => 'ag-1' }))!

    await detail.loadAll()
    expect(detail.versionMismatch.value).toBe(false)
    expect(detail.engineUnavailable.value).toBe(false)

    scope.stop()
  })

  it('保存身份模式与护栏', async () => {
    api.agents.overview.mockResolvedValue(overviewPayload)
    api.agents.runsForAgent.mockResolvedValue({ runs: [], total: 0 })
    api.agentThreads.capabilities.mockResolvedValue({ protocolVersion: 4, collaboration: true, maxTasks: 4, maxDepth: 2, maxInstruction: 2000, confirmPolicies: [], threadKinds: [], acpReady: true, llmConfigured: true })
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)

    const scope = effectScope()
    const detail = scope.run(() => useAgentDetail({ projectId: () => 'p1', agentId: () => 'ag-1' }))!

    const ok = await detail.saveIdentityAndGuardrails({ identityMode: 'autonomous', guardrails: { repeatWarn: 6 } })
    expect(ok).toBe(true)
    expect(api.agents.updateIdentityAndGuardrails).toHaveBeenCalledWith('p1', 'ag-1', {
      identityMode: 'autonomous',
      guardrails: { repeatWarn: 6 }
    })

    scope.stop()
  })
})

describe('useAgentBuilder', () => {
  it('逐步校验：名称与模块未填时不能进入下一步', () => {
    const scope = effectScope()
    const builder = scope.run(() =>
      useAgentBuilder({ projectId: () => 'p1', modules: () => [], models: () => [] })
    )!

    expect(builder.canNext()).toBe(false)
    builder.form.name = '分析助手'
    builder.form.module = 'database'
    expect(builder.canNext()).toBe(true)
    builder.next()
    expect(builder.step.value).toBe('model')
    // 指令为空时不能继续
    expect(builder.canNext()).toBe(false)
    builder.form.instruction = '只读查询'
    builder.next()
    expect(builder.step.value).toBe('tools')
    builder.next()
    expect(builder.step.value).toBe('guardrails')
    builder.next()
    expect(builder.step.value).toBe('confirm')
    expect(builder.isLastStep.value).toBe(true)
    builder.prev()
    expect(builder.step.value).toBe('guardrails')

    scope.stop()
  })

  it('保存时先建助手再写身份与护栏', async () => {
    api.agents.create.mockResolvedValue(agentRow)
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)

    const scope = effectScope()
    const builder = scope.run(() =>
      useAgentBuilder({ projectId: () => 'p1', modules: () => [], models: () => [] })
    )!
    builder.form.name = '分析助手'
    builder.form.module = 'database'
    builder.form.instruction = '只读查询'
    builder.setIdentityMode('autonomous')

    const id = await builder.submit()
    expect(id).toBe('ag-1')
    expect(api.agents.create).toHaveBeenCalledWith('p1', expect.objectContaining({ name: '分析助手', module: 'database' }))
    expect(api.agents.updateIdentityAndGuardrails).toHaveBeenCalledWith('p1', 'ag-1', {
      identityMode: 'autonomous',
      guardrails: expect.objectContaining({ repeatWarn: 4 })
    })

    scope.stop()
  })
})

describe('护栏表单与概览页签', () => {
  it('护栏表单按当前值提交身份模式与阈值', async () => {
    const wrapper = mount(AgentGuardrailsForm, {
      props: {
        identityMode: 'delegated' as const,
        guardrails: { repeatWarn: 4, repeatPause: 8, maxConcurrency: 3, idleTimeoutSeconds: 300, hardTimeoutSeconds: 1800 }
      },
      global: { stubs: uiStubs }
    })

    const input = wrapper.find('#sb-guardrail-warn')
    await input.setValue('6')
    await wrapper.find('[data-guardrail-save]').trigger('click')

    const emitted = wrapper.emitted('save')
    expect(emitted).toBeTruthy()
    expect(emitted?.[0][0]).toMatchObject({
      identityMode: 'delegated',
      guardrails: expect.objectContaining({ repeatWarn: 6 })
    })
  })

  it('概览页签渲染指标、耗时分布与最近运行', () => {
    const wrapper = mount(AgentOverviewTab, {
      props: {
        overview: overviewPayload,
        recent: [
          {
            id: 'r1',
            title: '慢查询分析',
            agentId: 'ag-1',
            threadId: 'th-1',
            status: 'completed',
            source: 'manual',
            initiatorId: '',
            model: '',
            durationMs: 4200,
            promptTokens: 0,
            completionTokens: 0,
            cachedTokens: 0,
            reasoningTokens: 0,
            totalTokens: 0,
            createdAt: '',
            errorCode: ''
          }
        ]
      },
      global: { stubs: uiStubs }
    })
    const text = wrapper.text()
    expect(text).toContain('4')
    expect(text).toContain('慢查询分析')
    expect(text).toContain('00:04')
    expect(text).toContain('委托')
  })

  it('新建向导：第一步填名称与模块后可进入下一步', async () => {
    api.agents.create.mockResolvedValue(agentRow)
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)

    const wrapper = await mountDialog(AgentBuilderModal, {
      props: {
        open: true,
        projectId: 'p1',
        modules: [{ id: 'database', name: '数据库', description: '', default_tools: ['list_databases'], team_supported: true }],
        models: ['gpt-5.3-codex']
      },
      global: { stubs: { ...uiStubs, ...realDialogStubs, ...nativeSelectStubs } }
    })

    expect(dialogTitle()).toContain('新建助手')
    // 名称与模块都没填：下一步不可点
    expect(inDialog().find('[data-builder-next]').attributes('disabled')).toBeDefined()

    await inDialog().find('#sb-builder-name').setValue('分析助手')
    // 原生 select 桩：第一个是模块，第二个是身份模式
    await inDialog().findAll('select')[0].setValue('database')
    await nextTick()
    expect(inDialog().find('[data-builder-next]').attributes('disabled')).toBeUndefined()

    await inDialog().find('[data-builder-next]').trigger('click')
    await nextTick()
    // 第二步：模型与指令（指令框出现，身份步的名称框消失）
    expect(inDialog().find('#sb-builder-instruction').exists()).toBe(true)
    expect(inDialog().find('#sb-builder-name').exists()).toBe(false)

    wrapper.unmount()
  })
})
