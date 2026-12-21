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
import {
  bool,
  isTrue,
  listOf,
  num,
  numOr,
  objectOf,
  optStr,
  orUndefined,
  str,
  strOr,
  type WireRecord
} from '@/services/wire'

export function toCloudAgent(raw: WireRecord): CloudAgent {
  return {
    id: str(raw, 'id'),
    name: str(raw, 'name'),
    module: str(raw, 'module'),
    description: str(raw, 'description'),
    system_prompt: str(raw, 'system_prompt'),
    tool_ids: listOf(raw.tool_ids, String),
    model_override: orUndefined(raw, 'model_override'),
    builtin_key: orUndefined(raw, 'builtin_key'),
    team_enabled: bool(raw, 'team_enabled'),
    created_at: str(raw, 'created_at'),
    updated_at: str(raw, 'updated_at')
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
    id: str(raw, 'id'),
    title: str(raw, 'title'),
    agent_id: optStr(raw, 'agent_id'),
    tag_id: optStr(raw, 'tag_id'),
    dispatch_mode: isDispatchMode(raw.dispatch_mode) ? raw.dispatch_mode : undefined,
    thread_kind: isThreadKind(raw.thread_kind) ? raw.thread_kind : undefined,
    created_at: str(raw, 'created_at'),
    updated_at: str(raw, 'updated_at'),
    last_message_preview: optStr(raw, 'last_message_preview')
  }
}

export function toAgentWorkspaceCapabilities(raw: WireRecord): AgentWorkspaceCapabilities {
  return {
    protocolVersion: numOr(raw, 'protocol_version'),
    collaboration: isTrue(raw, 'collaboration'),
    maxTasks: numOr(raw, 'max_tasks'),
    maxDepth: numOr(raw, 'max_depth'),
    maxInstruction: numOr(raw, 'max_instruction'),
    confirmPolicies: listOf(raw.confirm_policy, String),
    threadKinds: Array.isArray(raw.thread_kinds) ? raw.thread_kinds.filter(isThreadKind) : [],
    // SSE v4：运行引擎与模型出口的可用性。acpReady=false 才是「运行引擎不可用」；
    // acpEnabled 区分「未启用」与「内核缺失」，两者提示文案不同。
    acpEnabled: isTrue(raw, 'acp_enabled'),
    acpReady: isTrue(raw, 'acp_ready'),
    acpDetail: strOr(raw, 'acp_detail'),
    llmConfigured: isTrue(raw, 'llm_configured'),
    runtime: strOr(raw, 'runtime', 'codex-acp')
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
    id: str(raw, 'id'),
    role: str(raw, 'role'),
    content: str(raw, 'content'),
    agent_id: orUndefined(raw, 'agent_id'),
    mentions: listOf(raw.mentions),
    tool_calls: listOf(raw.tool_calls),
    run_id: orUndefined(raw, 'run_id'),
    run_status: orUndefined(raw, 'run_status'),
    error_code: orUndefined(raw, 'error_code'),
    created_at: str(raw, 'created_at')
  }
}

/** 工作台标签（snake → camel，数组兜底 []）。 */
export function toAgentTag(raw: WireRecord): AgentTag {
  const prompts = listOf(raw.prompts, (p: WireRecord) => ({
    id: str(p, 'id'),
    title: str(p, 'title'),
    content: str(p, 'content')
  }))
  const threadKinds = Array.isArray(raw.thread_kinds)
    ? raw.thread_kinds.filter(isThreadKind)
    : []
  return {
    id: str(raw, 'id'),
    builtinKey: isBuiltinTagKey(raw.builtin_key) ? raw.builtin_key : undefined,
    name: str(raw, 'name'),
    agentIds: listOf(raw.agent_ids, String),
    prompts,
    unavailableAgentIds: listOf(raw.unavailable_agent_ids, String),
    routingPrompt: str(raw, 'routing_prompt'),
    fallbackAgentId: optStr(raw, 'fallback_agent_id'),
    humanPolicy: raw.human_policy === 'disabled' ? 'disabled' : undefined,
    confirmPolicy: raw.confirm_policy === 'always' || raw.confirm_policy === 'never' ? raw.confirm_policy : 'auto',
    maxReplans: typeof raw.max_replans === 'number' ? raw.max_replans : undefined,
    threadKinds,
    version: num(raw, 'version'),
    updatedAt: optStr(raw, 'updated_at')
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
    id: str(raw, 'id'),
    run_id: str(raw, 'run_id'),
    call_id: str(raw, 'call_id'),
    thread_id: orUndefined(raw, 'thread_id'),
    agent_id: orUndefined(raw, 'agent_id'),
    tool_name: orUndefined(raw, 'tool_name'),
    argv: listOf(raw.argv, String),
    message: orUndefined(raw, 'message'),
    status: str(raw, 'status', 'pending') as AgentApprovalStatus,
    initiator_id: orUndefined(raw, 'initiator_id'),
    resolved_by: orUndefined(raw, 'resolved_by'),
    created_at: str(raw, 'created_at'),
    expires_at: orUndefined(raw, 'expires_at'),
    resolved_at: orUndefined(raw, 'resolved_at')
  }
}

export function toMcpServer(raw: WireRecord): McpServer {
  const policy = objectOf(raw.tools_policy)
  return {
    id: str(raw, 'id'),
    name: str(raw, 'name'),
    transport: str(raw, 'transport', 'http'),
    url: str(raw, 'url'),
    timeout_s: numOr(raw, 'timeout_s', 60),
    enabled: bool(raw, 'enabled'),
    tools_policy: policy ? (policy as Record<string, McpToolPolicy>) : {},
    header_names: listOf(raw.header_names, String),
    has_credential: bool(raw, 'has_credential'),
    name_conflict: raw.name_conflict ? true : undefined,
    created_at: str(raw, 'created_at'),
    updated_at: str(raw, 'updated_at')
  }
}

/** MCP 连通性测试结果：自定义服务与内置服务共用。 */
export function toMcpTestResult(raw: WireRecord): McpTestResult {
  return {
    ok: bool(raw, 'ok'),
    tools: listOf(raw.tools, String),
    error: optStr(raw, 'error')
  }
}

export function toMcpBuiltinServer(raw: WireRecord): McpBuiltinServer {
  const tools = listOf(raw.tools)
  return {
    name: str(raw, 'name'),
    enabled: bool(raw, 'enabled'),
    transport: str(raw, 'transport', 'http'),
    url: str(raw, 'url'),
    tools: tools.map((x: WireRecord) => ({
      name: str(x, 'name'),
      read_only: bool(x, 'read_only'),
      destructive: bool(x, 'destructive')
    }))
  }
}

/** usage 帧 → 运行指标。`||` 兜底仅覆盖 falsy；非数字字符串仍得 NaN（保持现状）。 */
export function toAgentRunMetrics(obj: WireRecord): AgentRunMetrics {
  return {
    duration_ms: numOr(obj, 'duration_ms'),
    prompt_tokens: numOr(obj, 'prompt_tokens'),
    completion_tokens: numOr(obj, 'completion_tokens'),
    reasoning_tokens: numOr(obj, 'reasoning_tokens'),
    tool_calls: numOr(obj, 'tool_calls')
  }
}

/**
 * 后端 plan.Decision（snake_case）→ UI。字段对齐 gocloudagent/plan/types.go：
 * 步骤证据是 evidence、进度摘要是 summary（next 另起一行）、确认原因是 confirm.reason。
 */
export function toAgentPlanDecision(raw: WireRecord): AgentPlanDecision {
  const confirm = objectOf(raw.confirm) ?? {}
  const progress = objectOf(raw.progress) ?? {}
  const reason = str(confirm, 'reason')
  const summary = str(progress, 'summary')
  const next = str(progress, 'next')
  return {
    action: str(raw, 'action'),
    goal: str(raw, 'goal'),
    complexity: str(raw, 'complexity'),
    steps: listOf(raw.steps, toAgentPlanStep),
    dispatches: listOf(raw.dispatches, (dispatch: WireRecord) => ({
      ref: str(dispatch, 'ref'),
      targetKind: dispatch.target_kind === 'human' ? 'human' : 'agent',
      targetId: str(dispatch, 'target_id'),
      message: str(dispatch, 'message'),
      dependsOn: listOf(dispatch.depends_on, String),
      contextFrom: listOf(dispatch.context_from, String),
      stepId: str(dispatch, 'step_id'),
      risk: str(dispatch, 'risk'),
      expectedOutput: str(dispatch, 'expected_output')
    })),
    confirm: {
      required: bool(confirm, 'required'),
      reason,
      reasons: reason ? reason.split(/[；;（]/).map((part) => part.replace(/[）)]/g, '').trim()).filter(Boolean) : [],
      question: str(confirm, 'question'),
      options: listOf(confirm.options, String),
      editable: confirm.editable !== false
    },
    progress: { percent: numOr(progress, 'percent'), note: [summary, next].filter(Boolean).join('\n') },
    findings: listOf(raw.findings, String),
    unknowns: listOf(raw.unknowns, String),
    shouldSummarize: isTrue(raw, 'need_summary')
  }
}

export function toAgentPlanStep(step: WireRecord): AgentPlanStep {
  return {
    id: str(step, 'id'),
    title: str(step, 'title'),
    status: str(step, 'status'),
    note: str(step, 'evidence')
  }
}

/** progress 帧（{percent, summary, steps}）→ UI。 */
export function toAgentProgress(raw: WireRecord, turnId: string): AgentProgressEvent {
  return {
    turnId,
    percent: numOr(raw, 'percent'),
    summary: str(raw, 'summary'),
    steps: listOf(raw.steps, toAgentPlanStep)
  }
}

export function toAgentPlanSnapshot(raw: WireRecord): AgentPlanSnapshot | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const decision = objectOf(raw.decision) ?? {}
  return {
    version: num(raw, 'version'),
    decision: toAgentPlanDecision(decision),
    confirmState: str(raw, 'confirm_state'),
    replans: num(raw, 'replans')
  }
}

/** 轮次：snake → camel；任务数组兜底 []。 */
export function toAgentTurn(raw: WireRecord): AgentTurn {
  const tasks = listOf(raw.tasks, toAgentTask)
  const plan = objectOf(raw.plan)
  return {
    id: str(raw, 'id'),
    threadId: str(raw, 'thread_id'),
    tagId: optStr(raw, 'tag_id'),
    status: str(raw, 'status') as AgentTurn['status'],
    errorCode: optStr(raw, 'error_code'),
    plan: plan ? toAgentPlanSnapshot(plan) : undefined,
    version: num(raw, 'version'),
    createdAt: str(raw, 'created_at'),
    updatedAt: str(raw, 'updated_at'),
    tasks,
    lastEventSeq: num(raw, 'last_event_seq')
  }
}

function toAgentTask(raw: WireRecord): AgentTask {
  return {
    id: str(raw, 'id'),
    turnId: str(raw, 'turn_id'),
    seq: num(raw, 'seq'),
    ref: optStr(raw, 'ref'),
    targetKind: raw.target_kind === 'human' ? 'human' : 'agent',
    targetId: str(raw, 'target_id'),
    instruction: str(raw, 'instruction'),
    status: str(raw, 'status') as AgentTask['status'],
    attempt: num(raw, 'attempt'),
    runId: optStr(raw, 'run_id'),
    assigneeId: optStr(raw, 'assignee_id'),
    replyText: optStr(raw, 'reply_text'),
    replyOutcome: raw.reply_outcome === 'unable' ? 'unable' : raw.reply_outcome === 'continue' ? 'continue' : undefined,
    repliedBy: optStr(raw, 'replied_by'),
    dependsOn: listOf(raw.depends_on, String),
    contextFrom: listOf(raw.context_from, String),
    stepId: optStr(raw, 'step_id'),
    risk: optStr(raw, 'risk'),
    expectedOutput: optStr(raw, 'expected_output'),
    result: optStr(raw, 'result'),
    errorCode: optStr(raw, 'error_code'),
    version: num(raw, 'version'),
    createdAt: str(raw, 'created_at')
  }
}

/** 人工待办：snake → camel。 */
export function toAgentHumanTask(raw: WireRecord): AgentHumanTask {
  return {
    taskId: str(raw, 'task_id'),
    turnId: str(raw, 'turn_id'),
    threadId: str(raw, 'thread_id'),
    threadTitle: optStr(raw, 'thread_title'),
    tagId: optStr(raw, 'tag_id'),
    instruction: str(raw, 'instruction'),
    status: str(raw, 'status'),
    assigneeId: str(raw, 'assignee_id'),
    version: num(raw, 'version'),
    createdAt: str(raw, 'created_at')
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
    repeatWarn: numOr(raw, 'repeat_warn'),
    repeatPause: numOr(raw, 'repeat_pause'),
    maxConcurrency: numOr(raw, 'max_concurrency'),
    idleTimeoutSeconds: numOr(raw, 'idle_timeout_seconds'),
    hardTimeoutSeconds: numOr(raw, 'hard_timeout_seconds')
  }
}

/** 助手（ACP 运行时）：既有 CloudAgent 字段 + 身份模式 / 执行框架 / 护栏。 */
export function toAgent(raw: WireRecord): Agent {
  return {
    ...toCloudAgent(raw),
    identityMode: isIdentityMode(raw.identity_mode) ? raw.identity_mode : 'autonomous',
    framework: strOr(raw, 'framework', 'codex-acp'),
    guardrails: toAgentGuardrails(objectOf(raw.guardrails))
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
    total: numOr(raw, 'total'),
    running: numOr(raw, 'running'),
    queued: numOr(raw, 'queued'),
    completed: numOr(raw, 'completed'),
    failed: numOr(raw, 'failed'),
    canceled: numOr(raw, 'canceled')
  }
}

/** 门户里单个助手的窗口画像。 */
export function toAgentInsight(raw: WireRecord): AgentInsight {
  return {
    agentId: str(raw, 'agent_id'),
    name: str(raw, 'name'),
    module: str(raw, 'module'),
    identityMode: isIdentityMode(raw.identity_mode) ? raw.identity_mode : 'autonomous',
    framework: strOr(raw, 'framework', 'codex-acp'),
    totalTokens: numOr(raw, 'total_tokens')
  }
}

/** 集群门户的窗口汇总。 */
export function toAgentInsights(raw: WireRecord): AgentInsights {
  return {
    period: strOr(raw, 'period'),
    stats: toAgentRunStats(objectOf(raw.stats)),
    agentCount: numOr(raw, 'agent_count'),
    tokens: numOr(raw, 'tokens'),
    successRate: numOr(raw, 'success_rate'),
    agents: listOf(raw.agents, toAgentInsight)
  }
}

/** 单次运行（runDTO 全字段）。 */
export function toRun(raw: WireRecord): Run {
  return {
    id: str(raw, 'id'),
    thread_id: str(raw, 'thread_id'),
    agent_id: str(raw, 'agent_id'),
    status: str(raw, 'status'),
    error: orUndefined(raw, 'error'),
    started_at: orUndefined(raw, 'started_at'),
    finished_at: orUndefined(raw, 'finished_at'),
    duration_ms: numOr(raw, 'duration_ms'),
    prompt_tokens: numOr(raw, 'prompt_tokens'),
    completion_tokens: numOr(raw, 'completion_tokens'),
    reasoning_tokens: numOr(raw, 'reasoning_tokens'),
    tool_calls: numOr(raw, 'tool_calls'),
    error_code: orUndefined(raw, 'error_code')
  }
}

/** 运行流的一行：run 全字段 + 来源 / 发起人 / 模型 / 缓存 token / 创建时间。 */
export function toRunListItem(raw: WireRecord): RunListItem {
  const source = raw.source
  return {
    ...toRun(raw),
    source: isRunSource(source) ? source : 'manual',
    initiatorId: orUndefined(raw, 'initiator_id'),
    model: orUndefined(raw, 'model'),
    cachedTokens: numOr(raw, 'cached_tokens'),
    createdAt: str(raw, 'created_at')
  }
}

/** 运行列表分页（全局运行流与单助手运行记录共用）。 */
export function toAgentRunPage(raw: WireRecord): AgentRunPage {
  const limit = raw.limit
  const offset = raw.offset
  return {
    runs: listOf(raw.runs, toRunListItem),
    total: numOr(raw, 'total'),
    limit: limit === undefined ? undefined : Number(limit),
    offset: offset === undefined ? undefined : Number(offset),
    stats: objectOf(raw.stats) ? toAgentRunStats(objectOf(raw.stats)) : undefined
  }
}

/** 单助手详情页的概览。 */
export function toAgentOverview(raw: WireRecord): AgentOverview {
  return {
    agent: toAgent(objectOf(raw.agent) ?? {}),
    stats: toAgentRunStats(objectOf(raw.stats)),
    runs: numOr(raw, 'runs'),
    tokens: numOr(raw, 'tokens'),
    avgDurationMs: numOr(raw, 'avg_duration_ms'),
    durations: listOf(raw.durations, (d: WireRecord) => ({
      label: str(d, 'label'),
      count: numOr(d, 'count')
    })),
    sources: listOf(raw.sources, (s: WireRecord) => ({
      source: str(s, 'source'),
      count: numOr(s, 'count')
    })),
    models: listOf(raw.models, (m: WireRecord) => ({
      model: str(m, 'model'),
      runs: numOr(m, 'runs'),
      promptTokens: numOr(m, 'prompt_tokens'),
      completionTokens: numOr(m, 'completion_tokens'),
      cachedTokens: numOr(m, 'cached_tokens')
    }))
  }
}

/** SSE v4 的 diffs 元素 → UI 文件变更块。 */
export function toAgentDiffBlocks(raw: unknown): AgentDiffBlock[] {
  return listOf(raw, (d: WireRecord) => ({
    path: str(d, 'path'),
    kind: orUndefined(d, 'kind'),
    patch: orUndefined(d, 'patch')
  }))
}

/** 单 run 详情：run 行 + 所属会话。 */
export function toAgentRunDetail(raw: WireRecord): AgentRunDetail {
  const thread = objectOf(raw.thread)
  return {
    run: toRunListItem(objectOf(raw.run) ?? {}),
    thread: thread ? toAgentThread(thread) : undefined
  }
}
