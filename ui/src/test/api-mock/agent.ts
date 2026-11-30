// api-mock/agent.ts — Agent 域 mock，命名空间与 http-api/agent.ts 对应。从 api-mock.ts 拆出（T-01）。
import { vi } from 'vitest'
import type { AgentTurn } from '@/services/types'

/** sampleTurn 是协作轮次的空快照（mock 默认值）。 */
function sampleTurn(): AgentTurn {
  return {
    id: 'turn-1',
    threadId: 'th-1',
    status: 'completed',
    version: 1,
    createdAt: 't',
    updatedAt: 't',
    tasks: [],
    lastEventSeq: 0
  }
}


export const agentApi = {
  agents: {
    modules: vi.fn(),
    models: vi.fn(),
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    patch: vi.fn(),
    remove: vi.fn()
  },
  agentThreads: {
    capabilities: vi.fn(),
    list: vi.fn(),
    pageBy: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    rename: vi.fn(),
    remove: vi.fn(),
    runs: vi.fn(),
    turns: vi.fn(),
    messages: vi.fn(),
    streamRun: vi.fn(),
    attachRun: vi.fn(),
    streamTurn: vi.fn(),
    attachTurn: vi.fn(),
    cancel: vi.fn(),
    active: vi.fn(),
    confirm: vi.fn()
  },
  /** 工作台标签（群）CRUD。 */
  agentTags: {
    list: vi.fn(),
    create: vi.fn(),
    patch: vi.fn(),
    remove: vi.fn(),
    get: vi.fn(),
    addMembers: vi.fn()
  },
  /** v2：协作轮次与人工待办。 */
  agentTurns: {
    get: vi.fn(),
    act: vi.fn(),
    reply: vi.fn(),
    confirmPlan: vi.fn(),
    humanTasks: vi.fn()
  },
  agentApprovals: {
    list: vi.fn(),
    resolve: vi.fn()
  },
  mcpServers: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    test: vi.fn(),
    setBuiltinEnabled: vi.fn(),
    testBuiltin: vi.fn()
  },
}

/** Agent 域默认值（与拆分前逐字一致）。 */
export function applyAgentDefaults() {
  // planv6.8 §13：工作台能力（SSE v3）。页面 bootstrap 对它同步调 .then，未给默认值会让整条加载链中断。
  // 续接：协作会话先查最近轮次（useThreadNavigation.resumeActiveRun），固定助手会话查最近 run。
  agentApi.agentThreads.turns.mockResolvedValue([])
  agentApi.agentThreads.capabilities.mockResolvedValue({
    protocol_version: 3,
    collaboration: true,
    max_tasks: 8,
    max_depth: 4,
    max_instruction: 2000,
    confirm_policy: ['auto', 'always', 'never'],
    thread_kinds: ['chat']
  })
  agentApi.agents.modules.mockResolvedValue([
    {
      id: 'database',
      name: 'Database',
      description: 'db helper',
      default_tools: ['list_databases'],
      team_supported: false
    },
    {
      id: 's3',
      name: 'S3',
      description: 'objects',
      default_tools: ['list_objects'],
      team_supported: false
    }
  ])
  agentApi.agents.models.mockResolvedValue({ default_model: '', models: [] })
  agentApi.agents.list.mockResolvedValue([])
  agentApi.agents.create.mockResolvedValue({
    id: 'ag-1',
    name: 'Database',
    module: 'database',
    description: '',
    system_prompt: '',
    tool_ids: ['list_databases'],
    team_enabled: false,
    created_at: 't',
    updated_at: 't'
  })
  agentApi.agents.patch.mockResolvedValue({})
  agentApi.agents.remove.mockResolvedValue(undefined)
  agentApi.agentTags.list.mockResolvedValue([{
    id: 'general', builtinKey: 'general', name: '通用', agentIds: [], prompts: [],
    unavailableAgentIds: [], routingPrompt: '', threadKinds: ['chat', 'alert', 'statistics', 'scheduled'], version: 0
  }])
  agentApi.agentThreads.list.mockResolvedValue([])
  agentApi.agentThreads.rename.mockResolvedValue({ id: 'th-1', title: '已重命名', created_at: 't', updated_at: 't' })
  agentApi.agentThreads.runs.mockResolvedValue([])
  agentApi.agentThreads.create.mockResolvedValue({ id: 'th-1', title: '云助手', created_at: 't', updated_at: 't' })
  agentApi.agentThreads.messages.mockResolvedValue([])
  agentApi.agentThreads.streamRun.mockReturnValue({ close: vi.fn() })
  agentApi.agentThreads.streamTurn.mockReturnValue({ close: vi.fn() })
  agentApi.agentThreads.attachRun.mockReturnValue({ close: vi.fn() })
  agentApi.agentThreads.active.mockResolvedValue([])
  agentApi.agentThreads.cancel.mockResolvedValue({ id: 'run-1', thread_id: 'th-1', agent_id: 'ag-1', status: 'canceled' })
  agentApi.agentThreads.confirm.mockResolvedValue(undefined)
  agentApi.agentTurns.get.mockResolvedValue(sampleTurn())
  agentApi.agentTurns.act.mockResolvedValue(sampleTurn())
  agentApi.agentTurns.reply.mockResolvedValue(sampleTurn())
  agentApi.agentTurns.humanTasks.mockResolvedValue({ tasks: [], pending: 0 })
  agentApi.agentApprovals.list.mockResolvedValue({ approvals: [], pending: 0 })
  agentApi.agentApprovals.resolve.mockResolvedValue(undefined)
  agentApi.mcpServers.list.mockResolvedValue({ servers: [], builtin: [] })
  agentApi.mcpServers.setBuiltinEnabled.mockResolvedValue(undefined)
  agentApi.mcpServers.testBuiltin.mockResolvedValue({ ok: true, tools: ['sql_query'] })
  agentApi.mcpServers.create.mockResolvedValue({
    id: 'mcp-1',
    name: 'github',
    transport: 'http',
    url: 'https://example.com/mcp',
    timeout_s: 60,
    enabled: true,
    tools_policy: {},
    header_names: [],
    has_credential: false,
    created_at: 't',
    updated_at: 't'
  })
  agentApi.mcpServers.update.mockResolvedValue({
    id: 'mcp-1',
    name: 'github',
    transport: 'http',
    url: 'https://example.com/mcp',
    timeout_s: 60,
    enabled: false,
    tools_policy: {},
    header_names: [],
    has_credential: false,
    created_at: 't',
    updated_at: 't'
  })
  agentApi.mcpServers.remove.mockResolvedValue(undefined)
  agentApi.mcpServers.test.mockResolvedValue({ ok: true, tools: ['read'] })
}
