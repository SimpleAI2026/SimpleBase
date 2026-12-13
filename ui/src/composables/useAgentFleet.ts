// 文件说明：useAgentFleet.ts — 云助手集群门户（pages/AgentFleet.vue）的数据编排。
//
// 用法 / 调用架构：
//   门户同时要三块数据：窗口内的统计与消耗（GET /agents/insights）、
//   助手清单（GET /agents，用于状态与描述）、能力模块（GET /agents/modules）。
//   三者合并成一个「门户快照」，页面只做布局与筛选，不直接发请求。
//
// 主要符号：useAgentFleet
import { computed, onScopeDispose, ref, watch } from 'vue'
import { api } from '@/services/api'
import type { AgentIdentityMode, AgentInsights, AgentRunStats } from '@/services/types/agent'
import { useLoadState } from './useLoadState'
import { toAgentView, toRunView, type AgentView, type RunView } from '@/components/agent/agent-view'

/** 门户轮询间隔（活跃 run 与队列刷新）。 */
export const FLEET_POLL_MS = 10000

/** 空统计：接口还没返回时页面也能渲染骨架外的占位。 */
const EMPTY_STATS: AgentRunStats = {
  total: 0,
  running: 0,
  queued: 0,
  completed: 0,
  failed: 0,
  canceled: 0
}

/** 门户里的一条助手（insight 指标 + 助手元信息）。 */
export interface FleetAgentRow {
  agentId: string
  name: string
  module: string
  description: string
  identityMode: AgentIdentityMode
  framework: string
  enabled: boolean
  runs: number
  active: number
  promptTokens: number
  completionTokens: number
  cachedTokens: number
  totalTokens: number
  avgDurationMs: number
  /** token 占比（0~1）；无 token 时为 0。 */
  share: number
}

export interface UseAgentFleetOptions {
  projectId: () => string
}

/**
 * useAgentFleet：门户数据层。
 *
 * - insights（统计 / 消耗 / 队列）与助手清单分开取，再按 id 合并；
 * - period 切换重新拉取；后台按 FLEET_POLL_MS 只刷新 insights（队列与统计）。
 */
export function useAgentFleet(opts: UseAgentFleetOptions) {
  const period = ref('7d')
  const identityFilter = ref<'all' | AgentIdentityMode>('all')
  const viewMode = ref<'cards' | 'list'>('cards')
  const insights = ref<AgentInsights | null>(null)
  const agentList = ref<AgentView[]>([])
  const queue = ref<RunView[]>([])
  const state = useLoadState({ fallback: 'pages.agentFleet.loadFailed' })

  const stats = computed<AgentRunStats>(() => insights.value?.stats ?? EMPTY_STATS)
  const tokenTotal = computed(() => insights.value?.tokens ?? 0)
  const agentCount = computed(() => insights.value?.agentCount ?? agentList.value.length)
  const successRate = computed(() => insights.value?.successRate ?? 0)

  /** insight 行 + 助手元信息合并成门户卡片数据。 */
  const rows = computed<FleetAgentRow[]>(() => {
    const total = tokenTotal.value
    const meta = new Map(agentList.value.map((a) => [a.id, a]))
    const source = insights.value?.agents ?? []
    const list = source.length
      ? source
      : agentList.value.map((a) => ({
          agentId: a.id,
          name: a.name,
          module: a.module,
          identityMode: a.identityMode,
          framework: a.framework,
          runs: 0,
          active: 0,
          promptTokens: 0,
          completionTokens: 0,
          cachedTokens: 0,
          reasoningTokens: 0,
          totalTokens: 0,
          avgDurationMs: 0
        }))
    return list.map((row) => {
      const info = meta.get(row.agentId)
      const tokens = row.totalTokens ?? 0
      return {
        agentId: row.agentId,
        name: row.name || info?.name || row.agentId,
        module: row.module || info?.module || '',
        description: info?.description ?? '',
        identityMode: row.identityMode ?? info?.identityMode ?? 'delegated',
        framework: row.framework || info?.framework || '',
        enabled: info ? info.enabled : true,
        runs: row.runs ?? 0,
        active: row.active ?? 0,
        promptTokens: row.promptTokens ?? 0,
        completionTokens: row.completionTokens ?? 0,
        cachedTokens: row.cachedTokens ?? 0,
        totalTokens: tokens,
        avgDurationMs: row.avgDurationMs ?? 0,
        share: total > 0 ? tokens / total : 0
      }
    })
  })

  /** 身份模式筛选后的助手列表。 */
  const filteredRows = computed<FleetAgentRow[]>(() => {
    if (identityFilter.value === 'all') return rows.value
    return rows.value.filter((row) => row.identityMode === identityFilter.value)
  })

  async function fetchInsights(): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    const data = await api.agents.insights(projectId, period.value)
    insights.value = data
    queue.value = (data.queue ?? []).map(toRunView)
  }

  /** 首次加载：统计 + 助手清单一起取。 */
  async function load(): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    await state.run(async () => {
      const [, list] = await Promise.all([fetchInsights(), api.agents.list(projectId)])
      if (opts.projectId() !== projectId) return false
      agentList.value = list.map(toAgentView)
      return true
    })
  }

  /** 只刷新统计与队列（轮询用，不动助手清单）。 */
  async function refresh(): Promise<void> {
    try {
      await fetchInsights()
    } catch {
      // 轮询失败不打断页面：保留上一份快照。
    }
  }

  let timer: ReturnType<typeof setInterval> | null = null
  function startPolling(): void {
    stopPolling()
    timer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return
      void refresh()
    }, FLEET_POLL_MS)
  }
  function stopPolling(): void {
    if (timer) clearInterval(timer)
    timer = null
  }

  watch(period, () => {
    void load()
  })

  onScopeDispose(stopPolling)

  return {
    period,
    identityFilter,
    viewMode,
    insights,
    agents: agentList,
    queue,
    rows,
    filteredRows,
    stats,
    tokenTotal,
    agentCount,
    successRate,
    state,
    load,
    refresh,
    startPolling,
    stopPolling
  }
}
