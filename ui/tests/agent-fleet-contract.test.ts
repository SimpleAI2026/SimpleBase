// 文件说明：agent-fleet-contract.test.ts — 门户数据层与视图归一化的契约测试。
//
// 覆盖两层：
//   1) useAgentFleet：门户的第一个消费者，验证 GET /agents/insights 的新契约能落到页面上；
//   2) components/agent/agent-view 的归一化函数：camel / snake 双命名兜底与格式化。
import { effectScope } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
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
    {
      agentId: 'ag-1',
      name: 'A',
      module: 'database',
      identityMode: 'autonomous' as const,
      framework: 'codex-acp',
      runs: 2,
      active: 0,
      promptTokens: 60,
      completionTokens: 40,
      cachedTokens: 0,
      reasoningTokens: 0,
      totalTokens: 100,
      avgDurationMs: 1000
    },
    {
      agentId: 'ag-2',
      name: 'B',
      module: 'logs',
      identityMode: 'delegated' as const,
      framework: 'codex-acp',
      runs: 1,
      active: 1,
      promptTokens: 0,
      completionTokens: 0,
      cachedTokens: 0,
      reasoningTokens: 0,
      totalTokens: 0,
      avgDurationMs: 0
    }
  ],
  queue: [{ id: 'run-1', status: 'running', source: 'manual', createdAt: 'c' }]
}

describe('useAgentFleet 门户数据层', () => {
  beforeEach(() => {
    resetApiMocks()
    api.agents.insights.mockResolvedValue(insights)
    api.agents.list.mockResolvedValue([
      { id: 'ag-1', name: 'A', module: 'database', description: 'd1' },
      { id: 'ag-2', name: 'B', module: 'logs', description: 'd2' }
    ])
  })

  it('合并窗口统计与助手清单，并按身份模式筛选', async () => {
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
    expect(fleet.queue.value).toHaveLength(1)
    expect(fleet.rows.value[0]).toMatchObject({
      agentId: 'ag-1',
      name: 'A',
      description: 'd1',
      identityMode: 'autonomous',
      framework: 'codex-acp',
      share: 1
    })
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

  it('窗口切换重新加载；刷新失败保留上一份快照', async () => {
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

    api.agents.insights.mockRejectedValueOnce(new Error('boom'))
    await expect(fleet.refresh()).resolves.toBeUndefined()
    expect(fleet.stats.value.total).toBe(3)
    scope.stop()
  })

  it('轮询可启停，作用域释放后停止', async () => {
    const scope = effectScope()
    let fleet!: ReturnType<typeof useAgentFleet>
    scope.run(() => {
      fleet = useAgentFleet({ projectId: () => 'p1' })
    })
    fleet.startPolling()
    fleet.stopPolling()
    expect(() => scope.stop()).not.toThrow()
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
      acpReady: true,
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
