<template>
  <!-- 运行状态分段条：完成 / 运行 / 排队 / 失败 / 取消 + 图例 + 窗口脚注。 -->
  <div class="flex flex-col gap-3" data-agent-run-status-bar>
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
  </div>
</template>

<script setup lang="ts">
/**
 * AgentRunStatusBar：运行状态分段条（纯展示）。
 *
 * 监控大盘的「Agent 运行监控」卡使用；口径与集群页原有状态条一致
 * （同一份 AgentRunStats、同一统计窗口）。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AgentRunStats } from '@/services/types/agent'

const props = withDefaults(defineProps<{ stats: AgentRunStats; period?: string }>(), { period: '7d' })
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
  return items.map((item) => ({ ...item, percent: Math.round((item.count / total) * 1000) / 10 }))
})

const periodText = computed(() => {
  if (props.period === '30d') return t('pages.agentFleet.period30d')
  if (props.period === 'all') return t('pages.agentFleet.periodAll')
  return t('pages.agentFleet.period7d')
})

const footnote = computed(() => `${t('pages.agentFleet.window')} · ${periodText.value}`)
</script>
