// 云助手 SSE 流：逐帧解析、run / turn 发起、续接与断线重连。唯一含 fetch 与重连状态机的模块。

import { orElse, orUndefined, type WireRecord } from '@/services/wire'
import type {
  AgentRunRequest,
  AgentStreamHandlers,
  AgentToolResultExtra,
  AgentTurnRequest,
  LlmStreamConnection
} from '@/services/types'
import { t } from '@/locales'
import { baseURL, getAccessToken, getApiKey } from '@/services/http'
import { projectPath } from '@/services/paths'
import { isAgentTaskStatus, toAgentDiffBlocks, toAgentPlanDecision, toAgentProgress, toAgentRunMetrics } from '@/services/converters/agent'

/**
 * 逐帧解析 SSE 的 `data:` 行并回调 JSON 对象。
 *
 * `onDone` 仅供 OpenAI 兼容流使用：它的结束哨兵是字面量 `[DONE]`（不是 JSON），
 * 解析会抛错并被静默忽略，调用方因此永远等不到结束信号、界面一直转圈。
 * 云助手 run 流仍以 `{"type":"end"}` 收尾，不传 onDone，行为与之前完全一致。
 *
 * `shouldStop` 在每个数据块分发完后询问调用方是否已得出终态（如收到 error 帧）。
 * 为真时用 `reader.cancel()` 协作式停止读取，而不是从外部 abort 整个 fetch：
 * 页面里若有第三方包了 fetch 并 clone 了响应体（浏览器扩展的请求检查等），
 * abort 会让那份读取以 AbortError 失败并被打到控制台；cancel 只结束自己这一支。
 */
async function readSse(
  resp: Response,
  onEvent: (event: WireRecord) => void,
  onDone?: () => void,
  shouldStop: () => boolean = () => false
): Promise<void> {
  const reader = resp.body!.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buf += decoder.decode(value, { stream: true })
    let idx: number
    while ((idx = buf.indexOf('\n\n')) >= 0) {
      const raw = buf.slice(0, idx)
      buf = buf.slice(idx + 2)
      let eventId = ''
      for (const line of raw.split('\n')) {
        if (line.startsWith(':')) continue
        if (line.startsWith('id:')) {
          eventId = line.slice(3).trim()
          continue
        }
        if (!line.startsWith('data:')) continue
        const data = line.slice(5).trim()
        if (!data) continue
        if (onDone && data === '[DONE]') {
          onDone()
          continue
        }
        try {
          const parsed = JSON.parse(data) as WireRecord
          if (eventId) parsed._sse_id = eventId
          onEvent(parsed)
        } catch {
          /* 忽略非 JSON 帧 */
        }
      }
    }
    if (shouldStop()) {
      await reader.cancel().catch(() => undefined)
      return
    }
  }
}

/** 发起一轮：走 /turns，支持多目标 @。 */
export function streamAgentTurn(
  projectId: string,
  threadId: string,
  req: AgentTurnRequest,
  handlers: AgentStreamHandlers
): LlmStreamConnection {
  return openAgentRunStream(projectId, handlers, '', (signal) =>
    fetch(`${baseURL}${projectPath(projectId, 'agent-threads', threadId, 'turns')}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${getAccessToken() || getApiKey()}`
      },
      body: JSON.stringify({
        content: req.content,
        mentions: req.mentions,
        stream: true,
        ...(req.idempotencyKey ? { idempotency_key: req.idempotencyKey } : {}),
        ...(req.threadKind ? { thread_kind: req.threadKind } : {})
      }),
      signal
    }), true
  )
}

export function streamAgentRun(
  projectId: string,
  threadId: string,
  req: AgentRunRequest,
  handlers: AgentStreamHandlers
): LlmStreamConnection {
  return openAgentRunStream(projectId, handlers, '', (signal) =>
    fetch(`${baseURL}${projectPath(projectId, 'agent-threads', threadId, 'runs')}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${getAccessToken() || getApiKey()}`
      },
      body: JSON.stringify({
        content: req.content,
        mentions: req.mentions,
        stream: true,
        ...(req.retry_of_run_id ? { retry_of_run_id: req.retry_of_run_id } : {}),
        // 数据看板生成图表：必须显式透传，否则被这里的字段白名单静默丢弃，助手拿不到字段清单。
      }),
      signal
    })
  )
}

/** 续接进行中的 run：从头回放事件缓存（after=0）并跟随直到 end（切换界面后回到会话时使用）。 */
export function attachAgentRun(projectId: string, runId: string, handlers: AgentStreamHandlers): LlmStreamConnection {
  return openAgentRunStream(projectId, handlers, runId, (signal) => fetchAgentRunEvents(projectId, runId, '', signal))
}

/** 从 last_event_seq 续接轮次；动作返回 running 后也复用此入口。 */
export function attachAgentTurn(projectId: string, turnId: string, after: number, handlers: AgentStreamHandlers): LlmStreamConnection {
  return openAgentRunStream(projectId, handlers, '', (signal) => fetchAgentTurnEvents(projectId, turnId, String(after), signal), true)
}

function fetchAgentTurnEvents(projectId: string, turnId: string, after: string, signal: AbortSignal) {
  return fetch(`${baseURL}${projectPath(projectId, 'agent-turns', turnId, 'events')}?after=${encodeURIComponent(after)}`, {
    method: 'GET',
    headers: { Authorization: `Bearer ${getAccessToken() || getApiKey()}` },
    signal
  })
}

function fetchAgentRunEvents(projectId: string, runId: string, after: string, signal: AbortSignal) {
  return fetch(
    `${baseURL}${projectPath(projectId, 'agent-runs', runId, 'events')}?after=${encodeURIComponent(after)}`,
    {
      method: 'GET',
      headers: { Authorization: `Bearer ${getAccessToken() || getApiKey()}` },
      signal
    }
  )
}

/**
 * 叶级帧 handler：只做「帧 → 回调载荷」的映射，不持有 _sse_id 去重、帧归属、
 * runId/turnId 跟踪、paused/failed 等生命周期（那些留在 openAgentRunStream）。
 * 需要影响 paused 的帧族（plan / plan_confirmation / turn）以返回值上报，由主分发器提交。
 */
function dispatchPlanFrame(obj: WireRecord, handlers: AgentStreamHandlers, turnId: string): boolean {
  const decision = obj.decision && typeof obj.decision === 'object' ? obj.decision as WireRecord : {}
  handlers.onPlan?.({
    turnId: turnId || String(obj.turn_id || ''),
    decision: toAgentPlanDecision(decision),
    confirmRequired: obj.confirm_required === true,
    source: obj.source ? String(obj.source) : undefined,
    // 带 task_id 的 plan 帧来自执行中的助手（plan update）：只更新进度，不改任务列表。
    taskId: obj.task_id ? String(obj.task_id) : undefined
  })
  return obj.confirm_required === true && !obj.task_id
}

function dispatchProgressFrame(obj: WireRecord, handlers: AgentStreamHandlers, turnId: string): void {
  handlers.onProgress?.(toAgentProgress(obj, turnId || String(obj.turn_id || '')))
}

function dispatchPlanConfirmationFrame(obj: WireRecord, handlers: AgentStreamHandlers, turnId: string): boolean {
  const state = String(obj.state || '')
  handlers.onPlanConfirmation?.({
    turnId: turnId || String(obj.turn_id || ''), state,
    edited: obj.edited === true,
    version: obj.version ? Number(obj.version) : undefined
  })
  return state === 'required'
}

function dispatchTaskFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onTask?.({
    taskId: obj.task_id ? String(obj.task_id) : undefined,
    agentId: obj.agent_id ? String(obj.agent_id) : undefined,
    targetKind: obj.target_kind === 'human' ? 'human' : 'agent',
    ref: obj.ref ? String(obj.ref) : undefined,
    dependsOn: Array.isArray(obj.depends_on) ? obj.depends_on.map((ref: unknown) => String(ref)) : undefined,
    result: obj.result ? String(obj.result) : undefined,
    index: Number(obj.index || 0),
    total: Number(obj.total || 0),
    status: isAgentTaskStatus(obj.status) ? obj.status : 'pending',
    message: obj.message ? String(obj.message) : undefined,
    runId: obj.run_id ? String(obj.run_id) : undefined
  })
  // task 帧自带 run_id 时同时上报 onRun（顺序：先 onTask 后 onRun）。
  if (obj.run_id) handlers.onRun?.(String(obj.run_id), obj.agent_id ? String(obj.agent_id) : undefined)
}

function dispatchHumanFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onHuman?.({
    taskId: obj.task_id ? String(obj.task_id) : undefined,
    humanId: obj.human_id ? String(obj.human_id) : undefined,
    humanName: obj.human_name ? String(obj.human_name) : undefined,
    index: Number(obj.index || 0),
    message: obj.message ? String(obj.message) : undefined
  })
}

function dispatchTurnFrame(obj: WireRecord, handlers: AgentStreamHandlers, turnId: string, turnMode: boolean): boolean {
  const status = String(obj.status ?? '')
  const paused = turnMode && (status === 'waiting_human' || status === 'awaiting_plan_confirm')
  handlers.onTurn?.({
    turnId: turnId || String(obj.turn_id || ''),
    status,
    index: Number(obj.index || 0),
    total: Number(obj.total || 0)
  })
  return paused
}

function dispatchThinkingFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onThinking?.(Number(obj.elapsed_ms || 0), obj.content ? String(obj.content) : undefined)
}

function dispatchTokenFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  // SSE v4：token 帧只带 content（旧的 chunk / delta 别名已下线）。
  const text = (obj.content || '') as string
  if (text) handlers.onToken?.(text)
}

function dispatchToolCallDeltaFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onToolCallDelta?.(orElse(obj, 'name', ''), orElse(obj, 'arguments', ''), orUndefined(obj, 'call_id'))
}

function dispatchToolStartFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onToolStart?.(orElse(obj, 'name', ''), orUndefined(obj, 'call_id'))
}

function dispatchConfirmationRequiredFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  const argv = Array.isArray(obj.argv) ? obj.argv.map((part: unknown) => String(part)) : []
  handlers.onConfirmationRequired?.(String(obj.call_id || ''), argv, String(obj.message || ''))
}

function dispatchConfirmationResolvedFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onConfirmationResolved?.(String(obj.call_id || ''), obj.approve === true)
}

function dispatchToolCallFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  // SSE v4：parent_call_id 非空表示这次调用来自子代理（工具卡按它缩进嵌套）。
  handlers.onToolCall?.(
    orElse(obj, 'name', ''),
    orElse(obj, 'arguments', ''),
    orUndefined(obj, 'call_id'),
    orUndefined(obj, 'parent_call_id')
  )
}

function dispatchToolProgressFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onToolProgress?.(
    orElse(obj, 'name', ''),
    Number(obj.elapsed_ms || 0),
    orUndefined(obj, 'call_id'),
    orUndefined(obj, 'parent_call_id')
  )
}

function dispatchToolResultFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  // SSE v4：工具结果附带子代理归属与文件变更块（diffs）。
  const extra: AgentToolResultExtra = {
    parentCallId: orUndefined(obj, 'parent_call_id'),
    diffs: toAgentDiffBlocks(obj.diffs)
  }
  handlers.onToolResult?.(
    orElse(obj, 'name', ''),
    orElse(obj, 'content', ''),
    orUndefined(obj, 'call_id'),
    Number(obj.duration_ms || 0),
    obj.is_error === true,
    obj.truncated === true,
    extra
  )
}

/** SSE v4 护栏告警帧：kind=warn 是提示，kind=pause 表示本轮已被护栏暂停。 */
function dispatchGuardrailWarningFrame(obj: WireRecord, handlers: AgentStreamHandlers): void {
  handlers.onGuardrailWarning?.({
    kind: String(obj.guardrail_kind || 'warn'),
    count: Number(obj.guardrail_count || 0),
    tool: orUndefined(obj, 'guardrail_tool'),
    message: orUndefined(obj, 'message')
  })
}

function openAgentRunStream(
  projectId: string,
  handlers: AgentStreamHandlers,
  initialRunId: string,
  open: (signal: AbortSignal) => Promise<Response>,
  turnMode = false
): LlmStreamConnection {
  const controller = new AbortController()
  let ended = false
  let failed = false
  let paused = false
  let closed = false
  // settled：后台协程已得出终态（HTTP 错误 / error 帧 / 读流结束），fetch 响应体不再有在途读取。
  // 此后 close() 不再 abort，只置关闭标记阻止后续回调；再 abort 取消不了任何东西，只会让挂在
  // fetch 上的第三方钩子（克隆了响应体的浏览器扩展等）收到 AbortError 并以 error 级别打进控制台。
  let settled = false
  const settle = () => {
    settled = true
  }
  let lastId = ''
  let runId = initialRunId
  let turnId = ''
  const fireEnd = (reason?: string, code?: string) => {
    if (!ended && !closed) {
      ended = true
      if (failed) return
      // 只在有错误码时多传一个参数：普通结束保持单参数调用，回调签名更窄的调用方不受影响。
      if (code) handlers.onEnd?.(reason, code)
      else handlers.onEnd?.(reason)
    }
  }
  const onEvent = (obj: WireRecord) => {
    if (closed) return
    if (obj?._sse_id != null && String(obj._sse_id) !== '') {
      const nextId = String(obj._sse_id)
      if (/^\d+$/.test(nextId) && /^\d+$/.test(lastId) && Number(nextId) <= Number(lastId)) return
      lastId = nextId
    }
    if (turnMode && obj?.turn_id) turnId = String(obj.turn_id)
    // v3：轮次模式下每帧携带归属（哪个子 run / 哪个助手），供协作状态索引任务。
    if (obj?.run_id || obj?.agent_id) {
      handlers.onFrameContext?.({
        runId: obj?.run_id ? String(obj.run_id) : undefined,
        agentId: obj?.agent_id ? String(obj.agent_id) : undefined
      })
    }
    if (obj?.type === 'end') {
      fireEnd(
        typeof obj.reason === 'string' ? obj.reason : undefined,
        typeof obj.code === 'string' && obj.code ? obj.code : undefined
      )
      return
    }
    if (obj?.type === 'run' && obj.run_id) {
      runId = String(obj.run_id)
      handlers.onRun?.(runId, obj.agent_id ? String(obj.agent_id) : undefined)
      return
    }
    if (obj?.type === 'plan') {
      if (dispatchPlanFrame(obj, handlers, turnId)) paused = true
      return
    }
    if (obj?.type === 'progress') {
      dispatchProgressFrame(obj, handlers, turnId)
      return
    }
    if (obj?.type === 'plan_confirmation') {
      paused = dispatchPlanConfirmationFrame(obj, handlers, turnId)
      return
    }
    if (obj?.type === 'task') {
      dispatchTaskFrame(obj, handlers)
      return
    }
    if (obj?.type === 'human') {
      dispatchHumanFrame(obj, handlers)
      return
    }
    if (obj?.type === 'turn') {
      paused = dispatchTurnFrame(obj, handlers, turnId, turnMode)
      return
    }
    if (obj?.type === 'error') {
      failed = true
      const error = new Error(String(obj.message || t('error.runFailed'))) as Error & { code?: string }
      error.code = typeof obj.code === 'string' ? obj.code : undefined
      // 先标记终态再通知：调用方惯例是在 onError 里 close()，此时不应再去 abort 在途读取，
      // 余下的收尾帧由 readSse 协作式跳过。
      settle()
      handlers.onError?.(error)
      return
    }
    if (obj?.type === 'thinking') {
      dispatchThinkingFrame(obj, handlers)
      return
    }
    if (obj?.type === 'usage') {
      handlers.onUsage?.(toAgentRunMetrics(obj))
      return
    }
    if (obj?.type === 'token') {
      dispatchTokenFrame(obj, handlers)
      return
    }
    if (obj?.type === 'tool_call_delta') {
      dispatchToolCallDeltaFrame(obj, handlers)
      return
    }
    if (obj?.type === 'tool_start') {
      dispatchToolStartFrame(obj, handlers)
      return
    }
    if (obj?.type === 'confirmation_required') {
      dispatchConfirmationRequiredFrame(obj, handlers)
      return
    }
    if (obj?.type === 'confirmation_resolved') {
      dispatchConfirmationResolvedFrame(obj, handlers)
      return
    }
    if (obj?.type === 'tool_call') {
      dispatchToolCallFrame(obj, handlers)
      return
    }
    if (obj?.type === 'tool_progress') {
      dispatchToolProgressFrame(obj, handlers)
      return
    }
    if (obj?.type === 'tool_result') {
      dispatchToolResultFrame(obj, handlers)
      return
    }
    if (obj?.type === 'guardrail_warning') {
      dispatchGuardrailWarningFrame(obj, handlers)
    }
  }
  ;(async () => {
    try {
      const resp = await open(controller.signal)
      if (closed) {
        await resp.body?.cancel().catch(() => undefined)
        return
      }
      const ct = resp.headers.get('content-type') || ''
      if (ct.includes('text/html')) {
        throw new Error(t('error.htmlResponse'))
      }
      if (!resp.ok || !resp.body) {
        const data = await resp.json().catch(() => null)
        const detail = (data as { error?: { code?: string; message?: string }; message?: string } | null)
        const error = new Error(detail?.error?.message || detail?.message || t('error.requestFailedWithStatus', { status: resp.status })) as Error & { code?: string }
        error.code = detail?.error?.code
        throw error
      }
      // runID 此前只由首个 SSE 帧下发，连接在 run 帧
      // 到达前断开时无法续传。响应头先给一份，后续 run 事件仍会覆盖同一值。
      const headerRunId = resp.headers.get('x-run-id')
      if (headerRunId) {
        runId = headerRunId
        handlers.onRun?.(runId)
      }
      const headerTurnId = resp.headers.get('x-turn-id')
      if (headerTurnId) turnId = headerTurnId
      await readSse(resp, onEvent, undefined, () => failed || closed)
      if (closed || paused && !ended && !failed) return
      if (!ended && !failed) throw new Error(t('error.streamFailed'))
    } catch (e) {
      if (closed || controller.signal.aborted || failed) return
      let delay = 1000
      let err: unknown = e
      for (let attempt = 0; attempt < 3 && (turnMode ? turnId : runId) && !ended && !paused && !closed; attempt++) {
        try {
          await new Promise<void>((resolve, reject) => {
            const timer = setTimeout(resolve, delay)
            controller.signal.addEventListener('abort', () => {
              clearTimeout(timer)
              reject(e)
            }, { once: true })
          })
          if (closed || controller.signal.aborted) return
          const resp = turnMode
            ? await fetchAgentTurnEvents(projectId, turnId, lastId, controller.signal)
            : await fetchAgentRunEvents(projectId, runId, lastId, controller.signal)
          if (!resp.ok || !resp.body) throw new Error(t('error.requestFailedWithStatus', { status: resp.status }))
          await readSse(resp, onEvent, undefined, () => failed || closed)
          if (closed || paused && !ended && !failed) return
          if (!ended && !failed) throw new Error(t('error.streamFailed'))
          return
        } catch (next) {
          if (closed || controller.signal.aborted) return
          err = next
          delay *= 2
        }
      }
      if (!closed && !controller.signal.aborted && !failed) {
        // 协程到此为止，不会再发起请求：先标记终态，调用方在 onError 里 close() 不会去
        // abort 一个响应体已经读完的 fetch。
        settle()
        handlers.onError?.(err)
      }
    } finally {
      settle()
    }
  })()
  return {
    close: () => {
      closed = true
      if (!settled) controller.abort()
    }
  }
}
