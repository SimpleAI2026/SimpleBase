// 文件说明：useAgentFleet.ts — 云助手页（pages/AgentFleet.vue）的数据编排。
//
// 用法 / 调用架构：
//   顶部 4 指标卡读取窗口聚合（GET /agents/insights），助手卡片 / 列表直接读取
//   助手清单（GET /agents）并经通用映射表本地化显示名称，不再按助手合并占比、活跃、运行数。
//
// 主要符号：useAgentFleet / FleetAgentRow
import { computed, ref, watch } from 'vue'
import { api } from '@/services/api'
import type { AgentIdentityMode, AgentInsights, AgentRunStats } from '@/services/types/agent'
import { useLoadState } from './useLoadState'
import { toAgentView, type AgentView } from '@/components/agent/agent-view'
import { i18n, type LocaleCode } from '@/locales'
import { agentDisplayName } from '@/utils/agent-names'

/** 空统计：接口还没返回时页面也能渲染骨架外的占位。 */
const EMPTY_STATS: AgentRunStats = {
  total: 0,
  running: 0,
  queued: 0,
  completed: 0,
  failed: 0,
  canceled: 0
}

/** 助手卡片 / 列表的一条展示模型（精简后只保留标签、描述与可用状态）。 */
export interface FleetAgentRow {
  agentId: string
  name: string
  module: string
  builtinKey: string
  description: string
  identityMode: AgentIdentityMode
  framework: string
  enabled: boolean
}

export interface UseAgentFleetOptions {
  projectId: () => string
}

/**
 * useAgentFleet：助手页数据层。
 *
 * - insights 只提供顶部统计卡聚合指标（stats / tokens / agentCount / successRate）；
 * - rows 直接来自助手清单，并按通用名称映射表本地化；
 * - 切项目或切窗口时通过序号丢弃迟到响应。
 */
export function useAgentFleet(opts: UseAgentFleetOptions) {
  const period = ref('7d')
  const identityFilter = ref<'all' | AgentIdentityMode>('all')
  const viewMode = ref<'cards' | 'list'>('cards')
  const insights = ref<AgentInsights | null>(null)
  const agentList = ref<AgentView[]>([])
  const builtinKeyById = ref<Record<string, string>>({})
  const state = useLoadState({ fallback: 'pages.agentFleet.loadFailed' })
  let insightsSeq = 0

  const stats = computed<AgentRunStats>(() => insights.value?.stats ?? EMPTY_STATS)
  const tokenTotal = computed(() => insights.value?.tokens ?? 0)
  const agentCount = computed(() => insights.value?.agentCount ?? agentList.value.length)
  const successRate = computed(() => insights.value?.successRate ?? 0)

  /** 助手卡片 / 列表行：名称统一经过映射表本地化，与协作群保持一致。 */
  const rows = computed<FleetAgentRow[]>(() => {
    const locale = i18n.global.locale.value as LocaleCode
    const keys = builtinKeyById.value
    return agentList.value.map((a) => {
      const builtinKey = keys[a.id] ?? ''
      return {
        agentId: a.id,
        name: agentDisplayName({ name: a.name, builtin_key: builtinKey, module: a.module }, locale) || a.id,
        module: a.module,
        builtinKey,
        description: a.description,
        identityMode: a.identityMode,
        framework: a.framework,
        enabled: a.enabled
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
    const requestedPeriod = period.value
    const seq = ++insightsSeq
    const data = await api.agents.insights(projectId, requestedPeriod)
    // 项目或窗口已经切走：旧响应不能覆盖当前快照。
    if (seq !== insightsSeq || opts.projectId() !== projectId || period.value !== requestedPeriod) return
    insights.value = data
  }

  /** 加载窗口统计与助手清单。 */
  async function load(): Promise<void> {
    const projectId = opts.projectId()
    if (!projectId) return
    await state.run(async () => {
      const [, list] = await Promise.all([fetchInsights(), api.agents.list(projectId)])
      if (opts.projectId() !== projectId) return false
      const keys: Record<string, string> = {}
      for (const item of list) {
        if (item.builtin_key) keys[item.id] = item.builtin_key
      }
      builtinKeyById.value = keys
      agentList.value = list.map(toAgentView)
      return agentList.value.length > 0
    })
  }

  watch(period, () => {
    void load()
  })

  return {
    period,
    identityFilter,
    viewMode,
    insights,
    agents: agentList,
    rows,
    filteredRows,
    stats,
    tokenTotal,
    agentCount,
    successRate,
    state,
    load
  }
}
