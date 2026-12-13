// 文件说明：useAgentDetail.ts — 单助手详情（pages/AgentDetail.vue）的数据编排。
//
// 用法 / 调用架构：
//   详情页四个页签共用一个助手快照：概览（GET /agents/:id/overview）与
//   运行记录（GET /agents/:id/runs）分页加载，护栏保存走
//   PATCH（updateAgentIdentityAndGuardrails），运行能力来自
//   agent-workspace-capabilities（acpReady / protocolVersion）。
//
// 主要符号：useAgentDetail
import { computed, ref } from 'vue'
import { api } from '@/services/api'
import type { Agent, AgentGuardrails, AgentIdentityMode, AgentOverview, RunListItem } from '@/services/types/agent'
import { useLoadState } from './useLoadState'
import { capabilityFlags, toRunView, type CapabilityFlags, type RunView } from '@/components/agent/agent-view'

export interface UseAgentDetailOptions {
  projectId: () => string
  agentId: () => string
}

/**
 * useAgentDetail：详情页数据层。
 *
 * - overview 提供指标卡 / 耗时直方图 / 来源占比；
 * - 运行记录独立分页（状态可筛）；
 * - capabilities 只读，用来判断「引擎不可用」与「前后端版本不匹配」。
 */
export function useAgentDetail(opts: UseAgentDetailOptions) {
  const period = ref('7d')
  const agent = ref<Agent | null>(null)
  const overview = ref<AgentOverview | null>(null)
  const runs = ref<RunListItem[]>([])
  const runViews = computed<RunView[]>(() => runs.value.map(toRunView))
  const runsTotal = ref(0)
  const runsPage = ref(1)
  const runsPageSize = 10
  const runsStatus = ref('')
  const capabilities = ref<CapabilityFlags | null>(null)
  const saving = ref(false)
  const overviewState = useLoadState({ fallback: 'pages.agentDetail.loadFailed' })
  const runsState = useLoadState({ fallback: 'pages.agentDetail.loadRunsFailed' })

  /** 前后端协议版本必须一致（当前 SSE v4）。 */
  const versionMismatch = computed(() => {
    const caps = capabilities.value
    if (!caps || caps.protocolVersion <= 0) return false
    return caps.protocolVersion !== 4
  })

  /** 引擎不可用（ACP 探活失败）。 */
  const engineUnavailable = computed(() => {
    const caps = capabilities.value
    if (!caps) return false
    return caps.acpReady === false
  })

  const modelConfigured = computed(() => capabilities.value?.llmConfigured !== false)

  async function loadCapabilities(): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    try {
      const caps = await api.agentThreads.capabilities(projectId)
      capabilities.value = capabilityFlags(caps)
    } catch {
      // 能力接口失败：按「引擎不可用」处理（fail-closed）。
      capabilities.value = {
        protocolVersion: 0,
        acpReady: false,
        llmConfigured: false,
        runtime: ''
      }
    }
  }

  async function loadOverview(): Promise<void> {
    const agentId = opts.agentId()
    if (!agentId) return
    await overviewState.run(async () => {
      const data = await api.agents.overview(opts.projectId(), agentId, period.value)
      overview.value = data
      agent.value = data.agent
      return true
    })
  }

  async function loadRuns(): Promise<void> {
    const agentId = opts.agentId()
    if (!agentId) return
    await runsState.run(async () => {
      const data = await api.agents.runsForAgent(opts.projectId(), agentId, {
        status: runsStatus.value || undefined,
        limit: runsPageSize,
        offset: (runsPage.value - 1) * runsPageSize
      })
      runs.value = data.runs ?? []
      runsTotal.value = data.total ?? runs.value.length
      return true
    })
  }

  /** 保存身份模式与护栏阈值。 */
  async function saveIdentityAndGuardrails(patch: {
    identityMode?: AgentIdentityMode
    guardrails?: Partial<AgentGuardrails>
  }): Promise<boolean> {
    const agentId = opts.agentId()
    if (!agentId) return false
    saving.value = true
    try {
      agent.value = await api.agents.updateIdentityAndGuardrails(opts.projectId(), agentId, patch)
      await loadOverview()
      return true
    } finally {
      saving.value = false
    }
  }

  async function loadAll(): Promise<void> {
    await Promise.all([loadCapabilities(), loadOverview(), loadRuns()])
  }

  return {
    period,
    agent,
    overview,
    runs,
    runViews,
    runsTotal,
    runsPage,
    runsPageSize,
    runsStatus,
    capabilities,
    saving,
    overviewState,
    runsState,
    versionMismatch,
    engineUnavailable,
    modelConfigured,
    loadCapabilities,
    loadOverview,
    loadRuns,
    loadAll,
    saveIdentityAndGuardrails
  }
}
