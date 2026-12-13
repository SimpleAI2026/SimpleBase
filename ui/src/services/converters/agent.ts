// 云助手域转换：助手 / 会话 / 消息 / 标签 / 轮次 / 任务 / 审批 / MCP（后端 snake_case → UI camelCase）。

import type {
  Agent,
  AgentApproval,
  AgentApprovalStatus,
  AgentBuiltinTagKey,
  AgentDispatchMode,
  AgentDiffBlock,
  AgentGuardrails,
  AgentHumanTask,
  AgentIdentityGuardrailsPatch,
  AgentIdentityMode,
  AgentInsight,
  AgentInsights,
  AgentMessage,
  AgentOverview,
  AgentPlanDecision,
  AgentPlanSnapshot,
  AgentPlanStep,
  AgentProgressEvent,
  AgentRunDetail,
  AgentRunMetrics,
  AgentRunPage,
  AgentRunSource,
  AgentRunStats,
  AgentTag,
  AgentTagInput,
  AgentTask,
  AgentTaskStatus,
  AgentThread,
  AgentThreadKind,
  AgentTurn,
  AgentUsageEventWire,
  AgentWorkspaceCapabilities,
  CloudAgent,
  McpBuiltinServer,
  McpServer,
  McpTestResult,
  McpToolPolicy,
  Run,
  RunListItem
} from '@/services/types'
import { AGENT_TASK_STATUSES } from '@/services/types'
import { listOf, orUndefined, type WireRecord } from '@/services/wire'

export function toCloudAgent(raw: WireRecord): CloudAgent {
  return {
    id: String(raw?.id ?? ''),
    name: String(raw?.name ?? ''),
    module: String(raw?.module ?? ''),
    description: String(raw?.description ?? ''),
    system_prompt: String(raw?.system_prompt ?? ''),
    tool_ids: listOf(raw?.tool_ids, String),
    model_override: orUndefined(raw, 'model_override'),
    builtin_key: orUndefined(raw, 'builtin_key'),
    team_enabled: !!raw?.team_enabled,
    created_at: String(raw?.created_at ?? ''),
    updated_at: String(raw?.updated_at ?? '')
  }
}

export function isAgentTaskStatus(value: unknown): value is AgentTaskStatus {
  return AGENT_TASK_STATUSES.some((status) => status === value)
}

/**
 * 存储里的 auto 在读时统一映射为 collaborative（群会话）。
 * 旧会话因此获得群路由与多助手能力，界面不再出现「一轮一助手」的旧语义。
 */
export function toAgentThread(raw: WireRecord): AgentThread {
  return {
    id: String(raw?.id ?? ''),
    title: String(raw?.title ?? ''),
    agent_id: raw?.agent_id ? String(raw.agent_id) : undefined,
    tag_id: raw?.tag_id ? String(raw.tag_id) : undefined,
    dispatch_mode: isDispatchMode(raw?.dispatch_mode) ? raw.dispatch_mode : undefined,
    thread_kind: isThreadKind(raw?.thread_kind) ? raw.thread_kind : undefined,
    created_at: String(raw?.created_at ?? ''),
    updated_at: String(raw?.updated_at ?? ''),
    last_message_preview: raw?.last_message_preview ? String(raw.last_message_preview) : undefined
  }
}

export function toAgentWorkspaceCapabilities(raw: WireRecord): AgentWorkspaceCapabilities {
  return {
    protocolVersion: Number(raw?.protocol_version || 0),
    collaboration: raw?.collaboration === true,
    maxTasks: Number(raw?.max_tasks || 0),
    maxDepth: Number(raw?.max_depth || 0),
    maxInstruction: Number(raw?.max_instruction || 0),
    confirmPolicies: listOf(raw?.confirm_policy, String),
    threadKinds: Array.isArray(raw?.thread_kinds) ? raw.thread_kinds.filter(isThreadKind) : [],
    // SSE v4：运行引擎与模型出口的可用性。false 时前端必须明确提示「运行引擎不可用」，
    // 不做半可用降级、不显示虚假进度。
    acpReady: raw?.acp_ready === true,
    llmConfigured: raw?.llm_configured === true,
    runtime: String(raw?.runtime || 'codex-acp')
  }
}

/** 调度模式守卫：群会话只有 collaborative。 */
function isDispatchMode(v: unknown): v is AgentDispatchMode {
  return v === 'collaborative'
}

/** 会话类型守卫。 */
function isThreadKind(v: unknown): v is AgentThreadKind {
  return v === 'chat' || v === 'alert' || v === 'statistics' || v === 'scheduled'
}

/** 内置群 key 守卫。 */
function isBuiltinTagKey(v: unknown): v is AgentBuiltinTagKey {
  return v === 'general' || v === 'alerts' || v === 'stats' || v === 'scheduled'
}

export function toAgentMessage(raw: WireRecord): AgentMessage {
  return {
    id: String(raw?.id ?? ''),
    role: String(raw?.role ?? ''),
    content: String(raw?.content ?? ''),
    agent_id: orUndefined(raw, 'agent_id'),
    mentions: listOf(raw?.mentions),
    tool_calls: listOf(raw?.tool_calls),
    run_id: orUndefined(raw, 'run_id'),
    run_status: orUndefined(raw, 'run_status'),
    error_code: orUndefined(raw, 'error_code'),
    created_at: String(raw?.created_at ?? '')
  }
}

/** 工作台标签（snake → camel，数组兜底 []）。 */
export function toAgentTag(raw: WireRecord): AgentTag {
  const prompts = Array.isArray(raw?.prompts)
    ? raw.prompts.map((p: WireRecord) => ({
        id: String(p?.id ?? ''),
        title: String(p?.title ?? ''),
        content: String(p?.content ?? '')
      }))
    : []
  const threadKinds = Array.isArray(raw?.thread_kinds)
    ? raw.thread_kinds.filter(isThreadKind)
    : []
  return {
    id: String(raw?.id ?? ''),
    builtinKey: isBuiltinTagKey(raw?.builtin_key) ? raw.builtin_key : undefined,
    name: String(raw?.name ?? ''),
    agentIds: listOf(raw?.agent_ids, String),
    prompts,
    unavailableAgentIds: listOf(raw?.unavailable_agent_ids, String),
    routingPrompt: String(raw?.routing_prompt ?? ''),
    fallbackAgentId: raw?.fallback_agent_id ? String(raw.fallback_agent_id) : undefined,
    humanPolicy: raw?.human_policy === 'disabled' ? 'disabled' : undefined,
    confirmPolicy: raw?.confirm_policy === 'always' || raw?.confirm_policy === 'never' ? raw.confirm_policy : 'auto',
    maxReplans: typeof raw?.max_replans === 'number' ? raw.max_replans : undefined,
    threadKinds,
    version: Number(raw?.version ?? 0),
    updatedAt: raw?.updated_at ? String(raw.updated_at) : undefined
  }
}

/** 标签输入（camel → snake）。 */
export function fromAgentTagInput(input: AgentTagInput): Record<string, unknown> {
  const body: Record<string, unknown> = {
    agent_ids: input.agentIds,
    prompts: input.prompts.map((p) => ({ id: p.id, title: p.title, content: p.content }))
  }
  if (input.name !== undefined) body.name = input.name
  if (input.expectedVersion !== undefined) body.expected_version = input.expectedVersion
  if (input.routingPrompt !== undefined) body.routing_prompt = input.routingPrompt
  if (input.fallbackAgentId !== undefined) body.fallback_agent_id = input.fallbackAgentId
  if (input.humanPolicy !== undefined) body.human_policy = input.humanPolicy
  if (input.confirmPolicy !== undefined) body.confirm_policy = input.confirmPolicy
  if (input.maxReplans !== undefined) body.max_replans = input.maxReplans
  return body
}

export function toAgentApproval(raw: WireRecord): AgentApproval {
  return {
    id: String(raw?.id ?? ''),
    run_id: String(raw?.run_id ?? ''),
    call_id: String(raw?.call_id ?? ''),
    thread_id: orUndefined(raw, 'thread_id'),
    agent_id: orUndefined(raw, 'agent_id'),
    tool_name: orUndefined(raw, 'tool_name'),
    argv: listOf(raw?.argv, String),
    message: orUndefined(raw, 'message'),
    status: String(raw?.status ?? 'pending') as AgentApprovalStatus,
    initiator_id: orUndefined(raw, 'initiator_id'),
    resolved_by: orUndefined(raw, 'resolved_by'),
    created_at: String(raw?.created_at ?? ''),
    expires_at: orUndefined(raw, 'expires_at'),
    resolved_at: orUndefined(raw, 'resolved_at')
  }
}

export function toMcpServer(raw: WireRecord): McpServer {
  const policy = raw?.tools_policy
  return {
    id: String(raw?.id ?? ''),
    name: String(raw?.name ?? ''),
    transport: String(raw?.transport ?? 'http'),
    url: String(raw?.url ?? ''),
    timeout_s: Number(raw?.timeout_s || 60),
    enabled: Boolean(raw?.enabled),
    tools_policy: policy && typeof policy === 'object' ? (policy as Record<string, McpToolPolicy>) : {},
    header_names: listOf(raw?.header_names, String),
    has_credential: Boolean(raw?.has_credential),
    name_conflict: raw?.name_conflict ? true : undefined,
    created_at: String(raw?.created_at ?? ''),
    updated_at: String(raw?.updated_at ?? '')
  }
}

/** MCP 连通性测试结果：自定义服务与内置服务共用。 */
export function toMcpTestResult(raw: WireRecord): McpTestResult {
  return {
    ok: Boolean(raw?.ok),
    tools: listOf(raw?.tools, String),
    error: raw?.error ? String(raw.error) : undefined
  }
}

export function toMcpBuiltinServer(raw: WireRecord): McpBuiltinServer {
  const tools = listOf(raw?.tools)
  return {
    name: String(raw?.name ?? ''),
    enabled: Boolean(raw?.enabled),
    transport: String(raw?.transport ?? 'http'),
    url: String(raw?.url ?? ''),
    tools: tools.map((x: WireRecord) => ({
      name: String(x?.name ?? ''),
      read_only: Boolean(x?.read_only),
      destructive: Boolean(x?.destructive)
    }))
  }
}

/** usage 帧 → 运行指标。`||` 兜底仅覆盖 falsy；非数字字符串仍得 NaN（保持现状）。 */
export function toAgentRunMetrics(obj: AgentUsageEventWire): AgentRunMetrics {
  return {
    duration_ms: Number(obj.duration_ms || 0),
    prompt_tokens: Number(obj.prompt_tokens || 0),
    completion_tokens: Number(obj.completion_tokens || 0),
    reasoning_tokens: Number(obj.reasoning_tokens || 0),
    tool_calls: Number(obj.tool_calls || 0)
  }
}

/**
 * 后端 plan.Decision（snake_case）→ UI。字段对齐 gocloudagent/plan/types.go：
 * 步骤证据是 evidence、进度摘要是 summary（next 另起一行）、确认原因是 confirm.reason。
 */
export function toAgentPlanDecision(raw: WireRecord): AgentPlanDecision {
  const confirm = raw?.confirm && typeof raw.confirm === 'object' ? raw.confirm as WireRecord : {}
  const progress = raw?.progress && typeof raw.progress === 'object' ? raw.progress as WireRecord : {}
  const reason = String(confirm.reason ?? '')
  const summary = String(progress.summary ?? '')
  const next = String(progress.next ?? '')
  return {
    action: String(raw?.action ?? ''),
    goal: String(raw?.goal ?? ''),
    complexity: String(raw?.complexity ?? ''),
    steps: listOf(raw?.steps, toAgentPlanStep),
    dispatches: listOf(raw?.dispatches, (dispatch: WireRecord) => ({
      ref: String(dispatch?.ref ?? ''),
      targetKind: dispatch?.target_kind === 'human' ? 'human' : 'agent',
      targetId: String(dispatch?.target_id ?? ''),
      message: String(dispatch?.message ?? ''),
      dependsOn: listOf(dispatch?.depends_on, String),
      contextFrom: listOf(dispatch?.context_from, String),
      stepId: String(dispatch?.step_id ?? ''),
      risk: String(dispatch?.risk ?? ''),
      expectedOutput: String(dispatch?.expected_output ?? '')
    })),
    confirm: {
      required: Boolean(confirm.required),
      reason,
      reasons: reason ? reason.split(/[；;（]/).map((part) => part.replace(/[）)]/g, '').trim()).filter(Boolean) : [],
      question: String(confirm.question ?? ''),
      options: listOf(confirm.options, String),
      editable: confirm.editable !== false
    },
    progress: { percent: Number(progress.percent || 0), note: [summary, next].filter(Boolean).join('\n') },
    findings: listOf(raw?.findings, String),
    unknowns: listOf(raw?.unknowns, String),
    shouldSummarize: raw?.need_summary === true
  }
}

export function toAgentPlanStep(step: WireRecord): AgentPlanStep {
  return {
    id: String(step?.id ?? ''),
    title: String(step?.title ?? ''),
    status: String(step?.status ?? ''),
    note: String(step?.evidence ?? '')
  }
}

/** progress 帧（{percent, summary, steps}）→ UI。 */
export function toAgentProgress(raw: WireRecord, turnId: string): AgentProgressEvent {
  return {
    turnId,
    percent: Number(raw?.percent || 0),
    summary: String(raw?.summary ?? ''),
    steps: listOf(raw?.steps, toAgentPlanStep)
  }
}

export function toAgentPlanSnapshot(raw: WireRecord): AgentPlanSnapshot | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const decision = raw.decision && typeof raw.decision === 'object' ? raw.decision as WireRecord : {}
  return {
    version: Number(raw.version ?? 0),
    decision: toAgentPlanDecision(decision),
    confirmState: String(raw.confirm_state ?? ''),
    replans: Number(raw.replans ?? 0)
  }
}

/** 轮次：snake → camel；任务数组兜底 []。 */
export function toAgentTurn(raw: WireRecord): AgentTurn {
  const tasks = listOf(raw?.tasks, toAgentTask)
  return {
    id: String(raw?.id ?? ''),
    threadId: String(raw?.thread_id ?? ''),
    tagId: raw?.tag_id ? String(raw.tag_id) : undefined,
    status: String(raw?.status ?? '') as AgentTurn['status'],
    errorCode: raw?.error_code ? String(raw.error_code) : undefined,
    plan: raw?.plan && typeof raw.plan === 'object' ? toAgentPlanSnapshot(raw.plan as WireRecord) : undefined,
    version: Number(raw?.version ?? 0),
    createdAt: String(raw?.created_at ?? ''),
    updatedAt: String(raw?.updated_at ?? ''),
    tasks,
    lastEventSeq: Number(raw?.last_event_seq ?? 0)
  }
}

function toAgentTask(raw: WireRecord): AgentTask {
  return {
    id: String(raw?.id ?? ''),
    turnId: String(raw?.turn_id ?? ''),
    seq: Number(raw?.seq ?? 0),
    ref: raw?.ref ? String(raw.ref) : undefined,
    targetKind: raw?.target_kind === 'human' ? 'human' : 'agent',
    targetId: String(raw?.target_id ?? ''),
    instruction: String(raw?.instruction ?? ''),
    status: String(raw?.status ?? '') as AgentTask['status'],
    attempt: Number(raw?.attempt ?? 0),
    runId: raw?.run_id ? String(raw.run_id) : undefined,
    assigneeId: raw?.assignee_id ? String(raw.assignee_id) : undefined,
    replyText: raw?.reply_text ? String(raw.reply_text) : undefined,
    replyOutcome: raw?.reply_outcome === 'unable' ? 'unable' : raw?.reply_outcome === 'continue' ? 'continue' : undefined,
    repliedBy: raw?.replied_by ? String(raw.replied_by) : undefined,
    dependsOn: listOf(raw?.depends_on, String),
    contextFrom: listOf(raw?.context_from, String),
    stepId: raw?.step_id ? String(raw.step_id) : undefined,
    risk: raw?.risk ? String(raw.risk) : undefined,
    expectedOutput: raw?.expected_output ? String(raw.expected_output) : undefined,
    result: raw?.result ? String(raw.result) : undefined,
    errorCode: raw?.error_code ? String(raw.error_code) : undefined,
    version: Number(raw?.version ?? 0),
    createdAt: String(raw?.created_at ?? '')
  }
}

/** 人工待办：snake → camel。 */
export function toAgentHumanTask(raw: WireRecord): AgentHumanTask {
  return {
    taskId: String(raw?.task_id ?? ''),
    turnId: String(raw?.turn_id ?? ''),
    threadId: String(raw?.thread_id ?? ''),
    threadTitle: raw?.thread_title ? String(raw.thread_title) : undefined,
    tagId: raw?.tag_id ? String(raw.tag_id) : undefined,
    instruction: String(raw?.instruction ?? ''),
    status: String(raw?.status ?? ''),
    assigneeId: String(raw?.assignee_id ?? ''),
    version: Number(raw?.version ?? 0),
    createdAt: String(raw?.created_at ?? '')
  }
}

// —— ACP 运行时（codex-acp）：集群门户 / 全局运行流 / 单助手概览 ——

/** 身份模式守卫：只有 autonomous / delegated 两种。 */
function isIdentityMode(v: unknown): v is AgentIdentityMode {
  return v === 'autonomous' || v === 'delegated'
}

/** 运行来源守卫：未知来源回落到 manual。 */
function isRunSource(v: unknown): v is AgentRunSource {
  return v === 'manual' || v === 'cron' || v === 'trigger' || v === 'collab'
}

/** 护栏（snake → camel）；缺字段按 0（0 = 用实例默认）。 */
export function toAgentGuardrails(raw: WireRecord | undefined): AgentGuardrails {
  return {
    repeatWarn: Number(raw?.repeat_warn || 0),
    repeatPause: Number(raw?.repeat_pause || 0),
    maxConcurrency: Number(raw?.max_concurrency || 0),
    idleTimeoutSeconds: Number(raw?.idle_timeout_seconds || 0),
    hardTimeoutSeconds: Number(raw?.hard_timeout_seconds || 0)
  }
}

/** 助手（ACP 运行时）：既有 CloudAgent 字段 + 身份模式 / 执行框架 / 护栏。 */
export function toAgent(raw: WireRecord): Agent {
  return {
    ...toCloudAgent(raw),
    identityMode: isIdentityMode(raw?.identity_mode) ? raw.identity_mode : 'autonomous',
    framework: String(raw?.framework || 'codex-acp'),
    guardrails: toAgentGuardrails(
      raw?.guardrails && typeof raw.guardrails === 'object' ? (raw.guardrails as WireRecord) : undefined
    )
  }
}

/** 身份模式 + 护栏的请求体（camel → snake）：只带显式给出的字段。 */
export function fromAgentIdentityGuardrailsPatch(patch: AgentIdentityGuardrailsPatch): Record<string, unknown> {
  const body: Record<string, unknown> = {}
  if (patch.identityMode !== undefined) body.identity_mode = patch.identityMode
  if (patch.guardrails !== undefined) {
    const g = patch.guardrails
    const guardrails: Record<string, unknown> = {}
    if (g.repeatWarn !== undefined) guardrails.repeat_warn = g.repeatWarn
    if (g.repeatPause !== undefined) guardrails.repeat_pause = g.repeatPause
    if (g.maxConcurrency !== undefined) guardrails.max_concurrency = g.maxConcurrency
    if (g.idleTimeoutSeconds !== undefined) guardrails.idle_timeout_seconds = g.idleTimeoutSeconds
    if (g.hardTimeoutSeconds !== undefined) guardrails.hard_timeout_seconds = g.hardTimeoutSeconds
    body.guardrails = guardrails
  }
  return body
}

/** 运行状态分布（集群 4 指标与单助手概览共用）。 */
export function toAgentRunStats(raw: WireRecord | undefined): AgentRunStats {
  return {
    total: Number(raw?.total || 0),
    running: Number(raw?.running || 0),
    queued: Number(raw?.queued || 0),
    completed: Number(raw?.completed || 0),
    failed: Number(raw?.failed || 0),
    canceled: Number(raw?.canceled || 0)
  }
}

/** 门户里单个助手的窗口画像。 */
export function toAgentInsight(raw: WireRecord): AgentInsight {
  return {
    agentId: String(raw?.agent_id ?? ''),
    name: String(raw?.name ?? ''),
    module: String(raw?.module ?? ''),
    identityMode: isIdentityMode(raw?.identity_mode) ? raw.identity_mode : 'autonomous',
    framework: String(raw?.framework || 'codex-acp'),
    runs: Number(raw?.runs || 0),
    active: Number(raw?.active || 0),
    promptTokens: Number(raw?.prompt_tokens || 0),
    completionTokens: Number(raw?.completion_tokens || 0),
    cachedTokens: Number(raw?.cached_tokens || 0),
    reasoningTokens: Number(raw?.reasoning_tokens || 0),
    totalTokens: Number(raw?.total_tokens || 0),
    avgDurationMs: Number(raw?.avg_duration_ms || 0)
  }
}

/** 集群门户的窗口汇总。 */
export function toAgentInsights(raw: WireRecord): AgentInsights {
  return {
    period: String(raw?.period || ''),
    stats: toAgentRunStats(raw?.stats && typeof raw.stats === 'object' ? (raw.stats as WireRecord) : undefined),
    agentCount: Number(raw?.agent_count || 0),
    tokens: Number(raw?.tokens || 0),
    successRate: Number(raw?.success_rate || 0),
    agents: listOf(raw?.agents, toAgentInsight),
    queue: listOf(raw?.queue, toRunListItem)
  }
}

/** 单次运行（runDTO 全字段）。 */
export function toRun(raw: WireRecord): Run {
  return {
    id: String(raw?.id ?? ''),
    thread_id: String(raw?.thread_id ?? ''),
    agent_id: String(raw?.agent_id ?? ''),
    status: String(raw?.status ?? ''),
    error: orUndefined(raw, 'error'),
    started_at: orUndefined(raw, 'started_at'),
    finished_at: orUndefined(raw, 'finished_at'),
    duration_ms: Number(raw?.duration_ms || 0),
    prompt_tokens: Number(raw?.prompt_tokens || 0),
    completion_tokens: Number(raw?.completion_tokens || 0),
    reasoning_tokens: Number(raw?.reasoning_tokens || 0),
    tool_calls: Number(raw?.tool_calls || 0),
    error_code: orUndefined(raw, 'error_code')
  }
}

/** 运行流的一行：run 全字段 + 来源 / 发起人 / 模型 / 缓存 token / 创建时间。 */
export function toRunListItem(raw: WireRecord): RunListItem {
  return {
    ...toRun(raw),
    source: isRunSource(raw?.source) ? raw.source : 'manual',
    initiatorId: orUndefined(raw, 'initiator_id'),
    model: orUndefined(raw, 'model'),
    cachedTokens: Number(raw?.cached_tokens || 0),
    createdAt: String(raw?.created_at ?? '')
  }
}

/** 运行列表分页（全局运行流与单助手运行记录共用）。 */
export function toAgentRunPage(raw: WireRecord): AgentRunPage {
  return {
    runs: listOf(raw?.runs, toRunListItem),
    total: Number(raw?.total || 0),
    limit: raw?.limit === undefined ? undefined : Number(raw.limit),
    offset: raw?.offset === undefined ? undefined : Number(raw.offset),
    stats: raw?.stats && typeof raw.stats === 'object' ? toAgentRunStats(raw.stats as WireRecord) : undefined
  }
}

/** 单助手详情页的概览。 */
export function toAgentOverview(raw: WireRecord): AgentOverview {
  return {
    agent: toAgent(raw?.agent && typeof raw.agent === 'object' ? (raw.agent as WireRecord) : {}),
    stats: toAgentRunStats(raw?.stats && typeof raw.stats === 'object' ? (raw.stats as WireRecord) : undefined),
    runs: Number(raw?.runs || 0),
    tokens: Number(raw?.tokens || 0),
    avgDurationMs: Number(raw?.avg_duration_ms || 0),
    durations: listOf(raw?.durations, (d: WireRecord) => ({
      label: String(d?.label ?? ''),
      count: Number(d?.count || 0)
    })),
    sources: listOf(raw?.sources, (s: WireRecord) => ({
      source: String(s?.source ?? ''),
      count: Number(s?.count || 0)
    })),
    models: listOf(raw?.models, (m: WireRecord) => ({
      model: String(m?.model ?? ''),
      runs: Number(m?.runs || 0),
      promptTokens: Number(m?.prompt_tokens || 0),
      completionTokens: Number(m?.completion_tokens || 0),
      cachedTokens: Number(m?.cached_tokens || 0)
    }))
  }
}

/** SSE v4 的 diffs 元素 → UI 文件变更块。 */
export function toAgentDiffBlocks(raw: unknown): AgentDiffBlock[] {
  return listOf(raw, (d: WireRecord) => ({
    path: String(d?.path ?? ''),
    kind: orUndefined(d, 'kind'),
    patch: orUndefined(d, 'patch')
  }))
}

/** 单 run 详情：run 行 + 所属会话。 */
export function toAgentRunDetail(raw: WireRecord): AgentRunDetail {
  return {
    run: toRunListItem(raw?.run && typeof raw.run === 'object' ? (raw.run as WireRecord) : {}),
    thread: raw?.thread && typeof raw.thread === 'object' ? toAgentThread(raw.thread as WireRecord) : undefined
  }
}
