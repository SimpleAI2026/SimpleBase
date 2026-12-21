import { afterEach, describe, expect, it, vi } from 'vitest'
import { streamAgentRun, streamAgentTurn } from '@/services/agent-stream'
import type { AgentStreamHandlers, LlmStreamConnection } from '@/services/types'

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
    headers: { 'content-type': 'text/event-stream', 'x-turn-id': 'turn-1' }
  })
}

/** 不自动关闭的 SSE 响应：先推首批帧，后续帧由测试决定何时推入；记录读取端是否 cancel。 */
function heldResponse(frames: Record<string, unknown>[]): {
  response: Response
  push: (more: Record<string, unknown>[]) => void
  cancelled: () => boolean
} {
  const encoder = new TextEncoder()
  const encode = (list: Record<string, unknown>[]) =>
    list.map((frame) => `data: ${JSON.stringify(frame)}\n\n`).join('')
  let source!: ReadableStreamDefaultController<Uint8Array>
  let cancelled = false
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      source = controller
      controller.enqueue(encoder.encode(encode(frames)))
    },
    cancel() {
      cancelled = true
    }
  })
  return {
    response: new Response(body, {
      status: 200,
      headers: { 'content-type': 'text/event-stream', 'x-run-id': 'run-1' }
    }),
    push: (more) => {
      try {
        source.enqueue(encoder.encode(encode(more)))
      } catch {
        /* 流已被 cancel：正是期望的结果 */
      }
    },
    cancelled: () => cancelled
  }
}

describe('agent turn v3 stream', () => {
  const connections: LlmStreamConnection[] = []
  afterEach(() => {
    for (const connection of connections.splice(0)) connection.close()
    vi.unstubAllGlobals()
  })

  // 手写 fetch 不经 axios 拦截器：两个运行类 POST 必须自己带上界面语言，且随语言切换变化。
  it('run / turn 请求带当前界面语言的 Accept-Language', async () => {
    const { i18n } = await import('@/locales')
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(sseResponse([{ type: 'end', reason: 'done' }])))
    vi.stubGlobal('fetch', fetchMock)
    const handlers: AgentStreamHandlers = { onError: vi.fn(), onEnd: vi.fn() }
    const languageOf = (call: number) => (fetchMock.mock.calls[call][1].headers as Record<string, string>)['Accept-Language']

    i18n.global.locale.value = 'en-US'
    connections.push(streamAgentRun('p1', 'thread-1', { content: 'hi', mentions: [] }, handlers))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'hi', mentions: [] }, handlers))
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(languageOf(0)).toBe('en-US')
    expect(languageOf(1)).toBe('en-US')

    i18n.global.locale.value = 'zh-CN'
    connections.push(streamAgentRun('p1', 'thread-1', { content: 'hi', mentions: [] }, handlers))
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3))
    expect(languageOf(2)).toBe('zh-CN')
  })

  it('解析 plan 与 task.run_id', async () => {
    const onPlan = vi.fn()
    const onTask = vi.fn()
    const onRun = vi.fn()
    const handlers: AgentStreamHandlers = { onPlan, onTask, onRun, onError: vi.fn() }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'plan', turn_id: 'turn-1', confirm_required: false, decision: {
        action: 'create', goal: 'goal', complexity: 'simple',
        dispatches: [{ ref: 'd1', target_kind: 'agent', target_id: 'a1', message: 'work', depends_on: ['d0'] }]
      } },
      { type: 'task', turn_id: 'turn-1', task_id: 'turn-1-d1', run_id: 'run-1', agent_id: 'a1', status: 'running' },
      { type: 'end', turn_id: 'turn-1', reason: 'done' }
    ])))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, handlers))
    await vi.waitFor(() => expect(onRun).toHaveBeenCalledWith('run-1', 'a1'))
    expect(onPlan.mock.calls[0][0].decision.dispatches[0]).toMatchObject({
      ref: 'd1', targetId: 'a1', dependsOn: ['d0']
    })
    expect(onTask.mock.calls[0][0]).toMatchObject({ taskId: 'turn-1-d1', runId: 'run-1' })
  })

  it('waiting_human 正常暂停，不报 streamFailed 或写终态', async () => {
    const handlers: AgentStreamHandlers = { onTurn: vi.fn(), onError: vi.fn(), onEnd: vi.fn() }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'turn', turn_id: 'turn-1', status: 'waiting_human' }
    ])))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'help', mentions: [] }, handlers))
    await vi.waitFor(() => expect(handlers.onTurn).toHaveBeenCalledWith(expect.objectContaining({
      turnId: 'turn-1', status: 'waiting_human'
    })))
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(handlers.onError).not.toHaveBeenCalled()
    expect(handlers.onEnd).not.toHaveBeenCalled()
  })

  // 以下三例钉住 close() 的语义：只对「仍在途」的请求 abort。
  // 协程已得出终态后再 abort 取消不了任何东西，只会让页面里克隆了响应体的第三方
  // fetch 钩子（浏览器扩展的请求检查）收到 AbortError 并以 error 级别打进控制台。
  it('HTTP 非 2xx：onError 里 close() 不会回头 abort 已经读完的请求', async () => {
    let signal: AbortSignal | undefined
    vi.stubGlobal('fetch', vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      signal = init.signal as AbortSignal
      return Promise.resolve(new Response(
        JSON.stringify({ error: { code: 'internal_error', message: 'boom' } }),
        { status: 500, headers: { 'content-type': 'application/json' } }
      ))
    }))
    const onError = vi.fn((_e: unknown) => connection.close())
    const connection = streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, { onError })
    connections.push(connection)
    await vi.waitFor(() => expect(onError).toHaveBeenCalledTimes(1))
    expect(onError.mock.calls[0][0]).toMatchObject({ message: 'boom', code: 'internal_error' })
    connection.close()
    expect(signal?.aborted).toBe(false)
  })

  it('收到 error 帧：onError 里 close() 不 abort，读取协作式停止，后续帧不再分发', async () => {
    let signal: AbortSignal | undefined
    const held = heldResponse([
      { type: 'run', run_id: 'run-1' },
      { type: 'error', code: 'llm_timeout', message: '模型响应超时' }
    ])
    vi.stubGlobal('fetch', vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      signal = init.signal as AbortSignal
      return Promise.resolve(held.response)
    }))
    const onError = vi.fn((_e: unknown) => connection.close())
    const onToken = vi.fn()
    const connection = streamAgentRun('p1', 'thread-1', { content: 'go', mentions: [] }, { onError, onToken })
    connections.push(connection)
    await vi.waitFor(() => expect(onError).toHaveBeenCalledTimes(1))
    expect(onError.mock.calls[0][0]).toMatchObject({ message: '模型响应超时', code: 'llm_timeout' })
    await vi.waitFor(() => expect(held.cancelled()).toBe(true))
    expect(signal?.aborted).toBe(false)
    // 服务端在 error 之后还会补 usage / end：流已停，这些帧不再到达调用方。
    held.push([{ type: 'token', content: 'late' }, { type: 'end', reason: 'error' }])
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(onToken).not.toHaveBeenCalled()
  })

  it('流仍在途：close() 照常 abort', async () => {
    let signal: AbortSignal | undefined
    const held = heldResponse([{ type: 'run', run_id: 'run-1' }, { type: 'token', content: 'a' }])
    vi.stubGlobal('fetch', vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      signal = init.signal as AbortSignal
      return Promise.resolve(held.response)
    }))
    const onToken = vi.fn()
    const connection = streamAgentRun('p1', 'thread-1', { content: 'go', mentions: [] }, { onToken })
    connections.push(connection)
    await vi.waitFor(() => expect(onToken).toHaveBeenCalledWith('a'))
    expect(signal?.aborted).toBe(false)
    connection.close()
    expect(signal?.aborted).toBe(true)
  })

  it('close 后到达的旧 token/end 不再分发，也不触发错误', async () => {
    const held = heldResponse([{ type: 'run', run_id: 'run-old' }])
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(held.response))
    const onRun = vi.fn()
    const onToken = vi.fn()
    const onEnd = vi.fn()
    const onError = vi.fn()
    const connection = streamAgentRun('p1', 'thread-old', { content: 'go', mentions: [] }, { onRun, onToken, onEnd, onError })
    await vi.waitFor(() => expect(onRun).toHaveBeenLastCalledWith('run-old', undefined))
    connection.close()
    held.push([{ type: 'token', content: 'late' }, { type: 'end', reason: 'done' }])
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(onToken).not.toHaveBeenCalled()
    expect(onEnd).not.toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()
  })

  // 以下钉住主分发的等价语义：去重、归属、顺序与终态短路。
  it('帧归属：带 run_id / agent_id 的任意帧先回 onFrameContext', async () => {
    const onFrameContext = vi.fn()
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'task', turn_id: 'turn-1', task_id: 't1', run_id: 'run-9', agent_id: 'a2', status: 'running' },
      { type: 'token', run_id: 'run-9', agent_id: 'a2', content: 'x' }
    ])))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, { onFrameContext, onToken: vi.fn() }))
    await vi.waitFor(() => expect(onFrameContext).toHaveBeenCalledTimes(2))
    expect(onFrameContext).toHaveBeenNthCalledWith(1, { runId: 'run-9', agentId: 'a2' })
    expect(onFrameContext).toHaveBeenNthCalledWith(2, { runId: 'run-9', agentId: 'a2' })
  })

  it('task 帧先 onTask 后 onRun（同一 run_id）', async () => {
    const calls: string[] = []
    const handlers: AgentStreamHandlers = {
      onTask: () => calls.push('onTask'),
      onRun: () => calls.push('onRun'),
      onError: vi.fn()
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'task', turn_id: 'turn-1', task_id: 't1', run_id: 'run-1', agent_id: 'a1', index: 1, total: 1, status: 'running' }
    ])))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, handlers))
    await vi.waitFor(() => expect(calls).toEqual(['onTask', 'onRun']))
  })

  it('_sse_id 重复丢弃：数字 id 不倒退可重放，非数字 id 不参与去重', async () => {
    const onToken = vi.fn()
    const raw = [
      'id: 5\ndata: {"type":"token","content":"a"}\n\n',
      // 重连回放：同 id 重复下发，应被丢弃。
      'id: 5\ndata: {"type":"token","content":"a"}\n\n',
      'id: 4\ndata: {"type":"token","content":"b"}\n\n',
      'id: 6\ndata: {"type":"token","content":"c"}\n\n',
      // 非数字 id：不比较，照常分发。
      'id: x1\ndata: {"type":"token","content":"d"}\n\n',
      'id: x1\ndata: {"type":"token","content":"e"}\n\n',
      'data: {"type":"end"}\n\n'
    ].join('')
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(raw))
        controller.close()
      }
    })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(body, {
      status: 200, headers: { 'content-type': 'text/event-stream', 'x-turn-id': 'turn-1' }
    })))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, { onToken, onError: vi.fn() }))
    await vi.waitFor(() => expect(onToken).toHaveBeenCalledTimes(4))
    expect(onToken.mock.calls.map((c) => c[0])).toEqual(['a', 'c', 'd', 'e'])
  })

  it('end 短路：重复 end 只发一次 onEnd；结束后 close() 是空操作', async () => {
    let signal: AbortSignal | undefined
    const onEnd = vi.fn()
    vi.stubGlobal('fetch', vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      signal = init.signal as AbortSignal
      return Promise.resolve(sseResponse([
        { type: 'end', reason: 'done' },
        { type: 'end', reason: 'done' },
        { type: 'token', content: 'late' }
      ]))
    }))
    const onToken = vi.fn()
    const connection = streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, { onEnd, onToken, onError: vi.fn() })
    connections.push(connection)
    await vi.waitFor(() => expect(onEnd).toHaveBeenCalledTimes(1))
    expect(onEnd).toHaveBeenCalledWith('done')
    await new Promise((resolve) => setTimeout(resolve, 0))
    // 流体读完已 settled：close 不得再 abort。
    connection.close()
    expect(signal?.aborted).toBe(false)
  })

  it('progress 帧映射 onProgress；带 task_id 的 plan 帧透出 taskId 且不暂停', async () => {
    const onProgress = vi.fn()
    const onPlan = vi.fn()
    const onEnd = vi.fn()
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      { type: 'plan', turn_id: 'turn-1', task_id: 'turn-1-d1', confirm_required: true, decision: { action: 'update', steps: [], dispatches: [], confirm: {}, progress: { percent: 40, summary: '四成' }, findings: [], unknowns: [] } },
      { type: 'progress', turn_id: 'turn-1', percent: 40, summary: '四成', steps: [{ id: 's1', title: 'a', status: 'done', evidence: 'ok' }] },
      { type: 'end', reason: 'stop' }
    ])))
    const connection = streamAgentTurn('p1', 'th-1', { content: 'x', mentions: [] }, { onProgress, onPlan, onEnd })
    connections.push(connection)
    await vi.waitFor(() => expect(onEnd).toHaveBeenCalled())
    expect(onPlan.mock.calls[0][0]).toMatchObject({ taskId: 'turn-1-d1', confirmRequired: true })
    expect(onProgress.mock.calls[0][0]).toEqual({ turnId: 'turn-1', percent: 40, summary: '四成', steps: [{ id: 's1', title: 'a', status: 'done', note: 'ok' }] })
    // 任务内的 confirm_required 不把流标成 paused：end 正常到达。
    expect(onEnd).toHaveBeenCalledWith('stop')
  })

  it('各帧族正反路径：identity / plan / token / tool / meta 的映射与空值短路', async () => {
    const seen: Array<[string, unknown[]]> = []
    const rec = (name: string) => vi.fn((...args: unknown[]) => seen.push([name, args]))
    const handlers: AgentStreamHandlers = {
      onRun: rec('run'), onHuman: rec('human'), onTurn: rec('turn'), onThinking: rec('thinking'),
      onUsage: rec('usage'), onToken: rec('token'), onToolCallDelta: rec('tool_call_delta'),
      onToolStart: rec('tool_start'), onToolCall: rec('tool_call'), onToolProgress: rec('tool_progress'),
      onToolResult: rec('tool_result'), onConfirmationRequired: rec('confirmation_required'),
      onConfirmationResolved: rec('confirmation_resolved'), onPlanConfirmation: rec('plan_confirmation'),
      onPlan: rec('plan'), onError: vi.fn(), onEnd: vi.fn()
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      // identity
      { type: 'run', run_id: 'run-1', agent_id: 'a1' },
      { type: 'human', task_id: 'h1', human_id: 'u1', human_name: '张三', index: 2, message: '来吧' },
      { type: 'turn', turn_id: 'turn-1', status: 'running', index: 1, total: 3 },
      // plan / plan_confirmation
      { type: 'plan', turn_id: 'turn-1', confirm_required: true, decision: {} },
      { type: 'plan_confirmation', turn_id: 'turn-1', state: 'required', edited: true, version: 4 },
      // token：空文本不发；SSE v4 只有 token 帧（旧的 chunk / delta 别名已下线）
      { type: 'token', content: '' },
      { type: 'token', content: 'hi' },
      // tool 家族
      { type: 'tool_call_delta', name: 'sql', arguments: '{"a"', call_id: 'c1' },
      { type: 'tool_start', name: 'sql' },
      { type: 'tool_call', name: 'sql', arguments: '{}', call_id: 'c1' },
      { type: 'tool_progress', name: 'sql', elapsed_ms: 12, call_id: 'c1' },
      { type: 'tool_result', name: 'sql', content: 'ok', call_id: 'c1', duration_ms: 5, is_error: true, truncated: true },
      { type: 'confirmation_required', call_id: 'c1', argv: ['rm', 'x'], message: '确认？' },
      { type: 'confirmation_resolved', call_id: 'c1', approve: true },
      // meta
      { type: 'thinking', elapsed_ms: 9, content: '想' },
      { type: 'usage', prompt_tokens: 10, completion_tokens: 20 },
      // 未知类型：静默忽略
      { type: 'mystery' },
      { type: 'end' }
    ])))
    connections.push(streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, handlers))
    await vi.waitFor(() => expect(handlers.onEnd).toHaveBeenCalledTimes(1))
    const names = seen.map(([n]) => n)
    expect(names).toEqual([
      'run', 'human', 'turn', 'plan', 'plan_confirmation', 'token',
      'tool_call_delta', 'tool_start', 'tool_call', 'tool_progress', 'tool_result',
      'confirmation_required', 'confirmation_resolved', 'thinking', 'usage'
    ])
    const by = (name: string) => seen.filter(([n]) => n === name).map(([, a]) => a)
    expect(by('run')[0]).toEqual(['run-1', 'a1'])
    expect(by('human')[0][0]).toMatchObject({ taskId: 'h1', humanId: 'u1', humanName: '张三', index: 2, message: '来吧' })
    expect(by('turn')[0][0]).toMatchObject({ turnId: 'turn-1', status: 'running', index: 1, total: 3 })
    expect(by('plan')[0][0]).toMatchObject({ confirmRequired: true })
    expect(by('plan_confirmation')[0][0]).toMatchObject({ state: 'required', edited: true, version: 4 })
    expect(by('token')).toEqual([['hi']])
    expect(by('tool_call_delta')[0]).toEqual(['sql', '{"a"', 'c1'])
    expect(by('tool_start')[0]).toEqual(['sql', undefined])
    expect(by('tool_call')[0]).toEqual(['sql', '{}', 'c1', undefined])
    expect(by('tool_progress')[0]).toEqual(['sql', 12, 'c1', undefined])
    expect(by('tool_result')[0]).toEqual(['sql', 'ok', 'c1', 5, true, true, { parentCallId: undefined, diffs: [] }])
    expect(by('confirmation_required')[0]).toEqual(['c1', ['rm', 'x'], '确认？'])
    expect(by('confirmation_resolved')[0]).toEqual(['c1', true])
    expect(by('thinking')[0]).toEqual([9, '想'])
    expect(by('usage')[0][0]).toMatchObject({ prompt_tokens: 10, completion_tokens: 20 })
  })
})

// 提问帧：question_required 解析出 call_id / 正文 / 选项 / 自由文本开关；
// question_resolved 带 resolved 与答案。空值一律降级为空字符串，不抛错。
describe('question 帧解析', () => {
  it('question_required 与 question_resolved 映射到 handler', async () => {
    const required = vi.fn()
    const resolved = vi.fn()
    const handlers: AgentStreamHandlers = {
      onQuestionRequired: required,
      onQuestionResolved: resolved,
      onEnd: vi.fn(),
      onError: vi.fn()
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      {
        type: 'question_required',
        run_id: 'run-1',
        call_id: 'c1',
        name: '风格确认',
        message: '选哪种风格？',
        allow_free_text: true,
        options: [{ id: 'jd', label: '京东风格', description: '红白配色' }, { id: 'tb', label: '淘宝风格' }]
      },
      { type: 'question_resolved', call_id: 'c1', resolved: true, answer: 'jd', message: '' },
      { type: 'question_required', call_id: 'q2', message: '自由文本？' },
      { type: 'question_resolved', call_id: 'q2', resolved: false, message: 'question_timeout' },
      { type: 'end' }
    ])))
    const connection = streamAgentRun('p1', 'th-1', { content: 'go', mentions: [] }, handlers)
    try {
      await vi.waitFor(() => expect(handlers.onEnd).toHaveBeenCalled())
    } finally {
      connection.close()
    }

    expect(required).toHaveBeenCalledTimes(2)
    expect(required.mock.calls[0][0]).toEqual({
      callId: 'c1',
      title: '风格确认',
      body: '选哪种风格？',
      options: [
        { id: 'jd', label: '京东风格', description: '红白配色' },
        { id: 'tb', label: '淘宝风格' }
      ],
      allowFreeText: true
    })
    // 缺 options / allow_free_text 时降级：空数组、false。
    expect(required.mock.calls[1][0]).toEqual({
      callId: 'q2',
      title: '',
      body: '自由文本？',
      options: [],
      allowFreeText: false
    })

    expect(resolved).toHaveBeenCalledTimes(2)
    expect(resolved.mock.calls[0][0]).toEqual({ callId: 'c1', resolved: true, answer: 'jd', reason: '' })
    expect(resolved.mock.calls[1][0]).toEqual({ callId: 'q2', resolved: false, answer: '', reason: 'question_timeout' })
  })
})

// 群轮次的提问帧与 run 级同形但类型名不同（后端 group.EventQuestion = 'question'，
// 见 internal/agentrun/group_runner.go 的 turnEventType）：轮次流必须同样识别，
// 否则子 run 停在待答时界面完全看不到提问卡。
describe('轮次流的 question 帧', () => {
  it('识别 type=question 的轮次帧', async () => {
    const required = vi.fn()
    const handlers: AgentStreamHandlers = {
      onQuestionRequired: required,
      onEnd: vi.fn(),
      onError: vi.fn()
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse([
      {
        type: 'question',
        seq: 7,
        turn_id: 'turn-1',
        task_id: 'task-1',
        run_id: 'run-1',
        call_id: 'c9',
        name: '环境确认',
        message: '部署到哪个环境？',
        allow_free_text: true,
        options: [{ id: 'prod', label: '生产' }]
      },
      { type: 'question_resolved', run_id: 'run-1', call_id: 'c9', resolved: true, answer: 'prod' },
      { type: 'end' }
    ])))
    const connection = streamAgentTurn('p1', 'thread-1', { content: 'go', mentions: [] }, handlers)
    try {
      await vi.waitFor(() => expect(handlers.onEnd).toHaveBeenCalled())
    } finally {
      connection.close()
    }
    expect(required).toHaveBeenCalledTimes(1)
    expect(required.mock.calls[0][0]).toMatchObject({ callId: 'c9', title: '环境确认', body: '部署到哪个环境？' })
  })
})
