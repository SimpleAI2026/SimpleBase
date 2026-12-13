// ACP 运行时前端：视图模型归一化 + 门户 / 详情 / 运行台的展示组件。
//
// 覆盖：agent-view 的字段归一化（camel / snake 双写）、工具调用组树、
// 护栏告警归一化、门户指标卡与消耗卡、助手卡、实时队列、
// 耗时直方图、MCP 工具树、运行内省栏、工具卡嵌套与 diff。
import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { uiStubs } from '@/test/helpers'
import {
  applyToolExtra,
  buildToolTree,
  capabilityFlags,
  formatDuration,
  formatTokenCount,
  identityModeOf,
  isRunSource,
  toAgentView,
  toGuardrailWarning,
  toGuardrails,
  toPercent,
  toRunView
} from '@/components/agent/agent-view'
import AgentStatTiles from '@/components/agent/fleet/AgentStatTiles.vue'
import AgentsSpendCard from '@/components/agent/fleet/AgentsSpendCard.vue'
import AgentCard from '@/components/agent/fleet/AgentCard.vue'
import RunningNowCard from '@/components/agent/fleet/RunningNowCard.vue'
import AgentDurationHistogram from '@/components/agent/detail/AgentDurationHistogram.vue'
import AgentMcpToolTree from '@/components/agent/detail/AgentMcpToolTree.vue'
import AgentRunRail from '@/components/agent/run/AgentRunRail.vue'
import AgentToolCard from '@/components/agent/AgentToolCard.vue'
import type { AgentRunStats, AgentToolCallCard } from '@/services/types/agent'

const stats: AgentRunStats = {
  total: 10,
  running: 2,
  queued: 1,
  completed: 6,
  failed: 1,
  canceled: 0
}

const mountWithStubs = (component: unknown, props: Record<string, unknown> = {}) =>
  mount(component as never, { props: props as never, global: { stubs: uiStubs } })

describe('agent-view：字段归一化', () => {
  it('运行行同时兼容 camel 与 snake 字段', () => {
    const snake = toRunView({
      id: 'run-1',
      thread_id: 'th-1',
      agent_id: 'ag-1',
      status: 'running',
      duration_ms: 1500,
      prompt_tokens: 100,
      completion_tokens: 50,
      source: 'cron',
      created_at: '2026-01-01T00:00:00Z'
    })
    expect(snake.threadId).toBe('th-1')
    expect(snake.agentId).toBe('ag-1')
    expect(snake.durationMs).toBe(1500)
    expect(snake.totalTokens).toBe(150)
    expect(snake.source).toBe('cron')
    expect(snake.createdAt).toBe('2026-01-01T00:00:00Z')

    const camel = toRunView({ id: 'run-2', threadId: 'th-2', agentId: 'ag-2', durationMs: 20 })
    expect(camel.threadId).toBe('th-2')
    expect(camel.durationMs).toBe(20)
  })

  it('助手行补齐身份模式、框架与护栏缺省', () => {
    const agent = toAgentView({ id: 'ag-1', name: 'SQL 助手', module: 'database' })
    expect(agent.identityMode).toBe('delegated')
    expect(agent.framework).toBe('codex-acp')
    expect(agent.guardrails.repeatWarn).toBe(4)
    expect(agent.guardrails.maxConcurrency).toBe(3)
    expect(agent.enabled).toBe(true)
  })

  it('护栏支持 guardrails_json 字符串', () => {
    const guardrails = toGuardrails(JSON.stringify({ repeat_warn: 6, repeat_pause: 12, max_concurrency: 5 }))
    expect(guardrails.repeatWarn).toBe(6)
    expect(guardrails.repeatPause).toBe(12)
    expect(guardrails.maxConcurrency).toBe(5)
    expect(guardrails.idleTimeoutSeconds).toBe(300)
  })

  it('身份模式与来源枚举判定', () => {
    expect(identityModeOf({ identity_mode: 'autonomous' })).toBe('autonomous')
    expect(identityModeOf({ identityMode: 'delegated' })).toBe('delegated')
    expect(isRunSource('collab')).toBe(true)
    expect(isRunSource('other')).toBe(false)
  })

  it('护栏告警帧归一化', () => {
    const warning = toGuardrailWarning({ kind: 'warn', count: 4, tool: 'read_schema' })
    expect(warning).toEqual({ kind: 'warn', count: 4, tool: 'read_schema' })
    expect(toGuardrailWarning({})).toBeNull()
  })

  it('能力缺省按引擎不可用处理（fail-closed）', () => {
    const flags = capabilityFlags({ protocolVersion: 4 })
    expect(flags.acpReady).toBe(false)
    expect(flags.llmConfigured).toBe(true)
    expect(capabilityFlags({ acpReady: true, protocolVersion: 4 }).acpReady).toBe(true)
  })

  it('格式化工具：耗时 / token / 百分比', () => {
    expect(formatDuration(0)).toBe('00:00')
    expect(formatDuration(102000)).toBe('01:42')
    expect(formatDuration(3725000)).toBe('1:02:05')
    expect(formatTokenCount(1200)).toBe('1.2K')
    expect(formatTokenCount(1840000)).toBe('1.84M')
    expect(toPercent(0.5)).toBe('50.0%')
  })
})

describe('工具调用组树与 SSE v4 扩展字段', () => {
  it('按 parent_call_id 把子调用挂到父调用下', () => {
    const tree = buildToolTree([
      { call_id: 'c1', name: 'subagent' },
      { call_id: 'c2', name: 'read_schema', parent_call_id: 'c1' },
      { call_id: 'c3', name: 'search_logs', parent_call_id: 'c1' },
      { call_id: 'c4', name: 'standalone' }
    ])
    expect(tree).toHaveLength(2)
    expect(tree[0].tool.name).toBe('subagent')
    expect(tree[0].children.map((node) => node.tool.name)).toEqual(['read_schema', 'search_logs'])
    expect(tree[1].tool.name).toBe('standalone')
  })

  it('工具结果带上子代理归属与文件变更', () => {
    const cards: AgentToolCallCard[] = [{ call_id: 'c1', name: 'write_file' }]
    applyToolExtra(cards, 'c1', {
      parentCallId: 'c0',
      diffs: [{ path: 'a.txt', kind: 'update', patch: '+x' }]
    })
    expect(cards[0].parent_call_id).toBe('c0')
    expect(cards[0].diffs?.[0].path).toBe('a.txt')
  })
})

describe('门户展示组件', () => {
  it('指标卡渲染 4 个指标与状态分段条', () => {
    const wrapper = mountWithStubs(AgentStatTiles, {
      stats,
      agentCount: 6,
      readyCount: 5,
      disabledCount: 1,
      delegatedCount: 2,
      successRate: 0.9,
      tokenTotal: 1840000,
      cachedTokens: 420000,
      promptTokens: 1100000,
      completionTokens: 320000,
      maxDurationMs: 102000,
      avgRunsPerDay: 20,
      period: '7d'
    })
    const text = wrapper.text()
    expect(text).toContain('6')
    expect(text).toContain('90.0%')
    expect(text).toContain('1.84M')
    expect(text).toContain('01:42')
    // 状态分段条：完成 / 运行 / 排队 / 失败 / 取消
    expect(wrapper.findAll('.bg-success').length).toBeGreaterThan(0)
    expect(text).toContain('窗口')
  })

  it('消耗卡默认只显示 token，配置单价才显示估算金额', () => {
    const rows = [
      { agentId: 'a1', name: 'sql-analyst', module: 'database', description: '', identityMode: 'delegated' as const, framework: 'codex-acp', enabled: true, runs: 3, active: 1, promptTokens: 100, completionTokens: 50, cachedTokens: 0, totalTokens: 150, avgDurationMs: 10, share: 0.6 }
    ]
    const tokenOnly = mountWithStubs(AgentsSpendCard, { rows })
    expect(tokenOnly.text()).toContain('150')
    expect(tokenOnly.text()).not.toContain('$')
    expect(tokenOnly.text()).toContain('未配置单价时只显示 token')

    const priced = mountWithStubs(AgentsSpendCard, { rows, pricePerMillion: 1000 })
    expect(priced.text()).toContain('$')
  })

  it('助手卡展示身份模式与占比，并抛出运行 / 设置事件', async () => {
    const wrapper = mountWithStubs(AgentCard, {
      agent: {
        agentId: 'a1',
        name: 'SQL 分析助手',
        module: 'database',
        description: '只读查询',
        identityMode: 'delegated',
        framework: 'codex-acp',
        enabled: true,
        runs: 4,
        active: 2,
        promptTokens: 10,
        completionTokens: 5,
        cachedTokens: 0,
        totalTokens: 15,
        avgDurationMs: 100,
        share: 0.42
      }
    })
    expect(wrapper.text()).toContain('SQL 分析助手')
    expect(wrapper.text()).toContain('委托')
    expect(wrapper.text()).toContain('42.0%')

    await wrapper.find('[data-agent-run]').trigger('click')
    await wrapper.find('[data-agent-settings]').trigger('click')
    expect(wrapper.emitted('run')).toBeTruthy()
    expect(wrapper.emitted('settings')).toBeTruthy()
  })

  it('实时队列渲染运行条目与空态', () => {
    const empty = mountWithStubs(RunningNowCard, { runs: [] })
    expect(empty.text()).toContain('当前没有排队或运行中的任务')

    const wrapper = mountWithStubs(RunningNowCard, {
      runs: [{ id: 'r1', title: '订单异常分析', agentId: 'a1', threadId: 't1', status: 'running', source: 'cron', initiatorId: '', model: '', durationMs: 18000, promptTokens: 0, completionTokens: 0, cachedTokens: 0, reasoningTokens: 0, totalTokens: 0, createdAt: '', errorCode: '' }]
    })
    expect(wrapper.text()).toContain('订单异常分析')
    expect(wrapper.text()).toContain('定时')
  })
})

describe('详情与运行台展示组件', () => {
  it('耗时直方图按计数渲染柱子', () => {
    const wrapper = mountWithStubs(AgentDurationHistogram, {
      buckets: [{ label: '<5s', count: 3 }, { label: '15s', count: 6 }]
    })
    expect(wrapper.text()).toContain('<5s')
    expect(wrapper.text()).toContain('15s')
    expect(wrapper.text()).toContain('6')
  })

  it('MCP 工具树标注只读与破坏性工具', () => {
    const wrapper = mountWithStubs(AgentMcpToolTree, {
      servers: [],
      builtin: [
        {
          name: 'simplebase',
          enabled: true,
          transport: 'http',
          url: '/mcp',
          tools: [
            { name: 'readonly_sql', read_only: true, destructive: false },
            { name: 'drop_table', read_only: false, destructive: true }
          ]
        }
      ]
    })
    expect(wrapper.text()).toContain('simplebase')
    expect(wrapper.text()).toContain('readonly_sql')
    expect(wrapper.find('[data-tool-readonly]').exists()).toBe(true)
    expect(wrapper.find('[data-tool-destructive]').exists()).toBe(true)
  })

  it('运行内省栏展示用量与护栏', () => {
    const wrapper = mountWithStubs(AgentRunRail, {
      run: {
        id: 'r1',
        title: '订单异常分析',
        agentId: 'a1',
        threadId: 'th-1',
        status: 'running',
        source: 'manual',
        initiatorId: 'u1',
        model: 'gpt-5.3-codex',
        durationMs: 32100,
        promptTokens: 12400,
        completionTokens: 1800,
        cachedTokens: 4000,
        reasoningTokens: 0,
        totalTokens: 14200,
        createdAt: '',
        errorCode: ''
      },
      agent: { id: 'a1', name: 'SQL 分析助手', module: 'database', description: '', identityMode: 'delegated', framework: 'codex-acp', guardrails: { repeatWarn: 4, repeatPause: 8, maxConcurrency: 3, idleTimeoutSeconds: 300, hardTimeoutSeconds: 1800 }, enabled: true },
      capabilities: { protocolVersion: 4, acpReady: true, llmConfigured: true, runtime: 'codex-acp' },
      warnings: [{ kind: 'warn', count: 4, tool: 'read_schema' }],
      history: [],
      threadId: 'th-1'
    })
    const text = wrapper.text()
    expect(text).toContain('gpt-5.3-codex')
    expect(text).toContain('12.4K')
    expect(text).toContain('read_schema')
    expect(text).toContain('委托')
  })

  it('工具卡渲染嵌套子调用、退出码与 diff', async () => {
    const wrapper = mountWithStubs(AgentToolCard, {
      tool: {
        call_id: 'c1',
        name: 'write_file',
        status: 'success',
        content: 'ok',
        exit_code: 1,
        diffs: [{ path: 'a.txt', kind: 'update', patch: '+line' }]
      },
      children: [
        {
          tool: { call_id: 'c2', name: 'read_schema', status: 'success', content: 'ok' },
          children: []
        }
      ]
    })
    // 完成的调用默认折叠：先展开再看详情
    await wrapper.find('[data-tool-summary]').trigger('click')
    const text = wrapper.text()
    expect(text).toContain('write_file')
    expect(text).toContain('退出码 1')
    expect(text).toContain('a.txt')
    expect(text).toContain('+line')
    // 子调用缩进渲染
    expect(text).toContain('read_schema')
  })
})
