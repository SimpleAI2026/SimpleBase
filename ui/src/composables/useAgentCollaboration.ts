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
import { applyToolCall, applyToolConfirmation, applyToolDelta, applyToolProgress, applyToolResult, applyToolStart, settleToolCards } from '@/utils/tool-cards'
import { agentRunFailureText } from '@/utils/agent-errors'
import { applyToolExtra } from '@/components/agent/agent-view'
import type {
  AgentMentionTarget,
  AgentTask,
  AgentStreamHandlers,
  AgentTurn,
  AgentThreadKind,
  AgentTurnRequest,
  ChatMsg,
  LlmStreamConnection
} from '@/services/types'
import { createCollabEvents, type PendingConfirmation, type PendingPlan, type TaskRuntime } from './agent-collab-events'
import { createCollabPlan } from './agent-collab-plan'

export type { PendingConfirmation, PendingPlan, TaskRuntime, CollabEventsDeps } from './agent-collab-events'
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
  let pendingKey = ''
  /** 当前帧归属（由 onFrameContext 维护）：多助手串行时定位任务。 */
  let currentRunId = ''
  let currentAgentId = ''

  const events = createCollabEvents({
    turn,
    runtimes,
    messages: opts.messages,
    frameContext: () => ({ runId: currentRunId, agentId: currentAgentId })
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

  const tasks = computed(() => turn.value?.tasks ?? [])
  /** Plan 栅栏决策中（输入区状态条显示「Plan 决策中…」）。 */
  const planning = computed(() => turn.value?.status === 'planning' && running.value)
  const waitingHuman = computed(() => tasks.value.some((t) => t.status === 'waiting_human'))
  const confirmationList = computed(() => Object.values(confirmations))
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
    currentRunId = ''
    currentAgentId = ''
    events.clearRuntimes()
    for (const key of Object.keys(confirmations)) delete confirmations[key]
    const req: AgentTurnRequest = {
      content,
      mentions,
      idempotencyKey: pendingKey || crypto.randomUUID(),
      threadKind
    }
    pendingKey = req.idempotencyKey || ''
    const body = opts.messages()
    body.push({ role: 'user', content })
    connection = api.agentThreads.streamTurn(projectId, threadId, req, buildHandlers())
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
      ...contentHandlers({ runId }),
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

  /** token / 工具 / 审批帧的共用映射（轮次流与子 run 续接同一口径）。 */
  function contentHandlers(scope?: { runId: string }): AgentStreamHandlers {
    return {
      onThinking: (_ms, text) => {
        const rt = events.activeRuntime(scope)
        if (rt && text) rt.thinking += text
      },
      onToken: (text) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.content += text
        const bubble = events.bubbleOf(rt.task)
        if (bubble) bubble.content = rt.content
      },
      onToolCall: (name: string, args: string, callId?: string, parentCallId?: string) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.toolCalls = applyToolCall(rt.toolCalls, name, args, callId)
        // 子代理调用：记住父调用，界面按 parent_call_id 嵌套渲染。
        applyToolExtra(rt.toolCalls, callId, parentCallId ? { parentCallId, diffs: [] } : undefined)
        events.syncToolCards(rt)
      },
      onToolCallDelta: (name, argsDelta, callId) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.toolCalls = applyToolDelta(rt.toolCalls, name, argsDelta, callId)
        events.syncToolCards(rt)
      },
      onToolStart: (name, callId) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.toolCalls = applyToolStart(rt.toolCalls, name, callId)
        events.syncToolCards(rt)
      },
      onToolProgress: (name, elapsed, callId) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.toolCalls = applyToolProgress(rt.toolCalls, name, elapsed, callId)
        events.syncToolCards(rt)
      },
      onToolResult: (name, content, callId, durationMs, isError, truncated, extra) => {
        const rt = events.activeRuntime(scope)
        if (!rt) return
        rt.toolCalls = applyToolResult(rt.toolCalls, name, { content, durationMs, isError, truncated }, callId)
        // SSE v4：子代理归属（parent_call_id）与文件变更块（diffs）。
        applyToolExtra(rt.toolCalls, callId, extra)
        events.syncToolCards(rt)
      },
      onConfirmationRequired: (callId, argv, message) => {
        // 审批按 run + call 索引：多个助手同时等确认时互不覆盖。
        const rt = events.activeRuntime(scope)
        const runId = rt?.runId || currentRunId || ''
        confirmations[`${runId}:${callId}`] = { runId, callId, argv, message }
        if (rt) {
          const next = applyToolConfirmation(rt.toolCalls, callId, argv)
          if (next !== rt.toolCalls) {
            rt.toolCalls = next
            events.syncToolCards(rt)
          }
        }
      },
      onConfirmationResolved: (callId) => {
        for (const key of Object.keys(confirmations)) {
          if (confirmations[key].callId === callId) delete confirmations[key]
        }
      }
    }
  }

  /** buildHandlers 把 SSE 帧映射到「轮次 / 任务 / 子 run」三层状态。 */
  function buildHandlers(): AgentStreamHandlers {
    return {
      // 帧归属：多助手串行时靠它把 token / 工具 / 审批路由到正确任务。
      onFrameContext: (ctx) => {
        if (ctx.runId) currentRunId = ctx.runId
        if (ctx.agentId) currentAgentId = ctx.agentId
      },
      onPlan: (ev) => plan.applyPlan(ev),
      onPlanConfirmation: (ev) => plan.applyPlanConfirmation(ev),
      onProgress: (ev) => plan.applyProgress(ev),
      onTask: (ev) => {
        events.applyTaskEvent(ev)
        // 任务开始执行且带 run_id：为该子 run 续接内容帧（断线重连回放时同样触发）。
        if (ev.runId && ev.status === 'running') attachTaskRun(ev.runId)
      },
      onHuman: (ev) => {
        const task = events.upsertTask({
          id: ev.taskId ?? `seq-${ev.index}`,
          seq: ev.index,
          targetKind: 'human',
          targetId: ev.humanId ?? '',
          instruction: ev.message ?? '',
          status: 'waiting_human'
        })
        events.ensureRuntime(task).task = task
        running.value = false
      },
      onTurn: (ev) => {
        if (ev.turnId) events.ensureTurnContainer(ev.turnId)
        if (!turn.value) return
        turn.value.status = ev.status as AgentTurn['status']
        running.value = ev.status === 'running' || ev.status === 'planning'
        if (ev.status === 'awaiting_plan_confirm' && turn.value.plan) {
          pendingPlan.value = { turnId: turn.value.id, decision: turn.value.plan.decision }
        }
      },
      ...contentHandlers(),
      onEnd: () => {
        running.value = false
        pendingKey = ''
        for (const rt of Object.values(runtimes)) settleRuntime(rt, 'interrupted')
        // 结束后拉一次快照：以服务端任务状态为准（含 failed/blocked）。
        const id = turn.value?.id
        if (id) void refresh(id)
        closeSubRuns()
        // 以落库消息刷新当前会话（正文与工具卡的最终形态），再做页面级的收尾。
        opts.reloadMessages?.()
        opts.onTurnEnd?.()
      },
      onError: (e) => {
        detach()
        running.value = false
        pendingKey = ''
        opts.onError?.(e)
      }
    }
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
    pendingKey = ''
    currentRunId = ''
    currentAgentId = ''
    events.clearRuntimes()
    for (const key of Object.keys(confirmations)) delete confirmations[key]
  }

  /** 从最新已消费序号续接后台轮次。 */
  function attach(turnId: string, after = lastSeq): void {
    const projectId = opts.projectId()
    if (!projectId || !turnId) return
    detach()
    running.value = true
    connection = api.agentThreads.attachTurn(projectId, turnId, after, buildHandlers())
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
