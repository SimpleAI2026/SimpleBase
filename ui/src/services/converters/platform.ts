// 平台域转换：项目 / 用户 / 认证 / S3 / 云函数 / 沙盒 / 定时任务 / 日志 / 指标 / LLM / 备份 / 触发器。

import type {
  BackupItem,
  CronJobCreate,
  CronJobItem,
  CronJobRunItem,
  GoFunctionItem,
  LlmSettings,
  LLMTrace,
  LLMTraceGroup,
  LLMTraceGroupListResult,
  LlmTraceGroupQuery,
  LogEvent,
  LogQuery,
  LogRetention,
  MetricsSummary,
  ProjectItem,
  RateLimitRule,
  RateLimitSettings,
  SandboxFileEntry,
  SandboxItem,
  S3FolderMeta,
  S3PublicResult,
  S3SiteInfo,
  TokenPair,
  TrendPoint,
  UserItem,
  ApiKeyItem,
  AuthUser,
  FunctionTrigger,
  FunctionTriggerInput,
  OAuthProviderConfig,
  OAuthProviderItem,
  EndUserItem,
  EndUserListResult
} from '@/services/types'
import { http } from '@/services/http'
import {
  bool,
  finiteNum,
  isTrue,
  listOf,
  num as numOf,
  objectOf,
  optNum,
  optStr,
  orDefault,
  orElse,
  orUndefined,
  pick,
  str,
  type WireRecord
} from '@/services/wire'
import { collectionWire } from '@/services/converters/data'

function textOrUndefined(value: unknown): string | undefined {
  return typeof value === 'string' && value ? value : undefined
}

/** 站点状态（S3 域后端已是 camelCase，这里只做类型收敛与兜底）。 */
export function toS3SiteInfo(raw: unknown): S3SiteInfo {
  const r = objectOf(raw) ?? {}
  return {
    baseUrl: textOrUndefined(r.baseUrl),
    publishable: isTrue(r, 'publishable'),
    reason: textOrUndefined(r.reason),
    mode: r.mode === 'path' || r.mode === 'subdomain' ? r.mode : undefined
  }
}

/** 文件 / 文件夹共用的外部访问字段。 */
function toS3Visibility(raw: unknown): S3PublicResult {
  const r = objectOf(raw) ?? {}
  return {
    public: isTrue(r, 'public'),
    publicUrl: orUndefined(r, 'publicUrl'),
    publicInherited: orUndefined(r, 'publicInherited')
  }
}

export function toS3FolderMeta(raw: unknown): S3FolderMeta {
  const r = objectOf(raw) ?? {}
  return { key: str(r, 'key'), ...toS3Visibility(r) }
}

export function toS3PublicResult(raw: unknown): S3PublicResult {
  return toS3Visibility(raw)
}

/* v8 ignore start -- 防御性字段映射：空/满 payload 双向已有 sparse 测试 */
export function toGoFuncVersion(raw: WireRecord) {
  return {
    version: numOf(raw, 'version'),
    exports: listOf(raw.exports, String),
    note: str(raw, 'note'),
    createdAt: str(raw, 'created_at'),
    active: bool(raw, 'active'),
    source: orUndefined(raw, 'source')
  }
}

/** GoFunctionItem：后端 snake_case → UI camelCase */
export function toGoFunctionItem(raw: WireRecord): GoFunctionItem {
  return {
    id: str(raw, 'id'),
    name: str(raw, 'name'),
    file: str(raw, 'file'),
    description: str(raw, 'description'),
    activeVersion: numOf(raw, 'active_version'),
    latestVersion: numOf(raw, 'latest_version'),
    published: bool(raw, 'published'),
    exports: listOf(raw.exports, String),
    versions: Array.isArray(raw.versions) ? raw.versions.map((v: WireRecord) => toGoFuncVersion(v)) : undefined,
    source: orUndefined(raw, 'source'),
    createdAt: str(raw, 'created_at'),
    updatedAt: str(raw, 'updated_at')
  }
}
/* v8 ignore stop */

/* ---------- 云沙盒：E2B 兼容 API。控制面 /e2b/**，envd 面 /e2b/envd/**，扩展 /e2b/ext/** ---------- */
export const E2B_BASE = '/e2b'

export const ENVD_BASE = '/e2b/envd'

export const SB_META_NAME = 'name'

const SB_META_SOURCE = 'simplebase.source'

export function e2bHeaders(projectId: string): Record<string, string> {
  return { 'X-SimpleBase-Project': projectId }
}

export function sandboxPath(id: string, suffix = ''): string {
  return E2B_BASE + '/sandboxes/' + encodeURIComponent(id) + suffix
}

export function num(v: unknown): number {
  return finiteNum(v)
}

/** 单条限频覆盖规则 wire → UI。 */
export function rateLimitRule(raw: WireRecord): RateLimitRule {
  return {
    method: str(raw, 'method'),
    path: str(raw, 'path'),
    perSecond: num(raw.per_second),
    perMinute: num(raw.per_minute),
    updatedAt: str(raw, 'updated_at')
  }
}

/** 项目限频配置 wire → UI。 */
export function rateLimitSettings(raw: WireRecord): RateLimitSettings {
  const defaults = objectOf(raw.defaults) ?? {}
  const max = objectOf(raw.max) ?? {}
  return {
    enabled: bool(raw, 'enabled'),
    defaults: { perSecond: num(defaults.per_second), perMinute: num(defaults.per_minute) },
    max: { perSecond: num(max.per_second), perMinute: num(max.per_minute) },
    rules: listOf(raw.rules, (rule: WireRecord) => rateLimitRule(rule)),
    canManage: bool(raw, 'can_manage')
  }
}

export function toSandboxItem(raw: Record<string, unknown>): SandboxItem {
  const ext = objectOf(raw.x_simplebase) ?? {}
  const metadata = (objectOf(raw.metadata) ?? {}) as Record<string, string>
  const source = ext.source ?? metadata[SB_META_SOURCE] ?? ''
  return {
    id: str(raw, 'sandboxID'),
    name: str(metadata, SB_META_NAME),
    templateId: str(raw, ['alias', 'templateID']),
    state: raw.state === 'running' ? 'running' : 'paused',
    status: str(ext, 'status'),
    source: String(source),
    cpuCount: num(raw.cpuCount),
    memoryMB: num(raw.memoryMB),
    startedAt: optStr(raw, 'startedAt'),
    endAt: optStr(raw, 'endAt'),
    lastActiveAt: optStr(ext, 'lastActiveAt'),
    lastError: optStr(ext, 'lastError'),
    idleTimeoutS: num(ext.idleTimeoutS),
    metadata
  }
}

/** envd 的 EntryInfo：type 是枚举字符串，size 是字符串形式的 int64。 */
export function toSandboxFileEntry(raw: Record<string, unknown>): SandboxFileEntry {
  return {
    name: str(raw, 'name'),
    path: str(raw, 'path'),
    kind: raw.type === 'FILE_TYPE_DIRECTORY' ? 'directory' : 'file',
    size: num(raw.size),
    permissions: str(raw, 'permissions'),
    modifiedTime: optStr(raw, 'modifiedTime')
  }
}

/** envd 的一元 Connect-JSON 调用。 */
export function envdRpc(projectId: string, id: string, method: string, body: Record<string, unknown>) {
  return http.post(ENVD_BASE + method, body, {
    headers: { ...e2bHeaders(projectId), 'Connect-Protocol-Version': '1', 'E2b-Sandbox-Id': id }
  })
}

/** 未识别的调度类型回退 cron（旧数据兼容）。 */
function toCronScheduleKind(raw: unknown): CronJobItem['scheduleKind'] {
  if (raw === 'interval') return 'interval'
  if (raw === 'once') return 'once'
  return 'cron'
}

/** CronJobItem：后端 snake_case → UI camelCase。raw 可能缺失（响应体为空）。 */
export function toCronJobItem(raw: WireRecord | null | undefined): CronJobItem {
  return {
    id: str(raw, 'id'),
    name: str(raw, 'name'),
    description: str(raw, 'description'),
    targetKind: raw?.target_kind === 'agent' ? 'agent' : 'function',
    agentId: optStr(raw, 'agent_id'),
    agentThreadId: optStr(raw, 'agent_thread_id'),
    agentPrompt: optStr(raw, 'agent_prompt'),
    scheduleKind: toCronScheduleKind(raw?.schedule_kind),
    cronExpr: str(raw, 'cron_expr'),
    intervalSeconds: optNum(raw, 'interval_seconds'),
    runAt: orUndefined(raw, 'run_at'),
    funcFile: str(raw, 'func_file'),
    funcExport: str(raw, 'func_export'),
    inputJson: str(raw, 'input_json', '{}'),
    enabled: bool(raw, 'enabled'),
    lastRunAt: orUndefined(raw, 'last_run_at'),
    nextRunAt: orUndefined(raw, 'next_run_at'),
    lastStatus: str(raw, 'last_status'),
    lastError: str(raw, 'last_error'),
    runCount: numOf(raw, 'run_count'),
    targetMissing: bool(raw, 'target_missing'),
    createdAt: str(raw, 'created_at'),
    updatedAt: str(raw, 'updated_at')
  }
}

export function toCronJobRunItem(raw: WireRecord | null | undefined): CronJobRunItem {
  return {
    id: str(raw, 'id'),
    jobId: str(raw, 'job_id'),
    trigger: raw?.trigger === 'manual' ? 'manual' : 'scheduled',
    status: str(raw, 'status') as CronJobRunItem['status'],
    error: str(raw, 'error'),
    durationMs: numOf(raw, 'duration_ms'),
    responseJson: str(raw, 'response_json'),
    startedAt: orUndefined(raw, 'started_at'),
    finishedAt: orUndefined(raw, 'finished_at'),
    createdAt: str(raw, 'created_at')
  }
}

/** CronJobCreate → 后端 snake_case body */
export function cronJobBody(body: Partial<CronJobCreate>) {
  const out: Record<string, unknown> = {
    description: body.description ?? '',
    schedule_kind: body.scheduleKind,
    target_kind: body.targetKind ?? 'function'
  }
  if (body.targetKind === 'agent') {
    out.agent_id = body.agentId ?? ''
    out.agent_prompt = body.agentPrompt ?? ''
  } else {
    out.func_file = body.funcFile
    out.func_export = body.funcExport
    out.input_json = body.inputJson ?? '{}'
  }
  if (body.name != null) out.name = body.name
  if (body.cronExpr != null) out.cron_expr = body.cronExpr
  if (body.intervalSeconds != null) out.interval_seconds = body.intervalSeconds
  if (body.runAt != null) out.run_at = body.runAt
  if (body.enabled != null) out.enabled = body.enabled
  return out
}

export function optionalNumber(v: unknown): number | null {
  if (v === null || v === undefined || v === '') return null
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

export function toMetricsSummary(d: unknown): MetricsSummary {
  const raw = objectOf(d) ?? {}
  return {
    totalRequests: numOf(raw, ['total_requests', 'totalRequests']),
    errorRate: numOf(raw, ['error_rate', 'errorRate']),
    avgLatencyMs: numOf(raw, ['avg_latency_ms', 'avgLatencyMs']),
    activeDatabases: numOf(raw, ['active_databases', 'activeDatabases']),
    latencyP50Ms: optionalNumber(pick(raw, ['latency_p50_ms', 'latencyP50Ms'])),
    latencyP90Ms: optionalNumber(pick(raw, ['latency_p90_ms', 'latencyP90Ms'])),
    latencyP99Ms: optionalNumber(pick(raw, ['latency_p99_ms', 'latencyP99Ms'])),
    latencySampleCount: numOf(raw, ['latency_sample_count', 'latencySampleCount']),
    latencyOverflowMs: numOf(raw, ['latency_overflow_ms', 'latencyOverflowMs'], 30000)
  }
}

/** 趋势接口兼容两种形状：裸数组，或 `{ points: [...] }`；其余视为空。 */
function trendPointList(d: unknown): unknown[] {
  if (Array.isArray(d)) return d
  const points = (d as { points?: unknown } | null | undefined)?.points
  return listOf(points)
}

export function toTrendPoints(d: unknown): TrendPoint[] {
  return trendPointList(d).map((item) => {
    const p = objectOf(item)
    return {
      date: str(p, 'date'),
      requests: numOf(p, 'requests'),
      errors: numOf(p, 'errors')
    }
  })
}

export function logQueryParams(q?: LogQuery) {
  if (!q) return undefined
  const params: Record<string, string | number> = {}
  if (q.level) params.level = q.level
  if (q.q) params.q = q.q
  if (q.from) params.from = q.from
  if (q.to) params.to = q.to
  if (q.limit) params.limit = q.limit
  return params
}

export function toLogEvent(raw: WireRecord | null | undefined): LogEvent {
  return {
    id: str(raw, ['id', 'ID']),
    projectId: str(raw, ['project_id', 'projectId', 'ProjectID']),
    level: str(raw, ['level', 'Level']),
    logger: str(raw, ['logger', 'Logger']),
    message: str(raw, ['message', 'Message']),
    fieldsJson: pick<string | null | undefined>(raw, ['fields_json', 'fieldsJson', 'FieldsJSON']) ?? undefined,
    requestId: pick<string | null | undefined>(raw, ['request_id', 'requestId', 'RequestID']) ?? undefined,
    occurredAt: str(raw, ['occurred_at', 'occurredAt', 'OccurredAt'])
  }
}

export function toLogRetention(raw: unknown): LogRetention {
  const d = objectOf(raw) ?? {}
  return {
    scope: str(d, ['scope', 'Scope']),
    keepDays: numOf(d, ['keep_days', 'keepDays', 'KeepDays'], 14),
    updatedAt: str(d, ['updated_at', 'updatedAt', 'UpdatedAt'])
  }
}

export function toLlmSettings(raw: WireRecord | undefined): LlmSettings {
  const d = objectOf(raw) ?? {}
  return {
    defaultProvider: orUndefined(d, ['default_provider', 'defaultProvider']),
    defaultModel: orUndefined(d, ['default_model', 'defaultModel']),
    baseUrl: orUndefined(d, ['base_url', 'baseUrl']),
    apiKeyMasked: orUndefined(d, ['api_key_masked', 'apiKeyMasked']),
    hasApiKey: bool(d, ['has_api_key', 'hasApiKey']),
    temperature: pick<number | undefined>(d, 'temperature') ?? undefined,
    maxTokens: pick<number | undefined>(d, ['max_tokens', 'maxTokens']) ?? undefined
  }
}

export function toLLMTrace(raw: WireRecord | null | undefined): LLMTrace {
  const d = objectOf(raw) ?? {}
  return {
    id: str(d, ['id', 'ID']),
    projectId: str(d, ['project_id', 'projectId', 'ProjectID']),
    requestId: str(d, ['request_id', 'requestId', 'RequestID']),
    source: str(d, ['source', 'Source']),
    provider: str(d, ['provider', 'Provider']),
    model: str(d, ['model', 'Model']),
    status: str(d, ['status', 'Status']),
    stream: bool(d, ['stream', 'Stream']),
    durationMs: numOf(d, ['duration_ms', 'durationMs', 'DurationMs']),
    inputTokens: numOf(d, ['input_tokens', 'inputTokens', 'InputTokens']),
    outputTokens: numOf(d, ['output_tokens', 'outputTokens', 'OutputTokens']),
    errorCode: optStr(d, ['error_code', 'errorCode', 'ErrorCode']),
    errorMessage: optStr(d, ['error_message', 'errorMessage', 'ErrorMessage']),
    traceId: str(d, ['trace_id', 'traceId', 'TraceID']),
    caller: str(d, ['caller', 'Caller']),
    spanKind: str(d, ['span_kind', 'spanKind', 'SpanKind']),
    name: str(d, ['name', 'Name']),
    inputJson: optStr(d, ['input_json', 'inputJson', 'InputJSON']),
    outputJson: optStr(d, ['output_json', 'outputJson', 'OutputJSON']),
    toolsJson: optStr(d, ['tools_json', 'toolsJson', 'ToolsJSON']),
    createdAt: str(d, ['created_at', 'createdAt', 'CreatedAt'])
  }
}

/** 分组列表查询参数序列化：与服务端 Groups handler 一一对应。 */
export function llmTraceGroupParams(q?: LlmTraceGroupQuery): Record<string, string> {
  if (!q) return {}
  const out: Record<string, string> = {}
  if (q.caller) out.caller = q.caller
  if (q.status) out.status = q.status
  if (q.model) out.model = q.model
  if (q.from) out.from = q.from
  if (q.to) out.to = q.to
  if (q.limit != null) out.limit = String(q.limit)
  if (q.offset != null) out.offset = String(q.offset)
  return out
}

function toLLMTraceGroup(raw: WireRecord | null | undefined): LLMTraceGroup {
  const d = objectOf(raw) ?? {}
  return {
    traceId: str(d, ['trace_id', 'traceId', 'TraceID']),
    caller: str(d, ['caller', 'Caller']),
    model: str(d, ['model', 'Model']),
    provider: str(d, ['provider', 'Provider']),
    status: str(d, ['status', 'Status']),
    stream: bool(d, ['stream', 'Stream']),
    startedAt: str(d, ['started_at', 'startedAt', 'StartedAt']),
    finishedAt: str(d, ['finished_at', 'finishedAt', 'FinishedAt']),
    spanCount: numOf(d, ['span_count', 'spanCount', 'SpanCount']),
    toolCount: numOf(d, ['tool_count', 'toolCount', 'ToolCount']),
    llmCount: numOf(d, ['llm_count', 'llmCount', 'LLMCount']),
    inputTokens: numOf(d, ['input_tokens', 'inputTokens', 'InputTokens']),
    outputTokens: numOf(d, ['output_tokens', 'outputTokens', 'OutputTokens']),
    durationMs: numOf(d, ['duration_ms', 'durationMs', 'DurationMs']),
    errorCode: optStr(d, ['error_code', 'errorCode', 'ErrorCode']),
    requestId: str(d, ['request_id', 'requestId', 'RequestID'])
  }
}

export function toLLMTraceGroupListResult(raw: WireRecord | undefined): LLMTraceGroupListResult {
  const d = objectOf(raw) ?? {}
  return {
    groups: listOf<WireRecord>(d.groups).map((r) => toLLMTraceGroup(r)),
    total: numOf(d, 'total')
  }
}

export function toBackupItem(value: unknown): BackupItem {
  const raw = collectionWire(value)
  return {
    id: str(raw, 'id'),
    projectId: str(raw, 'project_id'),
    sizeBytes: num(raw.size_bytes),
    sha256: str(raw, 'sha256'),
    engine: str(raw, 'engine'),
    formatVersion: num(raw.format_version),
    status: str(raw, 'status'),
    createdAt: str(raw, 'created_at'),
    expiresAt: optStr(raw, 'expires_at')
  }
}

export function toFunctionTrigger(value: unknown): FunctionTrigger {
  const raw = collectionWire(value)
  return {
    id: str(raw, 'id'),
    projectId: str(raw, 'project_id'),
    kind: raw.kind === 'http' || raw.kind === 'object_event' ? raw.kind : 'record_change',
    target: str(raw, 'target'),
    events: listOf(raw.events, String),
    funcFile: str(raw, 'func_file'),
    funcExport: str(raw, 'func_export'),
    filter: optStr(raw, 'filter'),
    enabled: isTrue(raw, 'enabled'),
    createdAt: str(raw, 'created_at'),
    updatedAt: str(raw, 'updated_at')
  }
}

export function toTriggerWire(input: Partial<FunctionTriggerInput>) {
  return {
    kind: input.kind,
    target: input.target,
    events: input.events,
    func_file: input.funcFile,
    func_export: input.funcExport,
    filter: input.filter,
    enabled: input.enabled
  }
}

export function toProjectItem(raw: WireRecord): ProjectItem {
  return {
    id: str(raw, 'id'),
    name: str(raw, 'name'),
    engine: raw.engine === 'sqlite' ? 'sqlite' : raw.engine === 'duckdb' ? 'duckdb' : undefined,
    personal: isTrue(raw, 'personal'),
    createdAt: str(raw, ['created_at', 'createdAt'])
  }
}

/** ApiKeyItem：后端 snake_case → UI camelCase */
export function toApiKeyItem(raw: WireRecord): ApiKeyItem {
  return {
    id: str(raw, 'id'),
    projectId: str(raw, 'project_id'),
    permissions: listOf(raw.permissions, String),
    createdAt: str(raw, 'created_at'),
    revokedAt: orUndefined(raw, 'revoked_at')
  }
}

/** AuthUser：后端 snake_case → UI camelCase */
export function toAuthUser(d: WireRecord): AuthUser {
  return {
    id: pick(d, 'id'),
    username: pick(d, 'username'),
    role: pick(d, 'role'),
    displayName: orElse(d, 'display_name', ''),
    email: orElse(d, 'email', ''),
    status: pick(d, 'status'),
    mustChangePassword: bool(d, 'must_change_password'),
    createdBy: orElse(d, 'created_by', ''),
    createdAt: orElse(d, 'created_at', ''),
    lastLoginAt: orElse(d, 'last_login_at', '')
  }
}

export function toTokenPair(d: WireRecord): TokenPair {
  return {
    tokenType: orElse(d, 'token_type', 'Bearer'),
    accessToken: orElse(d, 'access_token', ''),
    expiresIn: orElse(d, 'expires_in', 0),
    refreshToken: orElse(d, 'refresh_token', ''),
    user: toAuthUser(objectOf(d.user) ?? {})
  }
}

export function toUserItem(d: WireRecord): UserItem {
  return { ...toAuthUser(d), projectCount: orDefault(d, 'project_count', 0) }
}

export function toOAuthProviderItem(raw: WireRecord): OAuthProviderItem {
  return {
    name: str(raw, 'name'),
    displayName: str(raw, ['display_name', 'name']),
    enabled: bool(raw, 'enabled'),
    configured: bool(raw, 'configured'),
    clientId: str(raw, 'client_id'),
    secretConfigured: bool(raw, 'secret_configured')
  }
}

export function toOAuthProviderConfig(raw: WireRecord): OAuthProviderConfig {
  return {
    providers: listOf(raw.providers, toOAuthProviderItem),
    callbackUrl: str(raw, 'callback_url'),
    returnOrigins: listOf(raw.return_origins, String),
    autoSignup: bool(raw, 'auto_signup')
  }
}

export function toEndUserItem(raw: WireRecord): EndUserItem {
  return {
    id: str(raw, 'id'),
    externalId: str(raw, 'external_id'),
    displayName: str(raw, 'display_name'),
    email: str(raw, 'email'),
    status: str(raw, 'status'),
    createdAt: str(raw, 'created_at'),
    identities: listOf(raw.identities, (identity: WireRecord) => ({
      provider: str(identity, 'provider'),
      providerUserId: str(identity, 'provider_user_id'),
      createdAt: str(identity, 'created_at')
    }))
  }
}

export function toEndUserList(raw: WireRecord): EndUserListResult {
  return {
    items: listOf(raw.items, toEndUserItem),
    page: numOf(raw, 'page', 1),
    pageSize: numOf(raw, 'page_size', 50),
    total: numOf(raw, 'total')
  }
}
