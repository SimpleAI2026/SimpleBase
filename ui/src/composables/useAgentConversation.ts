import { computed, reactive, ref } from 'vue'
import { api } from '@/services/api'
import { t } from '@/locales'
import { toast } from 'vue-sonner'
import { errorMessage } from '@/utils/format'
import { agentRunFailureText, isResumableCode, isRetryableCode } from '@/utils/agent-errors'
import { applyToolCall, applyToolConfirmation, applyToolDelta, applyToolProgress, applyToolResult, applyToolStart, settleToolCards } from '@/utils/tool-cards'
import type { AgentPlanDecision, AgentRunMetrics, AgentStreamHandlers, ChatMsg, LlmStreamConnection } from '@/services/types'
import { applyToolExtra, toGuardrailWarning, type GuardrailWarning } from '@/components/agent/agent-view'
import { applyPlanDecision, replayPlanDecisions } from '@/utils/plan-replay'

/** 运行阶段：前端必须追踪流式回调，工具期间不回落。 */
export type AgentPhase = 'idle' | 'thinking' | 'streaming' | 'tool' | 'awaiting_confirm' | 'done' | 'error' | 'canceled'

export interface ConversationOptions {
  projectId: () => string
  threadId: () => string
  /** 消息数组（外部持有）。 */
  messages: () => ChatMsg[]
  /** agentId → module，供 route/run 事件到达后补头像；不传时只记 agentId。 */
  moduleOf?: (agentId: string) => string | undefined
}

/**
 * useAgentConversation：单会话运行状态层（工具期间不回落 thinking）。
 * - 追踪全部 SSE 回调，工具执行期间 phase 停留在 tool（不跳回 thinking）
 * - 重试走后端 retry_of_run_id（不重复追加 user 消息）
 * - 页面刷新后从 run_status/error_code 还原失败态
 */
export function useAgentConversation(opts: ConversationOptions) {
  const phase = ref<AgentPhase>('idle')
  const elapsedMs = ref(0)
  const toolName = ref('')
  const metrics = ref<AgentRunMetrics | null>(null)
  const runId = ref('')
  const lastError = ref<{ code?: string; text: string } | null>(null)
  /** 待重试的失败 run id（空表示无失败 run）。 */
  const failedRunId = ref('')
  const confirmation = ref<{ callId: string; argv: string[]; message: string } | null>(null)
  /**
   * 当前计划（固定助手会话）：由 plan 帧叠加得到，打开会话时从历史 plan 调用重放。
   * 单助手的 plan 帧不触发整轮确认，也不暂停流。
   */
  const plan = ref<AgentPlanDecision | null>(null)
  /** 最近一次护栏告警（重复调用等）：界面据此显示提示条。 */
  const guardrail = ref<GuardrailWarning | null>(null)

  let conn: LlmStreamConnection | null = null
  let timer: ReturnType<typeof setInterval> | null = null
  let started = 0

  const sending = computed(() => phase.value === 'thinking' || phase.value === 'streaming' || phase.value === 'tool' || phase.value === 'awaiting_confirm')

  /**
   * 末条助手气泡是否可「继续」：可续跑错误。
   * 续跑基于这一条所属的 run（failedRunId 在实时路径赋值，历史路径由气泡自带标记）。
   */
  const canContinue = computed(() => {
    if (sending.value) return false
    const list = opts.messages()
    const last = list[list.length - 1]
    return last?.role === 'assistant' && !!last.resumable
  })

  const statusText = computed(() => {
    const secs = Math.floor(elapsedMs.value / 1000)
    if (phase.value === 'thinking') return t('agentPhase.thinking', { s: secs })
    if (phase.value === 'awaiting_confirm') return t('agentPhase.awaitingConfirm')
    if (phase.value === 'tool') return t('agentPhase.tool', { name: toolName.value })
    if (phase.value === 'streaming') return t('agentPhase.streaming', { s: secs })
    if (phase.value === 'done' && metrics.value) {
      return t('agentPhase.done', {
        secs: (metrics.value.duration_ms / 1000).toFixed(1),
        tokens: metrics.value.prompt_tokens + metrics.value.completion_tokens,
        calls: metrics.value.tool_calls
      })
    }
    if (phase.value === 'canceled') return t('agentPhase.canceled')
    if (phase.value === 'error') return lastError.value?.text || t('agentPhase.runFailed')
    return ''
  })

  function begin() {
    phase.value = 'thinking'
    elapsedMs.value = 0
    toolName.value = ''
    metrics.value = null
    runId.value = ''
    lastError.value = null
    failedRunId.value = ''
    confirmation.value = null
    guardrail.value = null
    started = Date.now()
    timer = setInterval(() => { elapsedMs.value = Date.now() - started }, 1000)
  }

  type Handlers = AgentStreamHandlers & { onReply?: (reply: ChatMsg) => void }

  function start(
    body: { content: string; mentions: { agent_id: string }[]; module?: string; agentId?: string; retry_of_run_id?: string; continue_of_run_id?: string },
    handlers: Handlers
  ) {
    stop(false)
    begin()

    const messages = opts.messages()
    // 重试时由调用方准备好消息列表（已移除失败气泡）；新消息在此追加。
    if (!body.retry_of_run_id) {
      // 续跑的 content 为空：气泡显示「继续」，不追加空 user 消息。
      messages.push({ role: 'user', content: body.continue_of_run_id && !body.content ? t('components.conversation.continue') : body.content })
    }
    const reply = reactive<ChatMsg>({
      role: 'assistant',
      content: '',
      toolCalls: [],
      module: body.module,
      agentId: body.agentId
    })
    messages.push(reply)
    handlers.onReply?.(reply)

    conn = api.agentThreads.streamRun(opts.projectId(), opts.threadId(), {
      ...body,
      stream: true
    }, bindHandlers(reply, handlers, false))
  }

  /**
   * 续接后台仍在运行的 run（切换界面后回到会话）：新建 assistant 气泡，
   * 从头回放事件缓存重建正文 / 工具卡，再跟随到 end。
   */
  function attach(id: string, handlers: Handlers & { module?: string; agentId?: string } = {}) {
    stop(false)
    begin()
    runId.value = id
    const reply = reactive<ChatMsg>({ role: 'assistant', content: '', toolCalls: [], module: handlers.module, agentId: handlers.agentId })
    opts.messages().push(reply)
    handlers.onReply?.(reply)
    conn = api.agentThreads.attachRun(opts.projectId(), id, bindHandlers(reply, handlers, true))
  }

  /** 首 run 帧确认实际回答者后回填气泡身份。 */
  function applySpeaker(reply: ChatMsg, agentId: string) {
    reply.agentId = agentId
    const module = opts.moduleOf?.(agentId)
    if (module) reply.module = module
  }

  function bindHandlers(reply: ChatMsg, handlers: Handlers, attached: boolean): AgentStreamHandlers {
    return {
      onRun: (id, agentId) => {
        runId.value = id
        if (agentId) applySpeaker(reply, agentId)
        handlers.onRun?.(id, agentId)
      },
      onThinking: (ms, content) => {
        elapsedMs.value = ms
        // 工具执行期间的 thinking 心跳不应把 phase 拉回 thinking。
        if (phase.value !== 'tool' && phase.value !== 'awaiting_confirm') phase.value = 'thinking'
        if (content) reply.thinking = (reply.thinking || '') + content
        handlers.onThinking?.(ms, content)
      },
      onToken: (text) => { phase.value = 'streaming'; reply.content += text; handlers.onToken?.(text) },
      onToolCallDelta: (name, argsDelta, callId) => {
        toolName.value = name
        phase.value = 'tool'
        reply.toolCalls = applyToolDelta(reply.toolCalls || [], name, argsDelta, callId)
        handlers.onToolCallDelta?.(name, argsDelta, callId)
      },
      onToolCall: (name, args, callId) => {
        toolName.value = name
        if (phase.value !== 'awaiting_confirm') phase.value = 'tool'
        reply.toolCalls = applyToolCall(reply.toolCalls || [], name, args, callId)
        handlers.onToolCall?.(name, args, callId)
      },
      onToolStart: (name, callId) => {
        toolName.value = name
        phase.value = 'tool'
        reply.toolCalls = applyToolStart(reply.toolCalls || [], name, callId)
        handlers.onToolStart?.(name, callId)
      },
      onConfirmationRequired: (callId, argv, message) => {
        phase.value = 'awaiting_confirm'
        confirmation.value = { callId, argv, message }
        reply.toolCalls = applyToolConfirmation(reply.toolCalls || [], callId, argv)
        handlers.onConfirmationRequired?.(callId, argv, message)
      },
      onConfirmationResolved: (callId, approved) => {
        if (confirmation.value?.callId === callId) confirmation.value = null
        if (phase.value === 'awaiting_confirm') phase.value = 'tool'
        handlers.onConfirmationResolved?.(callId, approved)
      },
      onToolResult: (name, content, callId, durationMs, isError, truncated, extra) => {
        // 工具结果到达后保持 tool → thinking（等下一个 token），而非立即 streaming。
        phase.value = 'thinking'
        confirmation.value = null
        reply.toolCalls = applyToolResult(reply.toolCalls || [], name, { content, durationMs, isError, truncated }, callId)
        // SSE v4：子代理归属（parent_call_id）与文件变更块（diffs）。
        applyToolExtra(reply.toolCalls || [], callId, extra)
        handlers.onToolResult?.(name, content, callId, durationMs, isError, truncated, extra)
      },
      onToolProgress: (name, elapsed, callId) => {
        // 心跳同步运行时长（长工具期间前端可见进度，不回落 thinking）。
        elapsedMs.value = elapsed
        reply.toolCalls = applyToolProgress(reply.toolCalls || [], name, elapsed, callId)
        handlers.onToolProgress?.(name, elapsed, callId)
      },
      onUsage: (value) => { metrics.value = value; handlers.onUsage?.(value) },
      onGuardrailWarning: (event) => {
        // 护栏告警：重复调用等阈值触发。只记最新一条，界面显示提示条。
        const warning = toGuardrailWarning(event)
        if (warning) guardrail.value = warning
        handlers.onGuardrailWarning?.(event)
      },
      onPlan: (ev) => {
        plan.value = applyPlanDecision(plan.value, ev.decision)
        handlers.onPlan?.(ev)
      },
      onEnd: (reason, code) => {
        reply.toolCalls = settleToolCards(reply.toolCalls || [], reason)
        if (reason === 'timeout') {
          phase.value = 'error'
          const errorCode = code || 'llm_timeout'
          const text = agentRunFailureText({ code: errorCode })
          lastError.value = { code: errorCode, text }
          failedRunId.value = runId.value
          reply.error = text
          reply.errorCode = errorCode
          reply.retryable = true
          reply.resumable = true
        } else {
          phase.value = reason === 'canceled' ? 'canceled' : 'done'
          if (reason === 'canceled') reply.canceled = true
        }
        cleanup()
        handlers.onEnd?.(reason)
      },
      onError: (e) => {
        const err = e as Error & { code?: string; retryable?: boolean; resumable?: boolean }
        // 续接失败（事件已过期 stream_gap 等）不代表 run 失败：回到空闲，由宿主刷新消息。
        if (attached) {
          phase.value = 'idle'
          const list = opts.messages()
          const idx = list.indexOf(reply)
          if (idx >= 0) list.splice(idx, 1)
          cleanup()
          handlers.onError?.(e)
          return
        }
        reply.toolCalls = settleToolCards(reply.toolCalls || [], 'error')
        const text = agentRunFailureText(err)
        phase.value = 'error'
        lastError.value = { code: err?.code, text }
        failedRunId.value = runId.value
        reply.error = text
        reply.errorCode = err?.code
        // 后端 SSE error 帧带 retryable / resumable；缺失时按错误码映射（同一口径）。
        reply.retryable = typeof err?.retryable === 'boolean' ? err.retryable : isRetryableCode(err?.code)
        reply.resumable = typeof err?.resumable === 'boolean' ? err.resumable : isResumableCode(err?.code)
        cleanup()
        handlers.onError?.(e)
      }
    }
  }

  /** 打开会话时用历史消息里的 plan 调用重放当前计划（固定助手会话）。 */
  function seedPlan(messages: Pick<ChatMsg, 'toolCalls'>[]) {
    plan.value = replayPlanDecisions(messages)
  }

  /** 彻底清空计划（切换项目 / 新对话）。 */
  function clearPlan() {
    plan.value = null
  }

  function cleanup() {
    if (timer) clearInterval(timer)
    timer = null
    conn = null
  }

  async function resolveConfirm(approve: boolean) {
    const pending = confirmation.value
    const currentRunId = runId.value
    if (!pending || !currentRunId) return
    try {
      await api.agentThreads.confirm(opts.projectId(), currentRunId, pending.callId, approve)
      if (runId.value === currentRunId && confirmation.value?.callId === pending.callId) {
        confirmation.value = null
        if (phase.value === 'awaiting_confirm') phase.value = 'tool'
      }
    } catch (e) {
      toast.error(errorMessage(e, t('pages.agents.confirmFailed')))
    }
  }

  /**
   * cancel=true：用户点停止，关闭连接并让后端取消 run。
   * cancel=false：仅断开连接（切换会话 / 离开页面），后端 run 继续，回来后可 attach 续接。
   */
  function stop(cancel = true) {
    const active = conn
    active?.close()
    if (cancel && active) {
      const messages = opts.messages()
      const last = messages[messages.length - 1]
      if (last?.role === 'assistant') last.toolCalls = settleToolCards(last.toolCalls || [], 'canceled')
    }
    if (cancel && runId.value && active) {
      void api.agentThreads.cancel(opts.projectId(), runId.value).catch((e) => {
        toast.error(`${t('pages.agents.cancelFailed')}：${errorMessage(e, t('pages.agents.cancelFailed'))}`)
      })
    }
    if (active && phase.value !== 'error' && phase.value !== 'done') phase.value = cancel ? 'canceled' : 'idle'
    cleanup()
  }

  /**
   * 彻底清空运行状态：断开连接（不取消后端 run）并把 phase / 计时 / 错误 / 待重试 id 归零。
   * 用于「切换作用域 / 新对话」——stop(false) 只断开连接，保留的失败态会让新作用域继续显示旧错误、
   * 并提供指向旧 run 的重试按钮。
   */
  function clear() {
    stop(false)
    phase.value = 'idle'
    elapsedMs.value = 0
    toolName.value = ''
    metrics.value = null
    runId.value = ''
    lastError.value = null
    failedRunId.value = ''
    confirmation.value = null
    guardrail.value = null
  }

  return { phase, statusText, metrics, runId, sending, lastError, failedRunId, elapsedMs, confirmation, plan, guardrail, canContinue, start, attach, stop, clear, clearPlan, seedPlan, resolveConfirm }
}
