// 文件说明：agent-collab-handlers.ts — 协作轮次的 SSE 帧 → 状态映射（从 useAgentCollaboration 拆出）。
//
// 调用架构：useAgentCollaboration → createCollabHandlers；共享状态（turn/runtimes/confirmations/questions）
// 与生命周期回调经参数注入，本层不持有连接与重连状态机。
import type { Ref } from 'vue'
import type { AgentStreamHandlers, AgentTurn } from '@/services/types'
import { applyToolCall, applyToolConfirmation, applyToolDelta, applyToolProgress, applyToolResult, applyToolStart } from '@/utils/tool-cards'
import { applyToolExtra } from '@/components/agent/agent-view'
import type { CollabEvents, PendingConfirmation, PendingPlan, PendingQuestion, TaskRuntime } from './agent-collab-events'
import type { CollabPlan } from './agent-collab-plan'

export interface CollabHandlerState {
  turn: Ref<AgentTurn | null>
  pendingPlan: Ref<PendingPlan | null>
  running: Ref<boolean>
  runtimes: Record<string, TaskRuntime>
  confirmations: Record<string, PendingConfirmation>
  questions: Record<string, PendingQuestion>
  /** 当前帧归属（由 onFrameContext 维护）：多助手串行时定位任务。 */
  frame: { runId: string; agentId: string }
  /** 已发送的幂等键：同一次发送重试时复用，避免重复建轮次。 */
  pendingKey: { value: string }
}

export interface CollabHandlerDeps {
  state: CollabHandlerState
  events: CollabEvents
  plan: CollabPlan
  attachTaskRun: (runId: string) => void
  closeSubRuns: () => void
  refresh: (turnId: string) => Promise<unknown>
  settleRuntime: (rt: TaskRuntime, reason?: string, code?: string) => void
  detach: () => void
  reloadMessages?: () => void
  onTurnEnd?: () => void
  onError?: (e: unknown) => void
}

export function createCollabHandlers(deps: CollabHandlerDeps) {
  const { state, events, plan } = deps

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
        const runId = rt?.runId || state.frame.runId || ''
        state.confirmations[`${runId}:${callId}`] = { runId, callId, argv, message }
        if (rt) {
          const next = applyToolConfirmation(rt.toolCalls, callId, argv)
          if (next !== rt.toolCalls) {
            rt.toolCalls = next
            events.syncToolCards(rt)
          }
        }
      },
      onConfirmationResolved: (callId) => {
        for (const key of Object.keys(state.confirmations)) {
          if (state.confirmations[key].callId === callId) delete state.confirmations[key]
        }
      },
      onQuestionRequired: (ev) => {
        // 提问按 run + call 索引，与审批同口径；轮次状态不动，回答后同一个子 run 继续。
        const rt = events.activeRuntime(scope)
        const runId = rt?.runId || state.frame.runId || ''
        const taskId = rt?.task.id
        state.questions[`${runId}:${ev.callId}`] = { runId, callId: ev.callId, taskId, question: ev }
      },
      onQuestionResolved: (ev) => {
        for (const key of Object.keys(state.questions)) {
          if (state.questions[key].callId === ev.callId) delete state.questions[key]
        }
      }
    }
  }

  /** buildHandlers 把 SSE 帧映射到「轮次 / 任务 / 子 run」三层状态。 */
  function buildHandlers(): AgentStreamHandlers {
    return {
      // 帧归属：多助手串行时靠它把 token / 工具 / 审批路由到正确任务。
      onFrameContext: (ctx) => {
        if (ctx.runId) state.frame.runId = ctx.runId
        if (ctx.agentId) state.frame.agentId = ctx.agentId
      },
      onPlan: (ev) => plan.applyPlan(ev),
      onPlanConfirmation: (ev) => plan.applyPlanConfirmation(ev),
      onProgress: (ev) => plan.applyProgress(ev),
      onTask: (ev) => {
        events.applyTaskEvent(ev)
        // 任务开始执行且带 run_id：为该子 run 续接内容帧（断线重连回放时同样触发）。
        if (ev.runId && ev.status === 'running') deps.attachTaskRun(ev.runId)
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
        state.running.value = false
      },
      onTurn: (ev) => {
        if (ev.turnId) events.ensureTurnContainer(ev.turnId)
        const current = state.turn.value
        if (!current) return
        current.status = ev.status as AgentTurn['status']
        state.running.value = ev.status === 'running' || ev.status === 'planning'
        if (ev.status === 'awaiting_plan_confirm' && current.plan) {
          state.pendingPlan.value = { turnId: current.id, decision: current.plan.decision }
        }
      },
      ...contentHandlers(),
      onEnd: () => {
        state.running.value = false
        state.pendingKey.value = ''
        for (const rt of Object.values(state.runtimes)) deps.settleRuntime(rt, 'interrupted')
        // 结束后拉一次快照：以服务端任务状态为准（含 failed/blocked）。
        const id = state.turn.value?.id
        if (id) void deps.refresh(id)
        deps.closeSubRuns()
        // 以落库消息刷新当前会话（正文与工具卡的最终形态），再做页面级的收尾。
        deps.reloadMessages?.()
        deps.onTurnEnd?.()
      },
      onError: (e) => {
        deps.detach()
        state.running.value = false
        state.pendingKey.value = ''
        deps.onError?.(e)
      }
    }
  }

  return { contentHandlers, buildHandlers }
}
