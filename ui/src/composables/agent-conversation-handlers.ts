// 文件说明：agent-conversation-handlers.ts — 单助手会话的 SSE 回调绑定（从 useAgentConversation 拆出）。
//
// 调用架构：useAgentConversation → createConversationHandlers；共享状态 refs 与清理回调经参数注入。
import type { Ref } from 'vue'
import type {
  AgentPlanDecision,
  AgentQuestionEvent,
  AgentRunMetrics,
  AgentStreamHandlers,
  ChatMsg
} from '@/services/types'
import { agentRunFailureText, isResumableCode, isRetryableCode } from '@/utils/agent-errors'
import {
  applyToolCall,
  applyToolConfirmation,
  applyToolDelta,
  applyToolProgress,
  applyToolResult,
  applyToolStart,
  settleToolCards
} from '@/utils/tool-cards'
import { applyPlanDecision } from '@/utils/plan-replay'
import { applyToolExtra, toGuardrailWarning, type GuardrailWarning } from '@/components/agent/agent-view'

/** 运行阶段：前端必须追踪流式回调，工具期间不回落。 */
export type AgentPhase = 'idle' | 'thinking' | 'streaming' | 'tool' | 'awaiting_confirm' | 'awaiting_answer' | 'done' | 'error' | 'canceled'

export type ConversationHandlers = AgentStreamHandlers & { onReply?: (reply: ChatMsg) => void }

export interface ConversationHandlerState {
  phase: Ref<AgentPhase>
  elapsedMs: Ref<number>
  toolName: Ref<string>
  metrics: Ref<AgentRunMetrics | null>
  runId: Ref<string>
  lastError: Ref<{ code?: string; text: string } | null>
  failedRunId: Ref<string>
  confirmation: Ref<{ callId: string; argv: string[]; message: string } | null>
  question: Ref<AgentQuestionEvent | null>
  plan: Ref<AgentPlanDecision | null>
  guardrail: Ref<GuardrailWarning | null>
}

export interface ConversationHandlerDeps {
  state: ConversationHandlerState
  messages: () => ChatMsg[]
  applySpeaker: (reply: ChatMsg, agentId: string) => void
  cleanup: () => void
}

export function createConversationHandlers(deps: ConversationHandlerDeps) {
  const { phase, elapsedMs, toolName, metrics, runId, lastError, failedRunId, confirmation, question, plan, guardrail } = deps.state

  return function bindHandlers(reply: ChatMsg, handlers: ConversationHandlers, attached: boolean): AgentStreamHandlers {
    return {
      onRun: (id, agentId) => {
        runId.value = id
        reply.runId = id
        if (agentId) deps.applySpeaker(reply, agentId)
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
      onQuestionRequired: (ev) => {
        // 提问：run 停下来等人，不判失败；不消耗再规划预算，回答后同一 run 继续。
        phase.value = 'awaiting_answer'
        question.value = ev
        handlers.onQuestionRequired?.(ev)
      },
      onQuestionResolved: (ev) => {
        if (question.value?.callId === ev.callId) question.value = null
        if (phase.value === 'awaiting_answer') phase.value = 'thinking'
        handlers.onQuestionResolved?.(ev)
      },
      onToolResult: (name, content, callId, durationMs, isError, truncated, extra) => {
        // 工具结果到达后保持 tool → thinking（等下一个 token），而非立即 streaming。
        phase.value = 'thinking'
        confirmation.value = null
        question.value = null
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
        deps.cleanup()
        handlers.onEnd?.(reason)
      },
      onError: (e) => {
        const err = e as Error & { code?: string; retryable?: boolean; resumable?: boolean }
        // 续接失败（事件已过期 stream_gap 等）不代表 run 失败：回到空闲，由宿主刷新消息。
        if (attached) {
          phase.value = 'idle'
          const list = deps.messages()
          const idx = list.indexOf(reply)
          if (idx >= 0) list.splice(idx, 1)
          deps.cleanup()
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
        deps.cleanup()
        handlers.onError?.(e)
      }
    }
  }
}
