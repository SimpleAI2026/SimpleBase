<template>
  <!-- 助手页顶部指标区：4 个指标卡。 -->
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
          <p v-if="avgRunsPerDay !== null" class="text-xs text-muted-foreground">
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
        </CardContent>
      </Card>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentStatTiles：助手页顶部指标区。
 *
 * 4 个指标卡（助手数 / 活跃 run / 完成率 / token）。只做展示，不发请求；数据由 useAgentFleet 提供。
 */
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { AgentRunStats } from '@/services/types/agent'
import { formatTokenCount, toPercent } from '@/components/agent/agent-view'

withDefaults(
  defineProps<{
    stats: AgentRunStats
    agentCount: number
    readyCount: number
    disabledCount: number
    delegatedCount: number
    successRate: number
    tokenTotal: number
    /** 日均运行次数；全部窗口下为 null（不显示会误导的折算）。 */
    avgRunsPerDay: number | null
  }>(),
  {
    agentCount: 0,
    readyCount: 0,
    disabledCount: 0,
    delegatedCount: 0,
    successRate: 0,
    tokenTotal: 0,
    avgRunsPerDay: 0
  }
)

const { t } = useI18n()
</script>
