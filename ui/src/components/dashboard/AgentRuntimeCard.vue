<template>
  <!-- Agent 运行监控：跨助手的运行状态分布 + 消耗分布。 -->
  <Card data-agent-runtime-card>
    <CardHeader class="border-b">
      <CardTitle>{{ t('pages.dashboard.agentRuntimeTitle') }}</CardTitle>
      <CardDescription>{{ t('pages.dashboard.agentRuntimeDesc') }}</CardDescription>
      <CardAction class="flex items-center gap-2">
        <SelectField v-model="period" class="w-32" size="sm" :aria-label="t('pages.agentFleet.periodLabel')" :options="periodOptions" />
        <SbRefreshButton :pending="state.pending.value" @click="load" />
      </CardAction>
    </CardHeader>
    <CardContent class="pt-6">
      <SbAsyncRegion block="cards" :state="state" @retry="load">
        <SbEmptyState
          v-if="stats.total === 0"
          :title="t('pages.dashboard.agentRuntimeEmptyTitle')"
          :description="t('pages.dashboard.agentRuntimeEmptyDesc')"
        />
        <div v-else class="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
          <div class="flex flex-col gap-3">
            <h3 class="text-sm font-medium">{{ t('pages.agentRuns.columnStatus') }}</h3>
            <AgentRunStatusBar :stats="stats" :period="period" />
          </div>
          <AgentsSpendCard :rows="spendRows" :price-per-million="null" />
        </div>
      </SbAsyncRegion>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
/**
 * AgentRuntimeCard：监控大盘的「Agent 运行监控」大卡片。
 *
 * 展示运行状态分布（AgentRunStatusBar）与消耗分布（AgentsSpendCard）。
 * 数据取自 GET /agents/insights，只在挂载 / 切换窗口 / 项目变化 / 手动刷新时请求。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import SelectField from '@/components/SelectField.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbEmptyState from '@/components/SbEmptyState.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import AgentRunStatusBar from '@/components/agent/fleet/AgentRunStatusBar.vue'
import AgentsSpendCard, { type SpendAgentRow } from '@/components/agent/fleet/AgentsSpendCard.vue'
import { useLoadState } from '@/composables/useLoadState'
import { api } from '@/services/api'
import type { AgentInsights, AgentRunStats } from '@/services/types/agent'
import { i18n, type LocaleCode } from '@/locales'
import { agentDisplayName } from '@/utils/agent-names'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()

const EMPTY_STATS: AgentRunStats = { total: 0, running: 0, queued: 0, completed: 0, failed: 0, canceled: 0 }

const period = ref('7d')
const periodOptions = computed(() => [
  { value: '7d', label: t('pages.agentFleet.period7d') },
  { value: '30d', label: t('pages.agentFleet.period30d') },
  { value: 'all', label: t('pages.agentFleet.periodAll') }
])
const insights = ref<AgentInsights | null>(null)
const state = useLoadState({ fallback: 'pages.dashboard.agentRuntimeLoadFailed' })

const stats = computed<AgentRunStats>(() => insights.value?.stats ?? EMPTY_STATS)

/** 消耗分布：按 token 降序取前 6 个助手，占比相对窗口内 token 合计。 */
const spendRows = computed<SpendAgentRow[]>(() => {
  const total = insights.value?.tokens ?? 0
  const locale = i18n.global.locale.value as LocaleCode
  return [...(insights.value?.agents ?? [])]
    .sort((a, b) => b.totalTokens - a.totalTokens)
    .slice(0, 6)
    .map((row) => ({
      agentId: row.agentId,
      name: agentDisplayName({ name: row.name, module: row.module }, locale) || row.agentId,
      totalTokens: row.totalTokens,
      share: total > 0 ? row.totalTokens / total : 0
    }))
})

async function load(): Promise<void> {
  const projectId = props.projectId
  if (!projectId) return
  await state.run(async () => {
    const data = await api.agents.insights(projectId, period.value)
    if (props.projectId !== projectId) return false
    insights.value = data
    return true
  })
}

watch(() => [props.projectId, period.value], () => void load(), { immediate: true })
</script>
