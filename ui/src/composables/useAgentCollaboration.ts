// useAgentCollaboration：协作轮次的状态索引。
//
// 为什么单独一个 composable：
//   一轮会产生多个任务、多个子 run、可能还有人任务。旧的 useAgentConversation
//   只有单个 runId + 单个 confirmation，无法表达这种结构，硬塞进去会让两处状态
//   互相覆盖。这里把「轮次 / 任务 / 子 run / 审批」分层索引，页面只读派生状态。
//
// 关键点：
//   - 子 run 的 token/tool 事件按 runId 归到对应任务，不再拼成一整段正文；
//   - 审批按 `runId + callId` 索引，多个助手同时等确认时不会互相覆盖；
//   - 事件按 seq 去重（重连会重放），保证任务状态单调前进。
//
// 结构（A-01 拆分）：事件应用在 agent-collab-events.ts、Plan 与确认在
// agent-collab-plan.ts（工厂注入共享 refs）；本文件保留生命周期（连接、重连、
// 发起 / 续接 / 取消 / 重试 / 回复）与 buildHandlers 的帧分发。
import { computed, reactive, ref } from 'vue'
import { api } from '@/services/api'
import { settleToolCards } from '@/utils/tool-cards'
import { agentRunFailureText } from '@/utils/agent-errors'
import type {
  AgentMentionTarget,
  AgentQuestionAnswerRequest,
  AgentTask,
  AgentTurn,
  AgentThreadKind,
  AgentTurnRequest,
  ChatMsg,
  LlmStreamConnection
} from '@/services/types'
import { createCollabEvents, type PendingConfirmation, type PendingPlan, type PendingQuestion, type TaskRuntime } from './agent-collab-events'
import { createCollabPlan } from './agent-collab-plan'
import { createCollabHandlers, type CollabHandlerState } from './agent-collab-handlers'

export type { PendingConfirmation, PendingPlan, PendingQuestion, TaskRuntime, CollabEventsDeps } from './agent-collab-events'
export type { CollabPlanDeps } from './agent-collab-plan'

export interface UseAgentCollaborationOptions {
  projectId: () => string
  /** 现有会话消息（由页面持有）：工具卡与正文仍写回这里。 */
  messages: () => ChatMsg[]
  /** 轮次结束回调（页面据此刷新会话列表与待办）。 */
  onTurnEnd?: () => void
  /** 轮次结束后以落库消息刷新当前会话（正文与工具卡的最终形态）。 */
  reloadMessages?: () => void
  onError?: (e: unknown) => void
}

export function useAgentCollaboration(opts: UseAgentCollaborationOptions) {
  /** 当前轮次快照（null 表示没有活动轮次）。 */
  const turn = ref<AgentTurn | null>(null)
  const pendingPlan = ref<PendingPlan | null>(null)
  const confirmingPlan = ref(false)
  /** 任务运行态（key = taskId）。 */
  const runtimes = reactive<Record<string, TaskRuntime>>({})
  /** 待确认（key = `${runId}:${callId}`）。 */
  const confirmations = reactive<Record<string, PendingConfirmation>>({})
  /** 待回答的提问（key = `${runId}:${callId}`）：run 停下等人，不判轮次失败。 */
  const questions = reactive<Record<string, PendingQuestion>>({})
  /** 本轮是否正在跑（含 Plan 决策期）。 */
  const running = ref(false)
  /** 已处理的最大事件序号（重连去重）。 */
  let lastSeq = 0
  /** 当前连接。 */
  let connection: LlmStreamConnection | null = null
  /**
   * 子 run 的二级续接（runId → 连接）：task 帧带 run_id 时为该 run 单独续接事件缓存，
   * token / 工具帧实时写进对应任务气泡；run 结束、轮次结束或离开会话时关闭。
   */
  const subRuns = new Map<string, LlmStreamConnection>()
  /** 已发送的幂等键：同一次发送重试时复用，避免重复建轮次。 */
  const pendingKey = { value: '' }
  /** 当前帧归属（由 onFrameContext 维护）：多助手串行时定位任务。 */
  const frame = { runId: '', agentId: '' }

  const events = createCollabEvents({
    turn,
    runtimes,
    messages: opts.messages,
    frameContext: () => ({ runId: frame.runId, agentId: frame.agentId })
  })
  const plan = createCollabPlan({
    turn,
    pendingPlan,
    running,
    confirmingPlan,
    projectId: opts.projectId,
    onError: opts.onError,
    reloadMessages: () => opts.reloadMessages?.(),
    ensureTurnContainer: events.ensureTurnContainer,
    ensureRuntime: events.ensureRuntime,
    ensureBubble: events.ensureBubble,
    syncTasks: events.syncTasks,
    detach: () => detach(),
    attach: (turnId, after) => attach(turnId, after)
  })

  const state: CollabHandlerState = { turn, pendingPlan, running, runtimes, confirmations, questions, frame, pendingKey }
  const handlers = createCollabHandlers({
    state,
    events,
    plan,
    attachTaskRun: (runId) => attachTaskRun(runId),
    closeSubRuns: () => closeSubRuns(),
    refresh: (id) => refresh(id),
    settleRuntime: (rt, reason, code) => settleRuntime(rt, reason, code),
    detach: () => detach(),
    reloadMessages: opts.reloadMessages,
    onTurnEnd: opts.onTurnEnd,
    onError: opts.onError
  })

  const tasks = computed(() => turn.value?.tasks ?? [])
  /** Plan 栅栏决策中（输入区状态条显示「Plan 决策中…」）。 */
  const planning = computed(() => turn.value?.status === 'planning' && running.value)
  const waitingHuman = computed(() => tasks.value.some((t) => t.status === 'waiting_human'))
  const confirmationList = computed(() => Object.values(confirmations))
  const questionList = computed(() => Object.values(questions))
  const progress = computed(() => {
    const list = tasks.value
    const done = list.filter((t) => t.status === 'completed').length
    return { done, total: list.length }
  })

  /** 任务对应的助手/人目标（页面用名称渲染身份）。 */
  function taskBySeq(seq: number): AgentTask | undefined {
    return tasks.value.find((t) => t.seq === seq)
  }

  /**
   * 发起一轮（多目标 @）。
   *
   * 消息流结构：用户消息 → 每个任务一条 assistant 气泡（带身份）→ 汇总。
   * 气泡在任务首次出现时创建，后续 token / 工具事件都写进对应任务的气泡，
   * 不会把多个助手的输出拼成一段。
   */
  function start(threadId: string, content: string, mentions: AgentMentionTarget[], threadKind?: AgentThreadKind): void {
    const projectId = opts.projectId()
    if (!projectId || !threadId) return
    detach()
    running.value = true
    lastSeq = 0
    turn.value = null
    pendingPlan.value = null
    frame.runId = ''
    frame.agentId = ''
    events.clearRuntimes()
    for (const key of Object.keys(confirmations)) delete confirmations[key]
    for (const key of Object.keys(questions)) delete questions[key]
    const req: AgentTurnRequest = {
      content,
      mentions,
      idempotencyKey: pendingKey.value || crypto.randomUUID(),
      threadKind
    }
    pendingKey.value = req.idempotencyKey || ''
    const body = opts.messages()
    body.push({ role: 'user', content })
    connection = api.agentThreads.streamTurn(projectId, threadId, req, handlers.buildHandlers())
  }

  function settleRuntime(rt: TaskRuntime, reason?: string, code?: string): void {
    rt.toolCalls = settleToolCards(rt.toolCalls, reason)
    events.syncToolCards(rt)
    if (reason !== 'timeout') return
    // 结束帧带回实际错误码：run_timeout（空闲/硬上限）与 llm_timeout（上游超时）文案不同。
    const errorCode = code || 'llm_timeout'
    const text = agentRunFailureText({ code: errorCode })
    rt.error = text
    const bubble = events.bubbleOf(rt.task)
    if (bubble) {
      bubble.error = text
      bubble.errorCode = errorCode
      bubble.retryable = true
      bubble.resumable = true
    }
  }

  /**
   * 为任务的子 run 打开续接连接（幂等）。帧一律按该 run 归属：内容写进任务气泡，
   * 审批按 run + call 索引（与轮次流里的审批帧幂等）；run 结束或出错只关闭本连接，
   * 最终正文以任务完成帧的结果与轮次结束后的消息刷新为准。
   */
  function attachTaskRun(runId: string): void {
    if (!runId || subRuns.has(runId)) return
    const rt = events.runtimeByRun(runId)
    if (rt) rt.runId = runId
    subRuns.set(runId, { close: () => undefined })
    const conn = api.agentThreads.attachRun(opts.projectId(), runId, {
      ...handlers.contentHandlers({ runId }),
      onRun: (id) => {
        const runtime = events.runtimeByRun(id) ?? rt
        if (runtime) runtime.runId = id
      },
      onEnd: (reason, code) => {
        const runtime = events.runtimeByRun(runId) ?? rt
        if (runtime) settleRuntime(runtime, reason, code)
        closeSubRun(runId)
      },
      onError: () => closeSubRun(runId)
    })
    subRuns.set(runId, conn ?? { close: () => undefined })
  }

  function closeSubRun(runId: string): void {
    const conn = subRuns.get(runId)
    subRuns.delete(runId)
    conn?.close()
  }

  function closeSubRuns(): void {
    for (const runId of [...subRuns.keys()]) closeSubRun(runId)
  }

  /**
   * 放行 / 拒绝一条待确认的工具调用（协作会话的行内确认卡）。
   * 成功后从待办表移除；失败交给页面提示，卡片保留让用户重试。
   */
  async function resolveConfirmation(pending: PendingConfirmation, approve: boolean): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId || !pending.runId) return
    try {
      await api.agentThreads.confirm(projectId, pending.runId, pending.callId, approve)
      delete confirmations[`${pending.runId}:${pending.callId}`]
    } catch (e) {
      // 放行失败：卡片保留让用户重试，错误交给页面统一提示。
      opts.onError?.(e)
    }
  }

  /**
   * 回答群轮次里某个子 run 的提问。
   *
   * 失败时保留卡片让用户重试（与审批同口径）：静默清空会让用户以为答案已提交，
   * 而子 run 仍在等待。
   */
  async function resolveQuestion(pending: PendingQuestion, body: AgentQuestionAnswerRequest): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId || !pending.runId) return
    try {
      await api.agentThreads.answerQuestion(projectId, pending.runId, pending.callId, body)
      delete questions[`${pending.runId}:${pending.callId}`]
    } catch (e) {
      opts.onError?.(e)
    }
  }

  /** 清理连接（切换会话/页面卸载）。只断开 SSE，不取消后端轮次。 */
  function detach(): void {
    connection?.close()
    connection = null
    closeSubRuns()
  }

  /** 导航边界：清理当前前台状态，后台轮次继续由服务端执行。 */
  function clear(): void {
    detach()
    running.value = false
    turn.value = null
    pendingPlan.value = null
    confirmingPlan.value = false
    lastSeq = 0
    pendingKey.value = ''
    frame.runId = ''
    frame.agentId = ''
    events.clearRuntimes()
    for (const key of Object.keys(confirmations)) delete confirmations[key]
    for (const key of Object.keys(questions)) delete questions[key]
  }

  /** 从最新已消费序号续接后台轮次。 */
  function attach(turnId: string, after = lastSeq): void {
    const projectId = opts.projectId()
    if (!projectId || !turnId) return
    detach()
    running.value = true
    connection = api.agentThreads.attachTurn(projectId, turnId, after, handlers.buildHandlers())
  }

  /** 停止整轮：断开连接并请求服务端取消。 */
  async function cancel(): Promise<void> {
    detach()
    running.value = false
    const t = turn.value
    const projectId = opts.projectId()
    if (!t || !projectId) return
    try {
      turn.value = await api.agentTurns.act(projectId, t.id, { action: 'cancel' })
      for (const rt of Object.values(runtimes)) settleRuntime(rt, 'canceled')
    } catch (e) {
      opts.onError?.(e)
    }
  }

  function taskVersion(taskId: string): number | undefined {
    return tasks.value.find((task) => task.id === taskId)?.version
  }

  /** 重试单个失败任务。 */
  async function retryTask(taskId: string): Promise<void> {
    const t = turn.value
    const projectId = opts.projectId()
    if (!t || !projectId) return
    detach()
    try {
      turn.value = await api.agentTurns.act(projectId, t.id, { action: 'retry_task', taskId, expectedVersion: taskVersion(taskId) })
      events.syncTasks(turn.value.tasks)
      running.value = true
      attach(t.id, turn.value.lastEventSeq)
      opts.onTurnEnd?.()
    } catch (e) {
      opts.onError?.(e)
    }
  }

  /** 继续本轮：重置失败 / 中断的未完成任务并重新推进（已完成任务保留结果）。 */
  async function resume(turnId: string): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId || !turnId) return
    detach()
    try {
      turn.value = await api.agentTurns.act(projectId, turnId, { action: 'resume' })
      events.syncTasks(turn.value.tasks)
      running.value = turn.value.status === 'running' || turn.value.status === 'planning'
      if (running.value) attach(turn.value.id, turn.value.lastEventSeq)
      opts.onTurnEnd?.()
    } catch (e) {
      opts.onError?.(e)
    }
  }

  /** 人工回复（继续 / 无法处理）。 */
  async function replyHuman(taskId: string, outcome: 'continue' | 'unable', text?: string): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    const task = tasks.value.find((t) => t.id === taskId)
    detach()
    try {
      turn.value = await api.agentTurns.reply(projectId, taskId, {
        outcome,
        text,
        expectedVersion: task?.version
      })
      events.syncTasks(turn.value.tasks)
      running.value = turn.value.status === 'running' || turn.value.status === 'planning'
      if (running.value) attach(turn.value.id, turn.value.lastEventSeq)
      opts.onTurnEnd?.()
    } catch (e) {
      opts.onError?.(e)
    }
  }

  /** 刷新轮次快照（重连/回前台）。 */
  async function refresh(turnId: string): Promise<AgentTurn | null> {
    const projectId = opts.projectId()
    if (!projectId) return null
    try {
      const fresh = await api.agentTurns.get(projectId, turnId)
      turn.value = fresh
      events.syncTasks(fresh.tasks)
      pendingPlan.value = fresh.status === 'awaiting_plan_confirm' && fresh.plan
        ? { turnId: fresh.id, decision: fresh.plan.decision }
        : null
      running.value = fresh.status === 'running' || fresh.status === 'planning'
      if (running.value) attach(fresh.id, fresh.lastEventSeq)
      return fresh
    } catch (e) {
      opts.onError?.(e)
      return null
    }
  }

  /** 事件序号去重：返回 true 表示该帧应当被处理。 */
  function acceptSeq(seq: number | undefined): boolean {
    if (!seq) return true
    if (seq <= lastSeq) return false
    lastSeq = seq
    return true
  }

  return {
    turn,
    pendingPlan,
    confirmingPlan,
    runtimes,
    confirmations,
    running,
    planning,
    tasks,
    waitingHuman,
    confirmationList,
    resolveConfirmation,
    questionList,
    resolveQuestion,
    progress,
    start,
    detach,
    clear,
    attach,
    cancel,
    confirmPlan: plan.confirmPlan,
    retryTask,
    resume,
    replyHuman,
    refresh,
    syncTasks: events.syncTasks,
    applyTaskEvent: events.applyTaskEvent,
    runtimeOf: events.runtimeOf,
    taskBySeq,
    acceptSeq,
    ensureRuntime: events.ensureRuntime
  }
}
