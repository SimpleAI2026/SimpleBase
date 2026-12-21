import { computed, reactive, ref } from 'vue'
import { api } from '@/services/api'
import { t } from '@/locales'
import { toast } from 'vue-sonner'
import { errorMessage } from '@/utils/format'
import { replayPlanDecisions } from '@/utils/plan-replay'
import { settleToolCards } from '@/utils/tool-cards'
import type { AgentPlanDecision, AgentQuestionAnswerRequest, AgentQuestionEvent, AgentRunMetrics, ChatMsg, LlmStreamConnection } from '@/services/types'
import type { GuardrailWarning } from '@/components/agent/agent-view'
import {
  createConversationHandlers,
  type AgentPhase,
  type ConversationHandlers,
  type ConversationHandlerState
} from '@/composables/agent-conversation-handlers'

export type { AgentPhase } from '@/composables/agent-conversation-handlers'

function statusTextFor(
  phase: AgentPhase,
  elapsedMs: number,
  toolName: string,
  metrics: AgentRunMetrics | null,
  lastError: { text: string } | null
): string {
  const secs = Math.floor(elapsedMs / 1000)
  if (phase === 'thinking') return t('agentPhase.thinking', { s: secs })
  if (phase === 'awaiting_confirm') return t('agentPhase.awaitingConfirm')
  if (phase === 'awaiting_answer') return t('agentPhase.awaitingAnswer')
  if (phase === 'tool') return t('agentPhase.tool', { name: toolName })
  if (phase === 'streaming') return t('agentPhase.streaming', { s: secs })
  if (phase === 'done' && metrics) {
    return t('agentPhase.done', {
      secs: (metrics.duration_ms / 1000).toFixed(1),
      tokens: metrics.prompt_tokens + metrics.completion_tokens,
      calls: metrics.tool_calls
    })
  }
  if (phase === 'canceled') return t('agentPhase.canceled')
  if (phase === 'error') return lastError?.text || t('agentPhase.runFailed')
  return ''
}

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
  /** 等待用户回答的问题（run 停下等人，不判失败；回答后同一 run 继续）。 */
  const question = ref<AgentQuestionEvent | null>(null)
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

  const state: ConversationHandlerState = {
    phase, elapsedMs, toolName, metrics, runId, lastError, failedRunId, confirmation, question, plan, guardrail
  }
  const bindHandlers = createConversationHandlers({
    state,
    messages: () => opts.messages(),
    applySpeaker,
    cleanup
  })

  const sending = computed(() => phase.value === 'thinking' || phase.value === 'streaming' || phase.value === 'tool' || phase.value === 'awaiting_confirm' || phase.value === 'awaiting_answer')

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

  const statusText = computed(() =>
    statusTextFor(phase.value, elapsedMs.value, toolName.value, metrics.value, lastError.value)
  )

  function begin() {
    phase.value = 'thinking'
    elapsedMs.value = 0
    toolName.value = ''
    metrics.value = null
    runId.value = ''
    lastError.value = null
    failedRunId.value = ''
    confirmation.value = null
    question.value = null
    guardrail.value = null
    started = Date.now()
    timer = setInterval(() => { elapsedMs.value = Date.now() - started }, 1000)
  }

  function start(
    body: { content: string; mentions: { agent_id: string }[]; module?: string; agentId?: string; retry_of_run_id?: string; continue_of_run_id?: string },
    handlers: ConversationHandlers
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
  function attach(id: string, handlers: ConversationHandlers & { module?: string; agentId?: string } = {}) {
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
   * 回答提问：submit 提交答案 / 选项，decline 表示无法处理。
   *
   * 失败时保留问题卡让用户重试（与 resolveConfirm 同一口径）：静默清空会让
   * 用户以为答案已提交，而 run 仍在等待。
   */
  async function resolveQuestion(body: AgentQuestionAnswerRequest) {
    const pending = question.value
    const currentRunId = runId.value
    if (!pending || !currentRunId) return
    try {
      await api.agentThreads.answerQuestion(opts.projectId(), currentRunId, pending.callId, body)
      if (runId.value === currentRunId && question.value?.callId === pending.callId) {
        question.value = null
        if (phase.value === 'awaiting_answer') phase.value = 'thinking'
      }
    } catch (e) {
      toast.error(errorMessage(e, t('pages.agents.answerFailed')))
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
    question.value = null
    guardrail.value = null
  }

  return { phase, statusText, metrics, runId, sending, lastError, failedRunId, elapsedMs, confirmation, question, plan, guardrail, canContinue, start, attach, stop, clear, clearPlan, seedPlan, resolveConfirm, resolveQuestion }
}
