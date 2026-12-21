// 文件说明：agent-fleet-contract.test.ts — 助手页数据层与视图归一化的契约测试。
//
// 覆盖两层：
//   1) useAgentFleet：验证 GET /agents/insights 聚合与助手列表本地化名称、身份筛选；
//   2) components/agent/agent-view 的归一化函数：camel / snake 双命名兜底与格式化。
import { effectScope } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { api, resetApiMocks } from '@/test/api-mock'
import { setI18nLocale } from '@/locales'
import { useAgentFleet } from '@/composables/useAgentFleet'
import {
  capabilityFlags,
  formatDuration,
  formatTokenCount,
  identityModeOf,
  isRunSource,
  toAgentView,
  toGuardrails,
  toPercent,
  toRunView
} from '@/components/agent/agent-view'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

const insights = {
  period: '7d',
  stats: { total: 3, running: 1, queued: 0, completed: 2, failed: 0, canceled: 0 },
  agentCount: 2,
  tokens: 100,
  successRate: 0.9,
  agents: [
    { agentId: 'ag-1', name: 'Database', module: 'database', identityMode: 'autonomous' as const, framework: 'codex-acp', totalTokens: 100 },
    { agentId: 'ag-2', name: 'B', module: 'logs', identityMode: 'delegated' as const, framework: 'codex-acp', totalTokens: 0 }
  ]
}

describe('useAgentFleet 助手页数据层', () => {
  beforeEach(() => {
    resetApiMocks()
    setI18nLocale('zh-CN')
    api.agents.insights.mockResolvedValue(insights)
    api.agents.list.mockResolvedValue([
      { id: 'ag-1', name: 'Database', builtin_key: 'database', module: 'database', description: 'd1', identity_mode: 'autonomous' },
      { id: 'ag-2', name: 'B', module: 'logs', description: 'd2', identity_mode: 'delegated' }
    ])
  })

  it('加载窗口统计与助手清单，统一本地化内置助手名并按身份模式筛选', async () => {
    const scope = effectScope()
    let fleet!: ReturnType<typeof useAgentFleet>
    scope.run(() => {
      fleet = useAgentFleet({ projectId: () => 'p1' })
    })
    await fleet.load()
    expect(api.agents.insights).toHaveBeenCalledWith('p1', '7d')
    expect(fleet.stats.value.total).toBe(3)
    expect(fleet.tokenTotal.value).toBe(100)
    expect(fleet.agentCount.value).toBe(2)
    expect(fleet.successRate.value).toBe(0.9)
    expect(fleet.rows.value[0]).toEqual({
      agentId: 'ag-1',
      name: '数据库助手',
      module: 'database',
      builtinKey: 'database',
      description: 'd1',
      identityMode: 'autonomous',
      framework: 'codex-acp',
      enabled: true
    })
    setI18nLocale('en-US')
    expect(fleet.rows.value[0].name).toBe('Database Assistant')
    setI18nLocale('zh-CN')

    fleet.identityFilter.value = 'delegated'
    expect(fleet.filteredRows.value.map((row) => row.agentId)).toEqual(['ag-2'])
    scope.stop()
  })

  it('没有项目时直接返回，不发请求', async () => {
    const scope = effectScope()
    let fleet!: ReturnType<typeof useAgentFleet>
    scope.run(() => {
      fleet = useAgentFleet({ projectId: () => '' })
    })
    await fleet.load()
    expect(api.agents.insights).not.toHaveBeenCalled()
    scope.stop()
  })

  it('窗口切换重新加载', async () => {
    const scope = effectScope()
    let fleet!: ReturnType<typeof useAgentFleet>
    scope.run(() => {
      fleet = useAgentFleet({ projectId: () => 'p1' })
    })
    await fleet.load()
    const calls = api.agents.insights.mock.calls.length
    fleet.period.value = '30d'
    await vi.waitFor(() => expect(api.agents.insights.mock.calls.length).toBeGreaterThan(calls))
    expect(api.agents.insights.mock.calls.at(-1)?.[1]).toBe('30d')
    scope.stop()
  })

  it('旧窗口的迟到响应不会覆盖新窗口快照', async () => {
    let resolveOld!: (value: typeof insights) => void
    api.agents.insights.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve }))
    api.agents.insights.mockResolvedValueOnce({ ...insights, period: '30d' })
    api.agents.list.mockResolvedValue([])
    const scope = effectScope()
    const fleet = scope.run(() => useAgentFleet({ projectId: () => 'p1' }))!

    const oldLoad = fleet.load()
    fleet.period.value = '30d'
    await vi.waitFor(() => expect(api.agents.insights).toHaveBeenCalledTimes(2))
    await flushPromises()
    expect(fleet.insights.value?.period).toBe('30d')

    resolveOld(insights)
    await oldLoad
    expect(fleet.insights.value?.period).toBe('30d')
    scope.stop()
  })
})

describe('agent-view 归一化', () => {
  it('助手行兼容 camel 与 snake 两种命名', () => {
    expect(toAgentView({ id: 'ag-1', name: 'A', identity_mode: 'autonomous', framework: 'codex-acp' })).toMatchObject({
      id: 'ag-1',
      name: 'A',
      identityMode: 'autonomous',
      framework: 'codex-acp',
      enabled: true
    })
    expect(toAgentView({ id: 'ag-2', identityMode: 'delegated' }).identityMode).toBe('delegated')
    expect(toAgentView({
      id: 'ag-3',
      system_prompt: '真实提示词',
      tool_ids: ['list_databases', 'mcp:x:y'],
      model_override: 'gpt-5'
    })).toMatchObject({
      systemPrompt: '真实提示词',
      toolIds: ['list_databases', 'mcp:x:y'],
      modelOverride: 'gpt-5'
    })
  })

  it('运行行兼容两种命名并给出 token 合计', () => {
    const view = toRunView({
      id: 'run-1',
      agent_id: 'ag-1',
      thread_id: 'th-1',
      status: 'completed',
      duration_ms: 1500,
      prompt_tokens: 60,
      completion_tokens: 40,
      cached_tokens: 7,
      created_at: 'c'
    })
    expect(view).toMatchObject({
      id: 'run-1',
      agentId: 'ag-1',
      threadId: 'th-1',
      status: 'completed',
      durationMs: 1500,
      promptTokens: 60,
      completionTokens: 40,
      cachedTokens: 7,
      totalTokens: 100,
      createdAt: 'c'
    })
  })

  it('护栏接受对象或 JSON 字符串，缺字段回落默认', () => {
    expect(toGuardrails({ repeat_warn: 5, repeat_pause: 9 })).toMatchObject({ repeatWarn: 5, repeatPause: 9 })
    expect(toGuardrails('{"repeat_warn":5}')).toMatchObject({ repeatWarn: 5, repeatPause: 8 })
    expect(toGuardrails('not-json').repeatWarn).toBe(4)
  })

  it('能力归一化缺字段时按「引擎不可用」处理', () => {
    expect(capabilityFlags({ protocol_version: 4, acp_ready: true, llm_configured: false })).toEqual({
      protocolVersion: 4,
      acpEnabled: false,
      acpReady: true,
      acpDetail: '',
      llmConfigured: false,
      runtime: 'codex-acp'
    })
    expect(capabilityFlags({}).acpReady).toBe(false)
  })

  it('格式化与枚举判定', () => {
    expect(formatDuration(65000)).toBe('01:05')
    expect(formatDuration(3_700_000)).toBe('1:01:40')
    expect(formatTokenCount(1500)).toBe('1.5K')
    expect(formatTokenCount(1_840_000)).toBe('1.84M')
    expect(toPercent(0.5)).toBe('50.0%')
    expect(isRunSource('cron')).toBe(true)
    expect(isRunSource('nope')).toBe(false)
    expect(identityModeOf({ identityMode: 'autonomous' })).toBe('autonomous')
    expect(identityModeOf({})).toBe('delegated')
  })
})
