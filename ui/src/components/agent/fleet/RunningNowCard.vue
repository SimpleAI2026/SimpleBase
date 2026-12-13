<template>
  <!-- 实时队列：状态图标 + 标题 + 助手 + 来源 + 已耗时。 -->
  <Card size="sm" class="min-w-0">
    <CardHeader class="border-b">
      <CardTitle class="text-sm">{{ t('pages.agentFleet.queueTitle') }}</CardTitle>
      <CardDescription class="text-xs">
        {{ t('pages.agentFleet.runningSummary', { running: runningCount, queued: queuedCount }) }}
      </CardDescription>
    </CardHeader>
    <CardContent class="flex flex-col gap-2 pt-4">
      <p v-if="!runs.length" class="text-sm text-muted-foreground">{{ t('pages.agentFleet.queueEmpty') }}</p>
      <ul v-else class="flex flex-col gap-2">
        <li
          v-for="run in runs"
          :key="run.id"
          class="flex items-center gap-2 text-xs"
          :data-run-id="run.id"
        >
          <span
            class="size-2 shrink-0 rounded-full"
            :class="statusClass(run.status)"
            aria-hidden="true"
          />
          <span class="min-w-0 flex-1 truncate">{{ run.title || run.id }}</span>
          <span class="shrink-0 text-muted-foreground">{{ sourceLabel(run.source) }}</span>
          <span class="shrink-0 tabular-nums text-muted-foreground">{{ elapsed(run) }}</span>
        </li>
      </ul>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
/**
 * RunningNowCard：门户右侧的实时队列。
 *
 * 数据来自 GET /agents/insights 的 queue（队列里的 run），耗时按 createdAt 实时计算。
 */
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { formatDuration, type RunView } from '@/components/agent/agent-view'

const props = defineProps<{
  runs: RunView[]
}>()

const { t } = useI18n()

/** 每 5s 推进一次「现在」，让耗时跟着走。 */
const now = ref(Date.now())
const timer = setInterval(() => {
  now.value = Date.now()
}, 5000)
onBeforeUnmount(() => clearInterval(timer))

const queuedCount = computed(() => props.runs.filter((run) => run.status === 'queued').length)
const runningCount = computed(() => props.runs.filter((run) => run.status === 'running').length)

function statusClass(status: string): string {
  if (status === 'running') return 'bg-primary'
  if (status === 'queued') return 'bg-warning'
  if (status === 'failed') return 'bg-destructive'
  return 'bg-muted-foreground'
}

function sourceLabel(source: string): string {
  if (source === 'cron') return t('pages.agentRuns.sourceCron')
  if (source === 'trigger') return t('pages.agentRuns.sourceTrigger')
  if (source === 'collab') return t('pages.agentRuns.sourceCollab')
  return t('pages.agentRuns.sourceManual')
}

/** 已耗时：运行中的 run 按开始时间算，其余按记录的耗时算。 */
function elapsed(run: RunView): string {
  if (run.status === 'running' && run.createdAt) {
    const started = new Date(run.createdAt).getTime()
    if (Number.isFinite(started)) return formatDuration(Math.max(0, now.value - started))
  }
  return formatDuration(run.durationMs)
}
</script>
