// 文件说明：http-api/agent.ts — `httpApi` 的云助手（助手、会话、标签、轮次、审批、MCP）部分；只在这里出现对应的 URL 与 wire → UI 转换。
// 与 http-api.ts、其余域文件共同组成 `Api` 的唯一实现，不要在页面里直接 import 本文件。
import type {
  Agent,
  AgentIdentityGuardrailsPatch,
  AgentInsights,
  AgentModuleInfo,
  AgentOverview,
  AgentRun,
  AgentRunDetail,
  AgentRunPage,
  AgentRunQuery,
  AgentRunStartResult,
  ActiveAgentRun,
  Api
} from '@/services/types'
import {
  toAgent,
  toAgentApproval,
  toAgentHumanTask,
  toAgentInsights,
  toAgentOverview,
  toAgentRunDetail,
  toAgentRunPage,
  toAgentTag,
  toAgentTurn,
  toAgentWorkspaceCapabilities,
  fromAgentIdentityGuardrailsPatch,
  fromAgentTagInput,
  toAgentMessage,
  toAgentThread,
  toCloudAgent,
  toMcpBuiltinServer,
  toMcpServer,
  toMcpTestResult,
  toRun
} from '@/services/converters/agent'
import { attachAgentRun, attachAgentTurn, streamAgentRun, streamAgentTurn } from '@/services/agent-stream'
import { projectPath } from '@/services/paths'
import { listOf, numOr, objectOf, str, strOr, type WireRecord } from '@/services/wire'
import { del, done, get, patch, post, put } from '@/services/http-api/request'

/** 工具调用确认：会话内确认卡与审批队列共用同一个端点。 */
const confirmToolCall: Api['agentThreads']['confirm'] = (projectId, runId, callId, approve) =>
  done(post(projectPath(projectId, 'agent-runs', runId, 'confirmations', callId), { approve }))

/** 回答 run 的提问：action=submit 提交答案 / 选项，action=decline 表示无法处理。 */
const answerAgentQuestion: Api['agentThreads']['answerQuestion'] = (projectId, runId, callId, body) =>
  done(post(projectPath(projectId, 'agent-runs', runId, 'questions', callId), {
    action: body.action,
    answer: body.answer,
    option_id: body.optionId
  }))

export const agentApi = {
  agents: {
    modules: (projectId) =>
      get(projectPath(projectId, 'agents', 'modules')).then((d) => listOf<AgentModuleInfo>(d?.modules)),
    list: (projectId) =>
      get(projectPath(projectId, 'agents')).then((d) => listOf(d?.agents, (raw: WireRecord) => toAgent(raw))),
    get: (projectId, agentId) =>
      get(projectPath(projectId, 'agents', agentId)).then((d) => toAgent(d ?? {})),
    create: (projectId, body) =>
      post(projectPath(projectId, 'agents'), body).then((d) => toCloudAgent(d ?? {})),
    patch: (projectId, agentId, body) =>
      patch(projectPath(projectId, 'agents', agentId), body).then((d) => toCloudAgent(d ?? {})),
    remove: (projectId, agentId) =>
      done(del(projectPath(projectId, 'agents', agentId))),
    models: (projectId) =>
      get(projectPath(projectId, 'agents', 'models')).then((d) => ({
        default_model: strOr(d, 'default_model'),
        models: listOf(d?.models).map((m: WireRecord) => ({
          provider: strOr(m, 'provider'),
          name: strOr(m, 'name')
        }))
      })),
    /** ACP 运行时：集群门户的窗口汇总（指标 + 按助手分布；queue 字段保留给接口兼容）。 */
    insights: (projectId, period) => fetchAgentInsights(period, projectId),
    /** ACP 运行时：全局运行流（跨助手）。 */
    runs: (projectId, params) => fetchAgentRuns(params, projectId),
    /** ACP 运行时：单助手的运行列表 + 状态计数。 */
    runsForAgent: (projectId, agentId, params) => fetchAgentRunsForAgent(agentId, params, projectId),
    /** ACP 运行时：单助手概览。 */
    overview: (projectId, agentId, period) => fetchAgentOverview(agentId, period, projectId),
    /** ACP 运行时：单 run 详情。 */
    run: (projectId, runId) => fetchAgentRun(runId, projectId),
    /** ACP 运行时：门户一键运行（非流式）。 */
    startRun: (projectId, agentId, body) => startAgentRun(agentId, body, projectId),
    /** ACP 运行时：更新身份模式与护栏。 */
    updateIdentityAndGuardrails: (projectId, agentId, patch) =>
      updateAgentIdentityAndGuardrails(agentId, patch, projectId)
  },

  agentThreads: {
    /** 协作协议能力探测。注意是项目级独立路由，不在 /agent-threads 下（后端 routes_agent.go）。 */
    capabilities: (projectId) =>
      get(projectPath(projectId, 'agent-workspace-capabilities')).then((d) => toAgentWorkspaceCapabilities(d ?? {})),
    list: (projectId, agentId = '') =>
      get(projectPath(projectId, 'agent-threads'), { params: agentId ? { agent_id: agentId } : {} })
        .then((d) => listOf(d?.threads, (raw: WireRecord) => toAgentThread(raw))),
    /** 分页（可按助手或标签过滤）。 */
    pageBy: (projectId, q = {}) => {
      const params: Record<string, unknown> = {}
      if (q.limit !== undefined) params.limit = q.limit
      if (q.cursor) params.cursor = q.cursor
      if (q.agentId) params.agent_id = q.agentId
      if (q.tagId) params.tag_id = q.tagId
      return get(projectPath(projectId, 'agent-threads'), { params }).then((d) => ({
        threads: listOf(d?.threads, (raw: WireRecord) => toAgentThread(raw)),
        next_cursor: strOr(d, 'next_cursor')
      }))
    },
    create: (projectId, opts = {}) => {
      const body: Record<string, unknown> = {
        ...(opts.title !== undefined ? { title: opts.title } : {}),
        ...(opts.agentId ? { agent_id: opts.agentId } : {}),
        ...(opts.tagId ? { tag_id: opts.tagId } : {}),
        ...(opts.dispatchMode ? { dispatch_mode: opts.dispatchMode } : {}),
        ...(opts.threadKind ? { thread_kind: opts.threadKind } : {}),
        ...(opts.source ? { source: opts.source } : {})
      }
      return post(projectPath(projectId, 'agent-threads'), body).then((d) => toAgentThread(d ?? {}))
    },
    /** 单个会话详情（深链补齐）。 */
    get: (projectId, threadId) =>
      get(projectPath(projectId, 'agent-threads', threadId)).then((d) => toAgentThread(d ?? {})),
    rename: (projectId, threadId, title) =>
      patch(projectPath(projectId, 'agent-threads', threadId), { title }).then((d) => toAgentThread(d ?? {})),
    remove: (projectId, threadId) =>
      done(del(projectPath(projectId, 'agent-threads', threadId))),
    runs: (projectId, threadId, limit = 20) =>
      get(projectPath(projectId, 'agent-threads', threadId, 'runs'), { params: { limit } })
        .then((d) => listOf<AgentRun>(d?.runs)),
    turns: (projectId, threadId, limit = 20) =>
      get(projectPath(projectId, 'agent-threads', threadId, 'turns'), { params: { limit } })
        .then((d) => listOf(d?.turns, (raw: WireRecord) => toAgentTurn(raw))),
    messages: (projectId, threadId) =>
      get(projectPath(projectId, 'agent-threads', threadId, 'messages'))
        .then((d) => listOf(d?.messages, (raw: WireRecord) => toAgentMessage(raw))),
    streamRun: streamAgentRun,
    /** v3：Plan 协作轮次（多目标 @）。 */
    streamTurn: streamAgentTurn,
    attachTurn: attachAgentTurn,
    attachRun: attachAgentRun,
    cancel: (projectId, runId) =>
      post<AgentRun>(projectPath(projectId, 'agent-runs', runId, 'cancel')),
    active: (projectId) =>
      get(projectPath(projectId, 'agent-runs', 'active'))
        .then((d) => listOf<ActiveAgentRun>(d?.runs)),
    confirm: confirmToolCall,
    answerQuestion: answerAgentQuestion
  },

  /** 工作台标签 CRUD。 */
  agentTags: {
    list: (projectId) =>
      get(projectPath(projectId, 'agent-tags')).then((d) => listOf(d?.tags, (raw: WireRecord) => toAgentTag(raw))),
    create: (projectId, input) =>
      post(projectPath(projectId, 'agent-tags'), fromAgentTagInput(input)).then((d) => toAgentTag(d ?? {})),
    patch: (projectId, tagId, input) =>
      patch(projectPath(projectId, 'agent-tags', tagId), fromAgentTagInput(input)).then((d) => toAgentTag(d ?? {})),
    remove: (projectId, tagId) =>
      done(del(projectPath(projectId, 'agent-tags', tagId))),
    /** v2：加入已有成员，或「新建助手并加入」（二者互斥，newAgent 优先）。 */
    addMembers: (projectId, tagId, body) =>
      post(projectPath(projectId, 'agent-tags', tagId, 'members'), body)
        .then((d) => toAgentTag(d ?? {}))
  },

  /** v2：协作轮次与人工待办。 */
  agentTurns: {
    get: (projectId, turnId) =>
      get(projectPath(projectId, 'agent-turns', turnId)).then((d) => toAgentTurn(d ?? {})),
    /** 取消整轮 / 重试单个任务 / 恢复。 */
    act: (projectId, turnId, body) =>
      post(projectPath(projectId, 'agent-turns', turnId, 'actions'), body)
        .then((d) => toAgentTurn(d ?? {})),
    /** 人工回复（continue / unable）；与工具审批严格分离。 */
    reply: (projectId, taskId, body) =>
      post(projectPath(projectId, 'agent-tasks', taskId, 'replies'), body)
        .then((d) => toAgentTurn(d ?? {})),
    confirmPlan: (projectId, turnId, body) =>
      post(projectPath(projectId, 'agent-turns', turnId, 'plan-confirmations'), {
        approve: body.approve,
        edits: body.edits ?? [],
        ...(body.expectedVersion !== undefined ? { expected_version: body.expectedVersion } : {})
      }).then((d) => toAgentTurn(d ?? {})),
    /** 待办列表与角标；assignee='me' 表示当前登录用户。 */
    humanTasks: (projectId, assignee = 'me', status = 'pending') =>
      get(projectPath(projectId, 'agent-human-tasks'), { params: { assignee, status } })
        .then((d) => ({
          tasks: listOf(d?.tasks, (raw: WireRecord) => toAgentHumanTask(raw)),
          pending: numOr(d, 'pending')
        }))
  },

  agentApprovals: {
    list: (projectId, status = '', limit = 50) =>
      get(projectPath(projectId, 'agent-approvals'), {
        params: { ...(status ? { status } : {}), limit }
      }).then((d) => ({
        approvals: listOf(d?.approvals, (raw: WireRecord) => toAgentApproval(raw)),
        pending: numOr(d, 'pending')
      })),
    resolve: confirmToolCall
  },

  mcpServers: {
    list: (projectId) =>
      get(projectPath(projectId, 'mcp', 'servers')).then((d) => ({
        servers: listOf<WireRecord>(d?.servers).map((s) => toMcpServer(s)),
        builtin: listOf<WireRecord>(d?.builtin).map((b) => toMcpBuiltinServer(b))
      })),
    create: (projectId, body) =>
      post(projectPath(projectId, 'mcp', 'servers'), body).then((d) => toMcpServer(d ?? {})),
    update: (projectId, serverId, body) =>
      patch(projectPath(projectId, 'mcp', 'servers', serverId), body).then((d) => toMcpServer(d ?? {})),
    remove: (projectId, serverId) =>
      done(del(projectPath(projectId, 'mcp', 'servers', serverId))),
    test: (projectId, serverId) =>
      post(projectPath(projectId, 'mcp', 'servers', serverId, 'test')).then((d) => toMcpTestResult(d ?? {})),
    setBuiltinEnabled: (projectId, name, enabled) =>
      done(put(projectPath(projectId, 'mcp', 'builtin', name, 'state'), { enabled })),
    testBuiltin: (projectId, name) =>
      post(projectPath(projectId, 'mcp', 'builtin', name, 'test')).then((d) => toMcpTestResult(d ?? {}))
  },
} satisfies Partial<Api>

// —— ACP 运行时（codex-acp）：集群门户 / 全局运行流 / 单助手概览 ——
//
// 用法：页面既可经 `api.agents.*`（项目 ID 显式，见 services/api.ts），
// 也可直接 import 本文件的命名导出（项目 ID 省略时取当前项目）。

/**
 * 解析项目 ID：显式传入优先，否则取当前项目。
 *
 * 服务层不静态依赖 store（stores/project → services/api → 本文件 会成环），
 * 这里按需动态导入；与 services/http.ts 处理 401 时动态取 auth store 同源。
 */
async function resolveProjectId(explicit?: string): Promise<string> {
  if (explicit && explicit.trim()) return explicit
  const { useProjectStore } = await import('@/stores/project')
  return useProjectStore().id
}

/** 集群门户的窗口汇总（GET /agents/insights）；period ∈ 1h|24h|7d|30d|all。 */
export async function fetchAgentInsights(period?: string, projectId?: string): Promise<AgentInsights> {
  const pid = await resolveProjectId(projectId)
  return get(projectPath(pid, 'agents', 'insights'), { params: period ? { period } : {} })
    .then((d) => toAgentInsights(d ?? {}))
}

/** 全局运行流（GET /agent-runs）：跨助手查看手动 / 定时 / 触发 / 协作群子任务。 */
export async function fetchAgentRuns(params: AgentRunQuery = {}, projectId?: string): Promise<AgentRunPage> {
  const pid = await resolveProjectId(projectId)
  const query: Record<string, unknown> = {}
  if (params.agentId) query.agent_id = params.agentId
  if (params.status) query.status = params.status
  if (params.source) query.source = params.source
  if (params.q) query.q = params.q
  if (params.limit !== undefined) query.limit = params.limit
  if (params.offset !== undefined) query.offset = params.offset
  return get(projectPath(pid, 'agent-runs'), { params: query }).then((d) => toAgentRunPage(d ?? {}))
}

/** 单助手的运行列表 + 窗口内状态计数（GET /agents/:agentID/runs）。 */
export async function fetchAgentRunsForAgent(
  agentId: string,
  params: { status?: string; limit?: number; offset?: number } = {},
  projectId?: string
): Promise<AgentRunPage> {
  const pid = await resolveProjectId(projectId)
  const query: Record<string, unknown> = {}
  if (params.status) query.status = params.status
  if (params.limit !== undefined) query.limit = params.limit
  if (params.offset !== undefined) query.offset = params.offset
  return get(projectPath(pid, 'agents', agentId, 'runs'), { params: query })
    .then((d) => toAgentRunPage(d ?? {}))
}

/** 单助手概览（GET /agents/:agentID/overview）：指标 / 耗时直方图 / 来源占比 / 模型用量。 */
export async function fetchAgentOverview(agentId: string, period?: string, projectId?: string): Promise<AgentOverview> {
  const pid = await resolveProjectId(projectId)
  return get(projectPath(pid, 'agents', agentId, 'overview'), { params: period ? { period } : {} })
    .then((d) => toAgentOverview(d ?? {}))
}

/** 单 run 详情（GET /agent-runs/:runID）：run 行 + 所属会话。 */
export async function fetchAgentRun(runId: string, projectId?: string): Promise<AgentRunDetail> {
  const pid = await resolveProjectId(projectId)
  return get(projectPath(pid, 'agent-runs', runId)).then((d) => toAgentRunDetail(d ?? {}))
}

/**
 * 门户一键运行（POST /agents/:agentID/runs）。
 *
 * stream=false 走同步等待，返回 run 与助手消息；
 * stream=true 由后端直接返回 SSE（前端复用现有流式助手入口，本函数只用于非流式）。
 */
export async function startAgentRun(
  agentId: string,
  body: { content: string; stream: boolean },
  projectId?: string
): Promise<AgentRunStartResult> {
  const pid = await resolveProjectId(projectId)
  return post(projectPath(pid, 'agents', agentId, 'runs'), { content: body.content, stream: body.stream })
    .then((d) => {
      const data = objectOf(d) ?? {}
      const rawRun = objectOf(data.run) ?? {}
      const rawMessage = objectOf(data.message)
      const message = rawMessage ? toAgentMessage(rawMessage) : undefined
      return {
        run: toRun(rawRun),
        message: message && message.id ? message : undefined,
        agentId: str(data, 'agent_id')
      }
    })
}

/** 更新身份模式与护栏（PATCH /agents/:agentID）；只提交显式给出的字段。 */
export async function updateAgentIdentityAndGuardrails(
  agentId: string,
  input: AgentIdentityGuardrailsPatch,
  projectId?: string
): Promise<Agent> {
  const pid = await resolveProjectId(projectId)
  return patch(projectPath(pid, 'agents', agentId), fromAgentIdentityGuardrailsPatch(input))
    .then((d) => toAgent(d ?? {}))
}
