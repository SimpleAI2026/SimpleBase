<template>
  <!-- 概览页签：指标卡 + 耗时直方图 + 来源占比 + 指令与能力快照 + 最近运行。 -->
  <div class="flex flex-col gap-6">
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <Card size="sm">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentDetail.totalRuns') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ overview?.runs ?? 0 }}</p>
          <p class="text-xs text-muted-foreground">{{ statusSummary }}</p>
        </CardContent>
      </Card>
      <Card size="sm">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentDetail.successRate') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ toPercent(successRate) }}</p>
          <p class="text-xs text-muted-foreground">
            {{ t('pages.agentFleet.successDetail', { completed: overview?.stats.completed ?? 0, total: overview?.stats.total ?? 0 }) }}
          </p>
        </CardContent>
      </Card>
      <Card size="sm">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentDetail.avgDuration') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ formatDuration(overview?.avgDurationMs ?? 0) }}</p>
        </CardContent>
      </Card>
      <Card size="sm">
        <CardHeader class="pb-2">
          <CardTitle class="text-xs font-medium text-muted-foreground">{{ t('pages.agentDetail.tokens') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-1">
          <p class="text-2xl font-semibold tabular-nums">{{ formatTokenCount(overview?.tokens ?? 0) }}</p>
          <p class="text-xs text-muted-foreground">{{ t('pages.agentFleet.cacheHit', { rate: cacheHit }) }}</p>
        </CardContent>
      </Card>
    </div>

    <div class="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <Card size="sm">
        <CardHeader class="border-b">
          <CardTitle class="text-sm">{{ t('pages.agentDetail.durationHistogram') }}</CardTitle>
        </CardHeader>
        <CardContent class="pt-4">
          <AgentDurationHistogram :buckets="overview?.durations ?? []" />
        </CardContent>
      </Card>

      <Card size="sm">
        <CardHeader class="border-b">
          <CardTitle class="text-sm">{{ t('pages.agentDetail.sourceShare') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-3 pt-4">
          <p v-if="!sources.length" class="text-sm text-muted-foreground">{{ t('pages.agentRuns.empty') }}</p>
          <div v-for="source in sources" :key="source.source" class="flex flex-col gap-1">
            <div class="flex items-center justify-between gap-2 text-xs">
              <span>{{ sourceLabel(source.source) }}</span>
              <span class="tabular-nums text-muted-foreground">{{ source.count }}</span>
            </div>
            <div class="flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <span class="h-full bg-primary" :style="{ width: sourcePercent(source.count) + '%' }" />
            </div>
          </div>
        </CardContent>
      </Card>
    </div>

    <div class="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
      <!-- 指令与能力快照（只读）。 -->
      <Card size="sm">
        <CardHeader class="border-b">
          <CardTitle class="text-sm">{{ t('pages.agentDetail.snapshotTitle') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-3 pt-4">
          <p class="text-sm text-muted-foreground">{{ agent?.description || t('pages.agentDetail.noDescription') }}</p>
          <dl class="grid grid-cols-1 gap-2 text-xs sm:grid-cols-2">
            <div class="flex flex-col gap-0.5">
              <dt class="text-muted-foreground">{{ t('pages.agentDetail.identityLabel') }}</dt>
              <dd>{{ identityLabel }}</dd>
            </div>
            <div class="flex flex-col gap-0.5">
              <dt class="text-muted-foreground">{{ t('pages.agentDetail.frameworkLabel') }}</dt>
              <dd class="sb-mono">{{ agent?.framework || '-' }}</dd>
            </div>
            <div class="flex flex-col gap-0.5">
              <dt class="text-muted-foreground">{{ t('pages.agentDetail.guardrailsLabel') }}</dt>
              <dd>
                {{ t('pages.agentDetail.guardrailsSummary', { warn: guardrails.repeatWarn, pause: guardrails.repeatPause, concurrency: guardrails.maxConcurrency }) }}
              </dd>
            </div>
            <div class="flex flex-col gap-0.5">
              <dt class="text-muted-foreground">{{ t('pages.agentDetail.modelLabel') }}</dt>
              <dd class="sb-mono">{{ modelName || '-' }}</dd>
            </div>
          </dl>
        </CardContent>
      </Card>

      <!-- 最近运行。 -->
      <Card size="sm">
        <CardHeader class="border-b">
          <CardTitle class="text-sm">{{ t('pages.agentDetail.recentRuns') }}</CardTitle>
        </CardHeader>
        <CardContent class="flex flex-col gap-2 pt-4">
          <p v-if="!recentRuns.length" class="text-sm text-muted-foreground">{{ t('pages.agentDetail.noRuns') }}</p>
          <ul v-else class="flex flex-col gap-2">
            <li v-for="run in recentRuns" :key="run.id" class="flex items-center justify-between gap-2 text-xs">
              <span class="flex min-w-0 items-center gap-2">
                <span class="size-2 shrink-0 rounded-full" :class="run.status === 'failed' ? 'bg-destructive' : 'bg-success'" aria-hidden="true" />
                <span class="min-w-0 truncate">{{ run.title || run.id }}</span>
              </span>
              <span class="shrink-0 tabular-nums text-muted-foreground">{{ formatDuration(run.durationMs) }}</span>
            </li>
          </ul>
        </CardContent>
      </Card>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentOverviewTab：单助手概览。
 *
 * 指标来自 GET /agents/:id/overview（统计、耗时分布、来源占比、模型用量），
 * 助手元信息（身份 / 框架 / 护栏）由 overview.agent 归一化得到。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import AgentDurationHistogram from '@/components/agent/detail/AgentDurationHistogram.vue'
import { formatDuration, formatTokenCount, toAgentView, toPercent, type RunView } from '@/components/agent/agent-view'
import type { AgentOverview } from '@/services/types/agent'

const props = defineProps<{
  overview: AgentOverview | null
  /** 最近运行（来自运行记录列表，取前几条）。 */
  recent: RunView[]
}>()

const { t } = useI18n()

const agent = computed(() => toAgentView(props.overview?.agent))
const guardrails = computed(() => agent.value.guardrails)

const successRate = computed(() => {
  const stats = props.overview?.stats
  if (!stats || !stats.total) return 0
  return stats.completed / stats.total
})

/** 缓存命中率：缓存 token 占总 token 的比例。 */
const cacheHit = computed(() => {
  const models = props.overview?.models ?? []
  let total = 0
  let cached = 0
  for (const model of models) {
    total += model.promptTokens + model.completionTokens
    cached += model.cachedTokens
  }
  if (!total) return '0%'
  return `${Math.round((cached / total) * 100)}%`
})

const statusSummary = computed(() => {
  const stats = props.overview?.stats
  if (!stats) return ''
  return `${t('pages.agentFleet.runningSummary', { running: stats.running, queued: stats.queued })} · ${t('pages.agentRuns.statusFailed')} ${stats.failed}`
})

const sources = computed(() => props.overview?.sources ?? [])
const sourceTotal = computed(() => sources.value.reduce((sum, item) => sum + (item.count ?? 0), 0))

const recentRuns = computed(() => props.recent.slice(0, 5))

const modelName = computed(() => props.overview?.models?.[0]?.model ?? '')

function sourcePercent(count: number): number {
  if (sourceTotal.value <= 0) return 0
  return Math.round((count / sourceTotal.value) * 1000) / 10
}

function sourceLabel(source: string): string {
  if (source === 'cron') return t('pages.agentRuns.sourceCron')
  if (source === 'trigger') return t('pages.agentRuns.sourceTrigger')
  if (source === 'collab') return t('pages.agentRuns.sourceCollab')
  return t('pages.agentRuns.sourceManual')
}
</script>
