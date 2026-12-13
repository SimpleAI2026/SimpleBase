<template>
  <!-- 门户指标区：4 个指标卡 + 运行状态分段条（图例 + 窗口脚注）。 -->
  <div class="flex flex-col gap-4">
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <Card size="sm" class="min-w-0">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentFleet.statAgents') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ agentCount }}</p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.readySummary', { ready: readyCount, disabled: disabledCount }) }}
          </p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.delegatedSummary', { count: delegatedCount }) }}
          </p>
        </CardContent>
      </Card>

      <Card size="sm" class="min-w-0">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentFleet.statActive') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ stats.running }}</p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.runningSummary', { running: stats.running, queued: stats.queued }) }}
          </p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.longestRun', { duration: formatDuration(maxDurationMs) }) }}
          </p>
        </CardContent>
      </Card>

      <Card size="sm" class="min-w-0">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentFleet.statSuccessRate') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ toPercent(successRate) }}</p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.successDetail', { completed: stats.completed, total: stats.total }) }}
          </p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.dailyRuns', { count: avgRunsPerDay }) }}
          </p>
        </CardContent>
      </Card>

      <Card size="sm" class="min-w-0">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentFleet.statTokens') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ formatTokenCount(tokenTotal) }}</p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.tokensCached', { n: formatTokenCount(cachedTokens) }) }}
          </p>
          <p class="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
            <span>{{ t('pages.agentFleet.tokensIn', { n: formatTokenCount(promptTokens) }) }}</span>
            <span>{{ t('pages.agentFleet.tokensOut', { n: formatTokenCount(completionTokens) }) }}</span>
          </p>
        </CardContent>
      </Card>
    </div>

    <!-- 运行状态分段条：完成 / 运行 / 排队 / 失败 / 取消。 -->
    <Card size="sm">
      <CardHeader class="pb-2">
        <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentRuns.columnStatus') }}</CardTitle>
      </CardHeader>
      <CardContent class="flex flex-col gap-3">
        <div class="flex h-2 w-full overflow-hidden rounded-full bg-muted" role="img" :aria-label="t('pages.agentRuns.columnStatus')">
          <span
            v-for="segment in segments"
            :key="segment.key"
            class="h-full"
            :class="segment.class"
            :style="{ width: segment.percent + '%' }"
          />
        </div>
        <ul class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <li v-for="segment in segments" :key="segment.key" class="flex items-center gap-1.5">
            <span class="size-2 rounded-full" :class="segment.class" aria-hidden="true" />
            <span>{{ segment.label }}</span>
            <span class="tabular-nums">{{ segment.count }}</span>
          </li>
        </ul>
        <p class="text-xs text-muted-foreground">{{ footnote }}</p>
      </CardContent>
    </Card>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentStatTiles：门户顶部指标区。
 *
 * 4 个指标卡（助手数 / 活跃 run / 完成率 / token）+ 运行状态分段条（图例 + 窗口脚注）。
 * 只做展示，不发请求；数据由 useAgentFleet 提供。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { AgentRunStats } from '@/services/types/agent'
import { formatDuration, formatTokenCount, toPercent } from '@/components/agent/agent-view'

const props = withDefaults(
  defineProps<{
    stats: AgentRunStats
    agentCount: number
    readyCount: number
    disabledCount: number
    delegatedCount: number
    successRate: number
    tokenTotal: number
    cachedTokens: number
    promptTokens: number
    completionTokens: number
    maxDurationMs: number
    avgRunsPerDay: number
    /** 统计窗口（7d / 30d / 90d）。 */
    period: string
  }>(),
  {
    agentCount: 0,
    readyCount: 0,
    disabledCount: 0,
    delegatedCount: 0,
    successRate: 0,
    tokenTotal: 0,
    cachedTokens: 0,
    promptTokens: 0,
    completionTokens: 0,
    maxDurationMs: 0,
    avgRunsPerDay: 0,
    period: '7d'
  }
)

const { t } = useI18n()

interface Segment {
  key: string
  label: string
  count: number
  percent: number
  class: string
}

const segments = computed<Segment[]>(() => {
  const total = Math.max(1, props.stats.total)
  const items: { key: string; label: string; count: number; class: string }[] = [
    { key: 'completed', label: t('pages.agentRuns.statusCompleted'), count: props.stats.completed, class: 'bg-success' },
    { key: 'running', label: t('pages.agentRuns.statusRunning'), count: props.stats.running, class: 'bg-primary' },
    { key: 'queued', label: t('pages.agentRuns.statusQueued'), count: props.stats.queued, class: 'bg-warning' },
    { key: 'failed', label: t('pages.agentRuns.statusFailed'), count: props.stats.failed, class: 'bg-destructive' },
    { key: 'canceled', label: t('pages.agentRuns.statusCanceled'), count: props.stats.canceled, class: 'bg-muted-foreground' }
  ]
  return items.map((item) => ({
    ...item,
    percent: Math.round((item.count / total) * 1000) / 10
  }))
})

/** 脚注：统计窗口（7 天 / 30 天 / 全部）。 */
const periodText = computed(() => {
  if (props.period === '30d') return t('pages.agentFleet.period30d')
  if (props.period === '90d') return t('pages.agentFleet.period90d')
  return t('pages.agentFleet.period7d')
})

const footnote = computed(() => `${t('pages.agentFleet.window')} · ${periodText.value}`)
</script>
