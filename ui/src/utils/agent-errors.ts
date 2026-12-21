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
  // 再规划相关：带错误码的失败已直接判轮次失败并原样展示自己的码（见 C 组），
  // 这两个码只在「计划级缺陷导致预算用尽」时出现，属于兜底分支。
  replan_budget_exhausted: 'error.codes.replan_budget_exhausted',
  replan_failed: 'error.codes.replan_failed',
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
  // 握手失败的原因（阶段 + 上游状态码）是诊断信息，不是后端固定文案：
  // 只展示 i18n 那句「请检查实例配置」会让用户无法判断该改什么。
  // 只认后端自己的结构化前缀，其它自由文本仍按错误码文案覆盖。
  const diagnostic = err.code === 'acp_handshake_failed'
    ? handshakeDetail(message)
    : err.code === 'guardrail_paused'
      ? guardrailDetail(message)
      : ''
  const detail =
    coded && diagnostic ? `${coded}：${diagnostic}` : coded || (message && message !== generic && message !== fallback ? message : '')
  return wrap(detail)
}

/**
 * 握手失败的后端 message 形如「Agent 握手失败 (session/new): 原因」，
 * 与 i18n 文案重复了前半句；只保留阶段与原因，避免同一句话出现两遍。
 * 非该前缀的 message 返回空串：底层依旧是错误码文案，不回显任意后端文本。
 */
function handshakeDetail(message: string): string {
  if (!/^Agent\s*握手失败/.test(message)) return ''
  return message.replace(/^Agent\s*握手失败\s*/, '').trim()
}

/**
 * 护栏暂停的后端 message 形如「连续重复调用触发护栏，本轮已中止：重复调用 `<tool>` `<n>` 次」。
 * 只提取约定的结构化尾部；旧记录没有诊断或尾部不是该形状时返回空串，仅显示固定文案。
 */
function guardrailDetail(message: string): string {
  const prefix = '连续重复调用触发护栏，本轮已中止：'
  if (!message.startsWith(prefix)) return ''
  const detail = message.slice(prefix.length).trim()
  return /^重复调用 `[^`]+` \d+ 次$/.test(detail) ? detail : ''
}
