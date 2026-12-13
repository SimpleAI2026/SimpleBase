// 文件说明：agent-acp-contract.test.ts — ACP 运行时（codex-acp）的前端契约测试。
//
// 覆盖三层：
//   1) converters：insights / overview / run 行 / 护栏 / diffs 的 snake → camel 映射；
//   2) http-api：集群门户 7 个新接口的 URL、查询参数与请求体；
//   3) agent-stream：SSE v4 新帧（parent_call_id / diffs / guardrail_warning）。
//
// 用法 / 调用架构：直接 import 契约层（services/converters、services/http-api、services/agent-stream），
// 不经页面；http 层与 fetch 层各自打桩。
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  fromAgentIdentityGuardrailsPatch,
  toAgent,
  toAgentDiffBlocks,
  toAgentInsights,
  toAgentOverview,
  toAgentRunDetail,
  toAgentRunPage,
  toAgentWorkspaceCapabilities,
  toRunListItem
} from '@/services/converters/agent'
import {
  fetchAgentInsights,
  fetchAgentOverview,
  fetchAgentRuns,
  fetchAgentRunsForAgent,
  updateAgentIdentityAndGuardrails
} from '@/services/http-api/agent'
import { httpApi } from '@/services/http-api'
import { streamAgentRun } from '@/services/agent-stream'
import type { AgentStreamHandlers, LlmStreamConnection } from '@/services/types'
import { agentErrorText } from '@/utils/agent-errors'

const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  patch: vi.fn(),
  delete: vi.fn(),
  request: vi.fn()
}))

vi.mock('@/services/http', () => ({
  http,
  baseURL: 'http://api.test',
  getApiKey: () => 'test-key',
  getAccessToken: () => ''
}))

// 命名导出不带 projectId 时从当前项目取；这里给出确定值。
vi.mock('@/stores/project', () => ({
  useProjectStore: () => ({ id: 'proj 1' })
}))

const pid = 'proj 1'

function sseResponse(frames: Record<string, unknown>[]): Response {
  const raw = frames.map((frame, index) => `id: ${index + 1}\ndata: ${JSON.stringify(frame)}\n\n`).join('')
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(raw))
      controller.close()
    }
  })
  return new Response(body, {
    status: 200,
    headers: { 'content-type': 'text/event-stream', 'x-run-id': 'run-1' }
  })
}

describe('ACP 契约：converters', () => {
  it('助手行映射身份模式、执行框架与护栏', () => {
    const agent = toAgent({
      id: 'ag-1',
      name: 'SQL 分析助手',
      module: 'database',
      identity_mode: 'delegated',
      framework: 'codex-acp',
      guardrails: { repeat_warn: 4, repeat_pause: 8, max_concurrency: 3, idle_timeout_seconds: 300, hard_timeout_seconds: 1800 }
    })
    expect(agent).toMatchObject({
      id: 'ag-1',
      name: 'SQL 分析助手',
      identityMode: 'delegated',
      framework: 'codex-acp',
      guardrails: { repeatWarn: 4, repeatPause: 8, maxConcurrency: 3, idleTimeoutSeconds: 300, hardTimeoutSeconds: 1800 }
    })
  })

  it('身份模式与护栏缺省时回落（自主 / 全 0）', () => {
    const agent = toAgent({ id: 'ag-2' })
    expect(agent.identityMode).toBe('autonomous')
    expect(agent.framework).toBe('codex-acp')
    expect(agent.guardrails).toEqual({
      repeatWarn: 0,
      repeatPause: 0,
      maxConcurrency: 0,
      idleTimeoutSeconds: 0,
      hardTimeoutSeconds: 0
    })
  })

  it('集群窗口汇总映射指标、按助手分布与队列', () => {
    const insights = toAgentInsights({
      period: '7d',
      stats: { total: 10, running: 2, queued: 1, completed: 6, failed: 1, canceled: 0 },
      agent_count: 2,
      tokens: 12345,
      success_rate: 0.87,
      agents: [
        {
          agent_id: 'ag-1',
          name: 'A',
          module: 'database',
          identity_mode: 'autonomous',
          framework: 'codex-acp',
          runs: 5,
          active: 1,
          prompt_tokens: 100,
          completion_tokens: 50,
          cached_tokens: 20,
          reasoning_tokens: 5,
          total_tokens: 150,
          avg_duration_ms: 1200
        }
      ],
      queue: [{ id: 'run-9', thread_id: 'th-1', agent_id: 'ag-1', status: 'queued', source: 'cron', cached_tokens: 0, created_at: 'c' }]
    })
    expect(insights.period).toBe('7d')
    expect(insights.stats).toEqual({ total: 10, running: 2, queued: 1, completed: 6, failed: 1, canceled: 0 })
    expect(insights.agentCount).toBe(2)
    expect(insights.successRate).toBeCloseTo(0.87)
    expect(insights.agents[0]).toMatchObject({ agentId: 'ag-1', identityMode: 'autonomous', cachedTokens: 20, totalTokens: 150 })
    expect(insights.queue[0]).toMatchObject({ id: 'run-9', source: 'cron', cachedTokens: 0, createdAt: 'c' })
  })

  it('运行流的一行映射来源 / 发起人 / 模型 / 缓存 token', () => {
    const row = toRunListItem({
      id: 'run-1',
      thread_id: 'th-1',
      agent_id: 'ag-1',
      status: 'completed',
      duration_ms: 1500,
      prompt_tokens: 10,
      completion_tokens: 5,
      reasoning_tokens: 2,
      tool_calls: 3,
      source: 'trigger',
      initiator_id: 'u-1',
      model: 'gpt-5',
      cached_tokens: 7,
      created_at: '2026-01-01T00:00:00Z'
    })
    expect(row).toMatchObject({
      id: 'run-1',
      thread_id: 'th-1',
      agent_id: 'ag-1',
      status: 'completed',
      duration_ms: 1500,
      source: 'trigger',
      initiatorId: 'u-1',
      model: 'gpt-5',
      cachedTokens: 7,
      createdAt: '2026-01-01T00:00:00Z'
    })
  })

  it('未知来源回落到 manual', () => {
    expect(toRunListItem({ id: 'r', source: 'nope' }).source).toBe('manual')
  })

  it('运行列表分页保留 limit / offset 与状态计数', () => {
    const page = toAgentRunPage({
      runs: [{ id: 'r1', status: 'failed' }],
      total: 1,
      limit: 20,
      offset: 40,
      stats: { total: 3, running: 0, queued: 0, completed: 1, failed: 1, canceled: 1 }
    })
    expect(page.total).toBe(1)
    expect(page.limit).toBe(20)
    expect(page.offset).toBe(40)
    expect(page.stats?.failed).toBe(1)
    expect(page.runs[0].status).toBe('failed')
  })

  it('单助手概览映射直方图 / 来源 / 模型用量', () => {
    const overview = toAgentOverview({
      agent: { id: 'ag-1', name: 'A', identity_mode: 'delegated', framework: 'codex-acp' },
      stats: { total: 4, running: 1, queued: 0, completed: 3, failed: 0, canceled: 0 },
      runs: 4,
      tokens: 900,
      avg_duration_ms: 1800,
      durations: [{ label: '<5s', count: 2 }],
      sources: [{ source: 'manual', count: 3 }],
      models: [{ model: 'gpt-5', runs: 4, prompt_tokens: 600, completion_tokens: 300, cached_tokens: 100 }]
    })
    expect(overview.agent.identityMode).toBe('delegated')
    expect(overview.stats.completed).toBe(3)
    expect(overview.durations).toEqual([{ label: '<5s', count: 2 }])
    expect(overview.sources).toEqual([{ source: 'manual', count: 3 }])
    expect(overview.models[0]).toEqual({ model: 'gpt-5', runs: 4, promptTokens: 600, completionTokens: 300, cachedTokens: 100 })
  })

  it('单 run 详情映射 run 与所属会话（会话缺失时省略）', () => {
    const detail = toAgentRunDetail({
      run: { id: 'run-1', status: 'completed', source: 'manual' },
      thread: { id: 'th-1', title: '订单异常分析', created_at: 'c', updated_at: 'u' }
    })
    expect(detail.run.id).toBe('run-1')
    expect(detail.thread?.title).toBe('订单异常分析')
    expect(toAgentRunDetail({ run: { id: 'run-2' } }).thread).toBeUndefined()
  })

  it('diff 变更块映射 path / kind / patch', () => {
    expect(toAgentDiffBlocks([{ path: 'a.ts', kind: 'update', patch: '@@' }])).toEqual([
      { path: 'a.ts', kind: 'update', patch: '@@' }
    ])
    expect(toAgentDiffBlocks(undefined)).toEqual([])
  })

  it('身份与护栏请求体只带显式给出的字段（camel → snake）', () => {
    expect(fromAgentIdentityGuardrailsPatch({ identityMode: 'delegated' })).toEqual({ identity_mode: 'delegated' })
    expect(
      fromAgentIdentityGuardrailsPatch({
        guardrails: { repeatWarn: 5, maxConcurrency: 2, idleTimeoutSeconds: 60 }
      })
    ).toEqual({ guardrails: { repeat_warn: 5, max_concurrency: 2, idle_timeout_seconds: 60 } })
    expect(fromAgentIdentityGuardrailsPatch({})).toEqual({})
  })

  it('能力探测带出引擎可用性、模型出口与执行内核', () => {
    const caps = toAgentWorkspaceCapabilities({
      protocol_version: 4,
      collaboration: true,
      acp_ready: true,
      llm_configured: false,
      runtime: 'codex-acp'
    })
    expect(caps.protocolVersion).toBe(4)
    expect(caps.acpReady).toBe(true)
    expect(caps.llmConfigured).toBe(false)
    expect(caps.runtime).toBe('codex-acp')
    // 缺字段时按「引擎不可用」处理（fail-closed）。
    expect(toAgentWorkspaceCapabilities({}).acpReady).toBe(false)
  })
})

describe('ACP 契约：http-api', () => {
  beforeEach(() => {
    Object.values(http).forEach((fn) => fn.mockReset())
  })

  it('集群窗口汇总：URL、period 参数与映射', async () => {
    http.get.mockResolvedValueOnce({ data: { period: '7d', stats: { total: 1 }, agent_count: 1, tokens: 5, success_rate: 1, agents: [], queue: [] } })
    const insights = await httpApi.agents.insights(pid, '7d')
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/insights')
    expect(http.get.mock.calls[0][1].params).toEqual({ period: '7d' })
    expect(insights.agentCount).toBe(1)
    expect(insights.stats.total).toBe(1)
  })

  it('全局运行流：查询参数用后端字段名', async () => {
    http.get.mockResolvedValueOnce({ data: { runs: [], total: 0, limit: 20, offset: 40 } })
    await httpApi.agents.runs(pid, { agentId: 'ag-1', status: 'failed', source: 'cron', q: '订单', limit: 20, offset: 40 })
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agent-runs')
    expect(http.get.mock.calls[0][1].params).toEqual({
      agent_id: 'ag-1',
      status: 'failed',
      source: 'cron',
      q: '订单',
      limit: 20,
      offset: 40
    })
  })

  it('单助手运行记录：带状态计数', async () => {
    http.get.mockResolvedValueOnce({ data: { runs: [], total: 0, stats: { total: 2, failed: 1 } } })
    const page = await httpApi.agents.runsForAgent(pid, 'ag-1', { status: 'failed', limit: 10, offset: 0 })
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/ag-1/runs')
    expect(page.stats?.failed).toBe(1)
  })

  it('单助手概览：带 period', async () => {
    http.get.mockResolvedValueOnce({ data: { agent: { id: 'ag-1' }, stats: {}, durations: [], sources: [], models: [] } })
    const overview = await httpApi.agents.overview(pid, 'ag-1', '30d')
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/ag-1/overview')
    expect(http.get.mock.calls[0][1].params).toEqual({ period: '30d' })
    expect(overview.agent.id).toBe('ag-1')
  })

  it('单 run 详情', async () => {
    http.get.mockResolvedValueOnce({ data: { run: { id: 'run-1', status: 'completed', source: 'manual' } } })
    const detail = await httpApi.agents.run(pid, 'run-1')
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agent-runs/run-1')
    expect(detail.run.id).toBe('run-1')
  })

  it('门户一键运行：请求体与响应映射', async () => {
    http.post.mockResolvedValueOnce({
      data: {
        run: { id: 'run-1', thread_id: 'th-1', agent_id: 'ag-1', status: 'completed' },
        message: { id: 'm-1', role: 'assistant', content: 'ok', created_at: 'c' },
        agent_id: 'ag-1'
      }
    })
    const started = await httpApi.agents.startRun(pid, 'ag-1', { content: '查一下订单', stream: false })
    expect(http.post.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/ag-1/runs')
    expect(http.post.mock.calls[0][1]).toEqual({ content: '查一下订单', stream: false })
    expect(started.run.id).toBe('run-1')
    expect(started.message?.id).toBe('m-1')
    expect(started.agentId).toBe('ag-1')
  })

  it('更新身份与护栏：PATCH 请求体是 snake_case', async () => {
    http.patch.mockResolvedValueOnce({ data: { id: 'ag-1', identity_mode: 'delegated', framework: 'codex-acp', guardrails: { repeat_warn: 5 } } })
    const agent = await httpApi.agents.updateIdentityAndGuardrails(pid, 'ag-1', {
      identityMode: 'delegated',
      guardrails: { repeatWarn: 5 }
    })
    expect(http.patch.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/ag-1')
    expect(http.patch.mock.calls[0][1]).toEqual({ identity_mode: 'delegated', guardrails: { repeat_warn: 5 } })
    expect(agent.identityMode).toBe('delegated')
    expect(agent.guardrails.repeatWarn).toBe(5)
  })

  it('命名导出在省略 projectId 时取当前项目', async () => {
    http.get.mockResolvedValueOnce({ data: { period: '24h', stats: {}, agents: [], queue: [] } })
    await fetchAgentInsights('24h')
    expect(http.get.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/insights')

    http.get.mockResolvedValueOnce({ data: { runs: [], total: 0 } })
    await fetchAgentRuns({ status: 'running' })
    expect(http.get.mock.calls[1][0]).toBe('/v1/projects/proj%201/agent-runs')
    expect(http.get.mock.calls[1][1].params).toEqual({ status: 'running' })

    http.get.mockResolvedValueOnce({ data: { runs: [], total: 0 } })
    await fetchAgentRunsForAgent('ag-1', { limit: 5 })
    expect(http.get.mock.calls[2][0]).toBe('/v1/projects/proj%201/agents/ag-1/runs')

    http.get.mockResolvedValueOnce({ data: { agent: { id: 'ag-1' }, stats: {}, durations: [], sources: [], models: [] } })
    await fetchAgentOverview('ag-1', '7d')
    expect(http.get.mock.calls[3][0]).toBe('/v1/projects/proj%201/agents/ag-1/overview')

    http.patch.mockResolvedValueOnce({ data: { id: 'ag-1' } })
    await updateAgentIdentityAndGuardrails('ag-1', { identityMode: 'autonomous' })
    expect(http.patch.mock.calls[0][0]).toBe('/v1/projects/proj%201/agents/ag-1')
  })
})

describe('ACP 契约：错误码文案', () => {
  it('新增的稳定错误码都有中文文案', () => {
    const codes = [
      'acp_unavailable',
      'acp_handshake_failed',
      'subprocess_exit',
      'queue_overflow',
      'queue_timeout',
      'guardrail_paused',
      'llm_provider_incompatible',
      'store_unavailable'
    ]
    for (const code of codes) {
      const text = agentErrorText({ code })
      expect(text).not.toBe(code)
      expect(text.trim()).not.toBe('')
    }
    expect(agentErrorText({ code: 'acp_unavailable' })).toContain('运行引擎')
    expect(agentErrorText({ code: 'guardrail_paused' })).toContain('护栏')
  })
})

describe('ACP 契约：SSE v4 帧', () => {
  const connections: LlmStreamConnection[] = []
  afterEach(() => {
    for (const connection of connections.splice(0)) connection.close()
    vi.unstubAllGlobals()
  })

  it('工具帧带 parent_call_id，结果帧带 diffs', async () => {
    const seen: Record<string, unknown[]> = {}
    const handlers: AgentStreamHandlers = {
      onToolCall: (...args) => { seen.call = args },
      onToolResult: (...args) => { seen.result = args },
      onToolProgress: (...args) => { seen.progress = args },
      onEnd: () => {}
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'tool_call', name: 'shell', arguments: '{}', call_id: 'c1', parent_call_id: 'p0' },
      { type: 'tool_progress', name: 'shell', elapsed_ms: 12, call_id: 'c1', parent_call_id: 'p0' },
      {
        type: 'tool_result',
        name: 'shell',
        content: 'ok',
        call_id: 'c1',
        parent_call_id: 'p0',
        duration_ms: 5,
        diffs: [{ path: 'a.ts', kind: 'update', patch: '@@ -1 +1 @@' }]
      },
      { type: 'end', reason: 'stop' }
    ])))
    connections.push(streamAgentRun(pid, 'th-1', { content: 'x', mentions: [] }, handlers))
    await vi.waitFor(() => expect(seen.result).toBeDefined())
    expect(seen.call).toEqual(['shell', '{}', 'c1', 'p0'])
    expect(seen.progress).toEqual(['shell', 12, 'c1', 'p0'])
    expect(seen.result?.[3]).toBe(5)
    expect(seen.result?.[6]).toEqual({
      parentCallId: 'p0',
      diffs: [{ path: 'a.ts', kind: 'update', patch: '@@ -1 +1 @@' }]
    })
  })

  it('guardrail_warning 帧上报护栏类型、次数与工具', async () => {
    const warnings: unknown[] = []
    const handlers: AgentStreamHandlers = {
      onGuardrailWarning: (ev) => { warnings.push(ev) },
      onEnd: () => {}
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'guardrail_warning', guardrail_kind: 'warn', guardrail_count: 4, guardrail_tool: 'read_schema', message: '重复调用' },
      { type: 'guardrail_warning', guardrail_kind: 'pause', guardrail_count: 8, guardrail_tool: 'read_schema' },
      { type: 'end', reason: 'guardrail', code: 'guardrail_paused' }
    ])))
    connections.push(streamAgentRun(pid, 'th-1', { content: 'x', mentions: [] }, handlers))
    await vi.waitFor(() => expect(warnings).toHaveLength(2))
    expect(warnings[0]).toEqual({ kind: 'warn', count: 4, tool: 'read_schema', message: '重复调用' })
    expect(warnings[1]).toEqual({ kind: 'pause', count: 8, tool: 'read_schema', message: undefined })
  })

  it('旧的 chunk / delta 别名不再触发 onToken', async () => {
    const tokens: string[] = []
    const handlers: AgentStreamHandlers = {
      onToken: (text) => { tokens.push(text) },
      onEnd: () => {}
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'chunk', delta: 'legacy' },
      { type: 'token', content: 'v4' },
      { type: 'end', reason: 'stop' }
    ])))
    connections.push(streamAgentRun(pid, 'th-1', { content: 'x', mentions: [] }, handlers))
    await vi.waitFor(() => expect(tokens.length).toBeGreaterThan(0))
    expect(tokens).toEqual(['v4'])
  })
})
