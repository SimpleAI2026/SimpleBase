// 文件说明：http-api/agent.ts — `httpApi` 的云助手（助手、会话、标签、轮次、审批、MCP）部分；只在这里出现对应的 URL 与 wire → UI 转换。
// 与 http-api.ts、其余域文件共同组成 `Api` 的唯一实现，不要在页面里直接 import 本文件。
import { http } from '@/services/http'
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
import { listOf, type WireRecord } from '@/services/wire'

/** 工具调用确认：会话内确认卡与审批队列共用同一个端点。 */
const confirmToolCall: Api['agentThreads']['confirm'] = (projectId, runId, callId, approve) =>
  http
    .post(projectPath(projectId, 'agent-runs', runId, 'confirmations', callId), { approve })
    .then(() => undefined)

export const agentApi = {
  agents: {
    modules: (projectId) =>
      http.get(projectPath(projectId, 'agents', 'modules')).then((r) => listOf<AgentModuleInfo>(r.data?.modules)),
    list: (projectId) =>
      http.get(projectPath(projectId, 'agents')).then((r) => listOf(r.data?.agents, toCloudAgent)),
    create: (projectId, body) =>
      http.post(projectPath(projectId, 'agents'), body).then((r) => toCloudAgent(r.data)),
    patch: (projectId, agentId, body) =>
      http
        .patch(projectPath(projectId, 'agents', agentId), body)
        .then((r) => toCloudAgent(r.data)),
    remove: (projectId, agentId) =>
      http.delete(projectPath(projectId, 'agents', agentId)).then(() => undefined),
    models: (projectId) =>
      http.get(projectPath(projectId, 'agents', 'models')).then((r) => ({
        default_model: String(r.data?.default_model || ''),
        models: listOf(r.data?.models).map((m: WireRecord) => ({
          provider: String(m?.provider || ''),
          name: String(m?.name || '')
        }))
      })),
    /** ACP 运行时：集群门户的窗口汇总（指标 + 按助手分布 + 实时队列）。 */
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
      http.get(projectPath(projectId, 'agent-workspace-capabilities')).then((r) => toAgentWorkspaceCapabilities(r.data)),
    list: (projectId, agentId = '') =>
      http.get(projectPath(projectId, 'agent-threads'), { params: agentId ? { agent_id: agentId } : {} }).then((r) => listOf(r.data?.threads, toAgentThread)),
    /** 分页（可按助手或标签过滤）。 */
    pageBy: (projectId, q = {}) => {
      const params: Record<string, unknown> = {}
      if (q.limit !== undefined) params.limit = q.limit
      if (q.cursor) params.cursor = q.cursor
      if (q.agentId) params.agent_id = q.agentId
      if (q.tagId) params.tag_id = q.tagId
      return http.get(projectPath(projectId, 'agent-threads'), { params }).then((r) => ({
        threads: listOf(r.data?.threads, toAgentThread),
        next_cursor: String(r.data?.next_cursor || '')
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
      return http.post(projectPath(projectId, 'agent-threads'), body).then((r) => toAgentThread(r.data))
    },
    /** 单个会话详情（深链补齐）。 */
    get: (projectId, threadId) =>
      http.get(projectPath(projectId, 'agent-threads', threadId)).then((r) => toAgentThread(r.data)),
    rename: (projectId, threadId, title) =>
      http.patch(projectPath(projectId, 'agent-threads', threadId), { title }).then((r) => toAgentThread(r.data)),
    remove: (projectId, threadId) =>
      http
        .delete(projectPath(projectId, 'agent-threads', threadId))
        .then(() => undefined),
    runs: (projectId, threadId, limit = 20) =>
      http.get(projectPath(projectId, 'agent-threads', threadId, 'runs'), { params: { limit } })
        .then((r) => listOf<AgentRun>(r.data?.runs)),
    turns: (projectId, threadId, limit = 20) =>
      http.get(projectPath(projectId, 'agent-threads', threadId, 'turns'), { params: { limit } })
        .then((r) => listOf(r.data?.turns, toAgentTurn)),
    messages: (projectId, threadId) =>
      http
        .get(projectPath(projectId, 'agent-threads', threadId, 'messages'))
        .then((r) => listOf(r.data?.messages, toAgentMessage)),
    streamRun: streamAgentRun,
    /** v3：Plan 协作轮次（多目标 @）。 */
    streamTurn: streamAgentTurn,
    attachTurn: attachAgentTurn,
    attachRun: attachAgentRun,
    cancel: (projectId, runId) =>
      http
        .post(projectPath(projectId, 'agent-runs', runId, 'cancel'))
        .then((r) => r.data as AgentRun),
    active: (projectId) =>
      http
        .get(projectPath(projectId, 'agent-runs', 'active'))
        .then((r) => listOf<ActiveAgentRun>(r.data?.runs)),
    confirm: confirmToolCall
  },

  /** 工作台标签 CRUD。 */
  agentTags: {
    list: (projectId) =>
      http.get(projectPath(projectId, 'agent-tags')).then((r) => listOf(r.data?.tags, toAgentTag)),
    create: (projectId, input) =>
      http.post(projectPath(projectId, 'agent-tags'), fromAgentTagInput(input)).then((r) => toAgentTag(r.data)),
    patch: (projectId, tagId, input) =>
      http
        .patch(projectPath(projectId, 'agent-tags', tagId), fromAgentTagInput(input))
        .then((r) => toAgentTag(r.data)),
    remove: (projectId, tagId) =>
      http.delete(projectPath(projectId, 'agent-tags', tagId)).then(() => undefined),
    /** v2：加入已有成员，或「新建助手并加入」（二者互斥，newAgent 优先）。 */
    addMembers: (projectId, tagId, body) =>
      http.post(projectPath(projectId, 'agent-tags', tagId, 'members'), body)
        .then((r) => toAgentTag(r.data))
  },

  /** v2：协作轮次与人工待办。 */
  agentTurns: {
    get: (projectId, turnId) =>
      http.get(projectPath(projectId, 'agent-turns', turnId)).then((r) => toAgentTurn(r.data)),
    /** 取消整轮 / 重试单个任务 / 恢复。 */
    act: (projectId, turnId, body) =>
      http.post(projectPath(projectId, 'agent-turns', turnId, 'actions'), body)
        .then((r) => toAgentTurn(r.data)),
    /** 人工回复（continue / unable）；与工具审批严格分离。 */
    reply: (projectId, taskId, body) =>
      http.post(projectPath(projectId, 'agent-tasks', taskId, 'replies'), body)
        .then((r) => toAgentTurn(r.data)),
    confirmPlan: (projectId, turnId, body) =>
      http.post(projectPath(projectId, 'agent-turns', turnId, 'plan-confirmations'), {
        approve: body.approve,
        edits: body.edits ?? [],
        ...(body.expectedVersion !== undefined ? { expected_version: body.expectedVersion } : {})
      }).then((r) => toAgentTurn(r.data)),
    /** 待办列表与角标；assignee='me' 表示当前登录用户。 */
    humanTasks: (projectId, assignee = 'me', status = 'pending') =>
      http.get(projectPath(projectId, 'agent-human-tasks'), { params: { assignee, status } })
        .then((r) => ({
          tasks: listOf(r.data?.tasks, toAgentHumanTask),
          pending: Number(r.data?.pending || 0)
        }))
  },

  agentApprovals: {
    list: (projectId, status = '', limit = 50) =>
      http
        .get(projectPath(projectId, 'agent-approvals'), {
          params: { ...(status ? { status } : {}), limit }
        })
        .then((r) => ({
          approvals: listOf(r.data?.approvals, toAgentApproval),
          pending: Number(r.data?.pending || 0)
        })),
    resolve: confirmToolCall
  },

  mcpServers: {
    list: (projectId) =>
      http.get(projectPath(projectId, 'mcp', 'servers')).then((r) => {
        const servers = listOf(r.data?.servers)
        const builtin = listOf(r.data?.builtin)
        return { servers: servers.map(toMcpServer), builtin: builtin.map(toMcpBuiltinServer) }
      }),
    create: (projectId, body) =>
      http.post(projectPath(projectId, 'mcp', 'servers'), body).then((r) => toMcpServer(r.data)),
    update: (projectId, serverId, body) =>
      http
        .patch(projectPath(projectId, 'mcp', 'servers', serverId), body)
        .then((r) => toMcpServer(r.data)),
    remove: (projectId, serverId) =>
      http.delete(projectPath(projectId, 'mcp', 'servers', serverId)).then(() => undefined),
    test: (projectId, serverId) =>
      http
        .post(projectPath(projectId, 'mcp', 'servers', serverId, 'test'))
        .then((r) => toMcpTestResult(r.data)),
    setBuiltinEnabled: (projectId, name, enabled) =>
      http
        .put(projectPath(projectId, 'mcp', 'builtin', name, 'state'), { enabled })
        .then(() => undefined),
    testBuiltin: (projectId, name) =>
      http
        .post(projectPath(projectId, 'mcp', 'builtin', name, 'test'))
        .then((r) => toMcpTestResult(r.data))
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
  return http
    .get(projectPath(pid, 'agents', 'insights'), { params: period ? { period } : {} })
    .then((r) => toAgentInsights(r.data))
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
  return http.get(projectPath(pid, 'agent-runs'), { params: query }).then((r) => toAgentRunPage(r.data))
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
  return http
    .get(projectPath(pid, 'agents', agentId, 'runs'), { params: query })
    .then((r) => toAgentRunPage(r.data))
}

/** 单助手概览（GET /agents/:agentID/overview）：指标 / 耗时直方图 / 来源占比 / 模型用量。 */
export async function fetchAgentOverview(agentId: string, period?: string, projectId?: string): Promise<AgentOverview> {
  const pid = await resolveProjectId(projectId)
  return http
    .get(projectPath(pid, 'agents', agentId, 'overview'), { params: period ? { period } : {} })
    .then((r) => toAgentOverview(r.data))
}

/** 单 run 详情（GET /agent-runs/:runID）：run 行 + 所属会话。 */
export async function fetchAgentRun(runId: string, projectId?: string): Promise<AgentRunDetail> {
  const pid = await resolveProjectId(projectId)
  return http.get(projectPath(pid, 'agent-runs', runId)).then((r) => toAgentRunDetail(r.data))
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
  return http
    .post(projectPath(pid, 'agents', agentId, 'runs'), { content: body.content, stream: body.stream })
    .then((r) => {
      const data = (r.data || {}) as WireRecord
      const rawRun = data.run && typeof data.run === 'object' ? (data.run as WireRecord) : {}
      const rawMessage = data.message && typeof data.message === 'object' ? (data.message as WireRecord) : undefined
      const message = rawMessage ? toAgentMessage(rawMessage) : undefined
      return {
        run: toRun(rawRun),
        message: message && message.id ? message : undefined,
        agentId: String(data.agent_id ?? '')
      }
    })
}

/** 更新身份模式与护栏（PATCH /agents/:agentID）；只提交显式给出的字段。 */
export async function updateAgentIdentityAndGuardrails(
  agentId: string,
  patch: AgentIdentityGuardrailsPatch,
  projectId?: string
): Promise<Agent> {
  const pid = await resolveProjectId(projectId)
  return http
    .patch(projectPath(pid, 'agents', agentId), fromAgentIdentityGuardrailsPatch(patch))
    .then((r) => toAgent(r.data))
}
