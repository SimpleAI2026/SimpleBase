// agent-errors.ts：云助手错误码 → 用户文案（planv4.1 BUG-05）。
// 后端错误码见 internal/gocloudagent/errors.go；未知码回退原始 message。
//
// 文案统一走 i18n：
// 这里只映射 key，不存中文字面量；组件外没有 useI18n 上下文，用 i18n.global.t。
import { t } from '../locales'

export interface AgentError {
  code?: string
  message?: string
}

const CODE_KEYS: Record<string, string> = {
  llm_not_configured: 'error.codes.llm_not_configured',
  llm_auth_failed: 'error.codes.llm_auth_failed',
  llm_rate_limited: 'error.codes.llm_rate_limited',
  llm_timeout: 'error.codes.llm_timeout',
  run_timeout: 'error.codes.run_timeout',
  llm_upstream_error: 'error.codes.llm_upstream_error',
  llm_model_not_allowed: 'error.codes.llm_model_not_allowed',
  agent_thread_busy: 'error.codes.agent_thread_busy',
  quota_exceeded: 'error.codes.quota_exceeded',
  invalid_retry: 'error.codes.invalid_retry',
  // 只读实例：建会话需要写权限（planv6.7 F12 / Q10）。给出直白原因，而不是后端原话。
  writer_unavailable: 'error.codes.writer_unavailable',
  // planv6.8 §13：群轮次与 Plan 栅栏的错误码（SSE v3）。
  turn_busy: 'error.codes.turn_busy',
  turn_conflict: 'error.codes.turn_conflict',
  routing_failed: 'error.codes.routing_failed',
  invalid_dispatch_graph: 'error.codes.invalid_dispatch_graph',
  agent_not_in_tag: 'error.codes.agent_not_in_tag',
  mention_not_planned: 'error.codes.mention_not_planned',
  human_assignee_required: 'error.codes.human_assignee_required',
  human_policy_disabled: 'error.codes.human_policy_disabled',
  human_task_forbidden: 'error.codes.human_task_forbidden',
  task_not_retryable: 'error.codes.task_not_retryable',
  group_archived: 'error.codes.group_archived',
  group_member_unavailable: 'error.codes.group_member_unavailable',
  workspace_upgrade_required: 'error.codes.workspace_upgrade_required',
  collaboration_budget_exceeded: 'error.codes.collaboration_budget_exceeded',
  // ACP 运行时（codex-acp）新增的稳定错误码。
  acp_unavailable: 'error.codes.acp_unavailable',
  acp_handshake_failed: 'error.codes.acp_handshake_failed',
  subprocess_exit: 'error.codes.subprocess_exit',
  queue_overflow: 'error.codes.queue_overflow',
  queue_timeout: 'error.codes.queue_timeout',
  guardrail_paused: 'error.codes.guardrail_paused',
  llm_provider_incompatible: 'error.codes.llm_provider_incompatible',
  store_unavailable: 'error.codes.store_unavailable',
  bad_request: 'error.codes.bad_request',
  unauthorized: 'error.codes.unauthorized',
  forbidden: 'error.codes.forbidden',
  not_found: 'error.codes.not_found',
  internal_error: 'error.codes.internal_error'
}

/**
 * 错误码 → 再执行能力：后端 SSE error 帧已经带 retryable / resumable，
 * 这里只为历史消息（只有 error_code）补一份等价映射，两处必须同口径。
 */
const RESUMABLE_CODES = new Set([
  'run_timeout',
  'llm_timeout',
  'llm_rate_limited',
  'llm_upstream_error'
])

const RETRYABLE_CODES = new Set([
  ...RESUMABLE_CODES,
  'agent_thread_busy'
])

/** 错误码是否支持「继续」（基于已完成进度续跑）。 */
export function isResumableCode(code?: string): boolean {
  return !!code && RESUMABLE_CODES.has(code)
}

/** 错误码是否支持「重试」（原样重跑）。 */
export function isRetryableCode(code?: string): boolean {
  return !!code && RETRYABLE_CODES.has(code)
}

/**
 * 把后端错误（或任意抛出）转成用户可读文案。
 * `fallback` 可以是 i18n key（`error.*`）也可以是已翻译文案；
 * 未知码仍回退后端原始 message —— 后端自由文本不翻译。
 */
export function agentErrorText(
  e: AgentError | unknown,
  fallback = 'error.runFailed'
): string {
  if (!e) return t(fallback)
  if (typeof e === 'string') {
    const key = CODE_KEYS[e]
    return key ? t(key) : e
  }
  const err = e as AgentError
  if (err.code && CODE_KEYS[err.code]) return t(CODE_KEYS[err.code])
  if (err.message) return err.message
  return t(fallback)
}

/**
 * 运行失败提示：统一为「运行失败: <具体错误>」。
 * 详情优先取错误码的 i18n 文案（后端 message 是固定中文，直接展示会破坏多语言）；
 * 错误码未知时才回退后端 message，message 只是笼统的「运行失败」占位时不再重复。
 * 实时 SSE 错误与历史消息（error_code + error_message）共用此入口。
 */
export function agentRunFailureText(e: AgentError | unknown): string {
  const fallback = t('pages.agents.runFailed')
  if (!e) return fallback
  const generic = t('error.runFailed')
  const wrap = (detail: string) => (detail ? t('pages.agents.runFailedWithDetail', { detail }) : fallback)
  if (typeof e === 'string') {
    const key = CODE_KEYS[e]
    return wrap(key ? t(key) : e.trim())
  }
  const err = e as AgentError
  const message = (err.message || '').trim()
  const coded = err.code && CODE_KEYS[err.code] ? t(CODE_KEYS[err.code]) : ''
  const detail = coded || (message && message !== generic && message !== fallback ? message : '')
  return wrap(detail)
}
