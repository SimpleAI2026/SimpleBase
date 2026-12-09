import type { AgentMessage, ChatMsg } from '@/services/types'
import { agentRunFailureText, isIterationLimitedCode, isResumableCode, isRetryableCode } from '@/utils/agent-errors'
import { settleToolCards } from '@/utils/tool-cards'

/**
 * 持久化消息 → 聊天气泡：run 状态还原失败 / 取消态；assistant 按其归属助手补 module 与路由结论。
 * `agentModule` 由调用方按 `m.agent_id` 解析（这里不依赖助手列表）。
 */
export function toChatMessage(m: AgentMessage, agentModule?: string, taskOf?: { taskId: string; turnId: string }): ChatMsg {
  const limited = m.role === 'assistant' && isIterationLimitedCode(m.error_code)
  // 两种超时都按 timeout 收尾（工具卡片按「已超时」标记）；文案由错误码决定，不在这里硬编码。
  const timedOut = m.error_code === 'llm_timeout' || m.error_code === 'run_timeout'
  const endReason = m.run_status === 'canceled' ? 'canceled' : m.run_status === 'failed'
    ? timedOut ? 'timeout' : 'error'
    : undefined
  return {
    id: m.id,
    role: m.role === 'assistant' ? 'assistant' : 'user',
    content: m.content,
    module: m.role === 'assistant' ? agentModule : undefined,
    agentId: m.role === 'assistant' ? m.agent_id : undefined,
    // 群轮次里按 run_id 找回任务归属：气泡保留「来自 Plan」引用与 taskId 绑定。
    taskId: taskOf?.taskId,
    turnId: taskOf?.turnId,
    toolCalls: m.tool_calls && endReason ? settleToolCards(m.tool_calls, endReason) : m.tool_calls,
    // 失败详情与实时路径同口径：error_message 优先，旧数据只有 error_code 时回退映射文案。
    // 预算耗尽不是失败：只标 iterationLimited，留给「继续」提示，不画成红色错误。
    error: !limited && (m.error_code || m.error_message)
      ? agentRunFailureText({ code: m.error_code, message: m.error_message })
      : undefined,
    errorCode: m.error_code,
    retryable: isRetryableCode(m.error_code),
    resumable: isResumableCode(m.error_code),
    iterationLimited: limited,
    canceled: m.run_status === 'canceled'
  }
}

/** 批量转换：`moduleOf(agentId)` 解析每条消息归属助手的 module；`taskOfRun` 可选，按 run_id 补任务归属。 */
export function toChatMessages(list: AgentMessage[], moduleOf: (agentId: string) => string | undefined, taskOfRun?: (runId: string) => { taskId: string; turnId: string } | undefined): ChatMsg[] {
  return list.map((m) => toChatMessage(m, moduleOf(m.agent_id ?? ''), m.run_id ? taskOfRun?.(m.run_id) : undefined))
}
