// 文件说明：agent-view.ts — 助手与运行的视图模型归一化（门户 / 详情 / 运行流 / 运行工作台共用）。
//
// 用法 / 调用架构：
//   同一批后端接口里并存两套字段命名：新增的 insights / overview DTO 用 camelCase，
//   旧的 agent / run 行仍是 snake_case。页面不应各自兜底字段名，
//   这里统一收敛成 RunView / AgentView 两个稳定形状，
//   composables（useAgentFleet / useGlobalRunsFeed / useAgentDetail）与
//   components/agent/** 只消费归一化结果。
//
// 主要符号：toRunView / toAgentView / toGuardrails / capabilityFlags
//           formatDuration / formatTokenCount / isRunSource / DEFAULT_GUARDRAILS
import type {
  AgentGuardrails,
  AgentIdentityMode,
  AgentRunSource,
  AgentToolCallCard,
  AgentToolResultExtra
} from '@/services/types/agent'

/** 护栏默认值：与后端 sys_cloud_agents.guardrails_json 的缺省一致。 */
export const DEFAULT_GUARDRAILS: AgentGuardrails = {
  repeatWarn: 4,
  repeatPause: 8,
  maxConcurrency: 3,
  idleTimeoutSeconds: 300,
  hardTimeoutSeconds: 1800
}

/** 运行时框架缺省值（当前只有 Codex ACP）。 */
export const DEFAULT_FRAMEWORK = 'codex-acp'

/** 归一化后的助手展示模型。 */
export interface AgentView {
  id: string
  name: string
  module: string
  description: string
  /** 系统提示词：编辑助手时不能被描述覆盖。 */
  systemPrompt: string
  toolIds: string[]
  modelOverride: string
  identityMode: AgentIdentityMode
  framework: string
  guardrails: AgentGuardrails
  /** 助手是否可用（停用的助手不出现在运行入口里）。 */
  enabled: boolean
}

/** 归一化后的运行展示模型。 */
export interface RunView {
  id: string
  title: string
  agentId: string
  threadId: string
  status: string
  source: string
  initiatorId: string
  model: string
  durationMs: number
  promptTokens: number
  completionTokens: number
  cachedTokens: number
  reasoningTokens: number
  totalTokens: number
  createdAt: string
  errorCode: string
}

/** 运行时能力（后端 agent-workspace-capabilities）。 */
export interface CapabilityFlags {
  protocolVersion: number
  /** 是否启用 ACP 运行时（agent.acp.enabled）。 */
  acpEnabled: boolean
  /** 当前能否发起运行；false 才是「运行引擎不可用」。 */
  acpReady: boolean
  /** 不可用原因或可用方式：disabled / executor_injected / 内核探活失败原文。 */
  acpDetail: string
  llmConfigured: boolean
  runtime: string
}

/** 读取原始对象上的第一个存在字段（camel 与 snake 两种命名都试）。 */
function field(source: unknown, ...keys: string[]): unknown {
  if (!source || typeof source !== 'object') return undefined
  const record = source as Record<string, unknown>
  for (const key of keys) {
    const value = record[key]
    if (value !== undefined && value !== null) return value
  }
  return undefined
}

function text(source: unknown, ...keys: string[]): string {
  const value = field(source, ...keys)
  if (value === undefined || value === null) return ''
  return typeof value === 'string' ? value : String(value)
}

function count(source: unknown, ...keys: string[]): number {
  const value = field(source, ...keys)
  const n = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(n) ? n : 0
}

/** 布尔字段：缺省返回 fallback（true 表示「没有明确说不可用」）。 */
function flag(source: unknown, fallback: boolean, ...keys: string[]): boolean {
  const value = field(source, ...keys)
  if (value === undefined || value === null) return fallback
  return Boolean(value)
}

/** 来源枚举判定：后端只认这四种来源。 */
export function isRunSource(value: string): value is AgentRunSource {
  return value === 'manual' || value === 'cron' || value === 'trigger' || value === 'collab'
}

/** 身份模式归一化：非 autonomous 的缺省按 delegated（更保守）处理。 */
export function identityModeOf(source: unknown): AgentIdentityMode {
  const value = text(source, 'identityMode', 'identity_mode')
  return value === 'autonomous' ? 'autonomous' : 'delegated'
}

/** 护栏归一化：对象或 guardrails_json 字符串都接受，缺字段回落默认值。 */
export function toGuardrails(raw: unknown): AgentGuardrails {
  let source: unknown = raw
  if (typeof raw === 'string') {
    try {
      source = JSON.parse(raw)
    } catch {
      source = undefined
    }
  }
  if (!source || typeof source !== 'object') return { ...DEFAULT_GUARDRAILS }
  const pick = (...keys: string[]): number => {
    const value = field(source, ...keys)
    const n = typeof value === 'number' ? value : Number(value)
    return Number.isFinite(n) && n > 0 ? n : 0
  }
  const repeatWarn = pick('repeatWarn', 'repeat_warn')
  const repeatPause = pick('repeatPause', 'repeat_pause')
  const maxConcurrency = pick('maxConcurrency', 'max_concurrency')
  const idleTimeoutSeconds = pick('idleTimeoutSeconds', 'idle_timeout_seconds')
  const hardTimeoutSeconds = pick('hardTimeoutSeconds', 'hard_timeout_seconds')
  return {
    repeatWarn: repeatWarn || DEFAULT_GUARDRAILS.repeatWarn,
    repeatPause: repeatPause || DEFAULT_GUARDRAILS.repeatPause,
    maxConcurrency: maxConcurrency || DEFAULT_GUARDRAILS.maxConcurrency,
    idleTimeoutSeconds: idleTimeoutSeconds || DEFAULT_GUARDRAILS.idleTimeoutSeconds,
    hardTimeoutSeconds: hardTimeoutSeconds || DEFAULT_GUARDRAILS.hardTimeoutSeconds
  }
}

/** 助手行归一化。 */
export function toAgentView(source: unknown): AgentView {
  const toolIds = field(source, 'toolIds', 'tool_ids')
  return {
    id: text(source, 'id'),
    name: text(source, 'name'),
    module: text(source, 'module'),
    description: text(source, 'description'),
    systemPrompt: text(source, 'systemPrompt', 'system_prompt'),
    toolIds: Array.isArray(toolIds) ? toolIds.map(String) : [],
    modelOverride: text(source, 'modelOverride', 'model_override'),
    identityMode: identityModeOf(source),
    framework: text(source, 'framework') || DEFAULT_FRAMEWORK,
    guardrails: toGuardrails(field(source, 'guardrails', 'guardrails_json')),
    enabled: flag(source, true, 'enabled', 'active')
  }
}

/** 运行行归一化。 */
export function toRunView(source: unknown): RunView {
  const promptTokens = count(source, 'promptTokens', 'prompt_tokens')
  const completionTokens = count(source, 'completionTokens', 'completion_tokens')
  const total = count(source, 'totalTokens', 'total_tokens')
  return {
    id: text(source, 'id'),
    title: text(source, 'title', 'name'),
    agentId: text(source, 'agentId', 'agent_id'),
    threadId: text(source, 'threadId', 'thread_id'),
    status: text(source, 'status'),
    source: text(source, 'source'),
    initiatorId: text(source, 'initiatorId', 'initiator_id'),
    model: text(source, 'model'),
    durationMs: count(source, 'durationMs', 'duration_ms'),
    promptTokens,
    completionTokens,
    cachedTokens: count(source, 'cachedTokens', 'cached_tokens'),
    reasoningTokens: count(source, 'reasoningTokens', 'reasoning_tokens'),
    totalTokens: total || promptTokens + completionTokens,
    createdAt: text(source, 'createdAt', 'created_at'),
    errorCode: text(source, 'errorCode', 'error_code')
  }
}

/**
 * 运行时能力归一化。
 *
 * acpReady 缺省为 false（fail-closed）：能力接口没返回该字段时按「引擎不可用」处理，
 * 页面禁用发送，而不是假装还能跑。
 */
export function capabilityFlags(source: unknown): CapabilityFlags {
  return {
    protocolVersion: count(source, 'protocolVersion', 'protocol_version'),
    acpEnabled: flag(source, false, 'acpEnabled', 'acp_enabled'),
    // 缺省 false 仍是 fail-closed：只有成功响应里明确 true 才算可用。
    acpReady: flag(source, false, 'acpReady', 'acp_ready'),
    acpDetail: text(source, 'acpDetail', 'acp_detail'),
    llmConfigured: flag(source, true, 'llmConfigured', 'llm_configured'),
    runtime: text(source, 'runtime') || DEFAULT_FRAMEWORK
  }
}

/** 耗时格式化：mm:ss；超过一小时用 h:mm:ss。 */
export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  const pad = (n: number): string => String(n).padStart(2, '0')
  if (hours > 0) return `${hours}:${pad(minutes)}:${pad(seconds)}`
  return `${pad(minutes)}:${pad(seconds)}`
}

/** token 计数格式化：1.2K / 1.84M。 */
export function formatTokenCount(value: number): string {
  const n = Number.isFinite(value) ? value : 0
  if (Math.abs(n) >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (Math.abs(n) >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return String(Math.round(n))
}

/** 护栏告警（重复调用等）：run 的 message / tool_call 上的告警标记。 */
export interface GuardrailWarning {
  /** 告警类型（repeat_call 等）。 */
  kind: string
  /** 累计次数。 */
  count: number
  /** 触发告警的工具名。 */
  tool: string
}

/**
 * 护栏告警归一化。
 *
 * 后端在消息 / 工具调用上带 guardrail_kind / guardrail_count / guardrail_tool
 * （SSE v4 的 guardrail_warning 帧同理），这里统一成 { kind, count, tool }。
 */
export function toGuardrailWarning(source: unknown): GuardrailWarning | null {
  const kind = text(source, 'guardrail_kind', 'guardrailKind', 'kind')
  const tool = text(source, 'guardrail_tool', 'guardrailTool', 'tool')
  const hits = count(source, 'guardrail_count', 'guardrailCount', 'count')
  if (!kind && !tool && !hits) return null
  return { kind, count: hits, tool }
}

/** 工具调用树节点（子代理嵌套：parent_call_id 指向父调用）。 */
export interface ToolNode {
  tool: AgentToolCallCard
  children: ToolNode[]
}

/** 文件 diff 行（ACP fileChange 还原出来的改动）。 */
export interface ToolDiff {
  path: string
  /** 改动类型（add / update / delete 等）。 */
  kind: string
  /** 补丁文本（按行展示）。 */
  patch: string
}

/** 读取工具调用上的父调用 id（子代理嵌套用）。 */
export function toolParentId(source: unknown): string {
  return text(source, 'parent_call_id', 'parentCallId', 'parent_call')
}

/**
 * 工具调用按 parent_call_id 组树。
 *
 * 没有父调用（或父调用不存在）的按根节点处理，保持原有平铺顺序。
 */
export function buildToolTree(calls: AgentToolCallCard[]): ToolNode[] {
  const nodes = new Map<string, ToolNode>()
  const roots: ToolNode[] = []
  for (const call of calls) {
    nodes.set(call.call_id || '', { tool: call, children: [] })
  }
  for (const call of calls) {
    const node = nodes.get(call.call_id || '')
    if (!node) continue
    const parent = toolParentId(call)
    const parentNode = parent ? nodes.get(parent) : undefined
    if (parentNode) parentNode.children.push(node)
    else roots.push(node)
  }
  return roots
}

/** 工具调用上的命令块。 */
export function toolCommand(source: unknown): string {
  const argv = field(source, 'argv')
  if (Array.isArray(argv) && argv.length) {
    return argv.map((item) => String(item)).join(' ')
  }
  return text(source, 'command', 'cmd')
}

/** 工具调用上的退出码；没有则返回 null。 */
export function toolExitCode(source: unknown): number | null {
  const value = field(source, 'exit_code', 'exitCode')
  if (value === undefined || value === null) return null
  const n = Number(value)
  return Number.isFinite(n) ? n : null
}

/**
 * 把 SSE v4 的子代理归属与文件变更块写到工具卡上。
 *
 * extra.parentCallId 非空表示这次调用来自子代理（工具卡按它缩进嵌套）；
 * extra.diffs 是该工具写入的文件与补丁。
 */
export function applyToolExtra(
  cards: AgentToolCallCard[],
  callId: string | undefined,
  extra?: AgentToolResultExtra
): AgentToolCallCard[] {
  if (!extra) return cards
  for (const card of cards) {
    if (callId && card.call_id !== callId) continue
    if (extra.parentCallId) card.parent_call_id = extra.parentCallId
    if (extra.diffs?.length) card.diffs = extra.diffs
    if (callId) break
  }
  return cards
}

/** 工具调用上的文件 diff 列表。 */
export function toolDiffs(source: unknown): ToolDiff[] {
  const list = field(source, 'diffs')
  if (!Array.isArray(list)) return []
  return list.map((item) => ({
    path: text(item, 'path'),
    kind: text(item, 'kind', 'type'),
    patch: text(item, 'patch', 'diff', 'content')
  }))
}

/** 百分比（0~1 → 0~100，保留一位小数）。 */
export function toPercent(ratio: number): string {
  const n = Number.isFinite(ratio) ? ratio : 0
  return `${(n * 100).toFixed(1)}%`
}

const SOURCE_KEY_MAP: Record<string, string> = {
  cron: 'pages.agentRuns.sourceCron',
  trigger: 'pages.agentRuns.sourceTrigger',
  collab: 'pages.agentRuns.sourceCollab',
  manual: 'pages.agentRuns.sourceManual'
}

/** 运行来源展示文案（全局运行列表与运行详情边栏共用）。 */
export function runSourceLabel(source: string, t: (key: string) => string): string {
  const key = SOURCE_KEY_MAP[source]
  return key ? t(key) : '-'
}
