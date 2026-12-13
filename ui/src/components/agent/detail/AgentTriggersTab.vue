<template>
  <!-- 触发与定时页签：该助手绑定的定时任务 + 说明。 -->
  <div class="flex flex-col gap-4">
    <Card size="sm">
      <CardHeader class="border-b">
        <CardTitle class="text-sm">{{ t('nav.cronJobs') }}</CardTitle>
        <CardDescription class="text-xs">{{ t('pages.agentDetail.triggersDesc') }}</CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-2 pt-4">
        <SbAsyncRegion
          block="lines"
          :columns="1"
          :state="state"
          :empty-title="t('common.emptyTitle')"
          @retry="load"
        >
          <ul class="flex flex-col gap-2">
            <li
              v-for="job in jobs"
              :key="job.id"
              class="flex flex-wrap items-center justify-between gap-2 text-sm"
            >
              <span class="min-w-0 truncate">{{ job.name }}</span>
              <span class="flex items-center gap-2">
                <Badge variant="outline" class="text-xs">{{ job.scheduleKind }}</Badge>
                <Badge :variant="job.enabled ? 'secondary' : 'outline'" class="text-xs">
                  {{ job.enabled ? t('common.enabled') : t('common.disabled') }}
                </Badge>
                <span class="text-xs text-muted-foreground">{{ formatTime(job.nextRunAt) }}</span>
              </span>
            </li>
          </ul>
        </SbAsyncRegion>
      </CardContent>
    </Card>

    <Card size="sm">
      <CardHeader class="border-b">
        <CardTitle class="text-sm">{{ t('nav.functionTriggers') }}</CardTitle>
      </CardHeader>
      <CardContent class="pt-4">
        <p class="text-sm text-muted-foreground">{{ t('pages.agentDetail.functionTriggersDesc') }}</p>
      </CardContent>
    </Card>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentTriggersTab：单助手的触发与定时。
 *
 * 定时任务按 agentId 过滤（后端 cronjobs 里 targetKind=agent 的行带 agent_id）；
 * 函数触发器目前不按助手绑定，这里给出说明而不是列空表。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import { api } from '@/services/api'
import { useLoadState } from '@/composables/useLoadState'
import { formatTime } from '@/utils/format'
import type { CronJobItem } from '@/services/types'

const props = defineProps<{
  projectId: string
  agentId: string
}>()

const { t } = useI18n()

const state = useLoadState({ fallback: 'common.loadFailed' })
const cronJobs = ref<CronJobItem[]>([])

const jobs = computed(() => cronJobs.value.filter((job) => job.agentId === props.agentId))

async function load(): Promise<void> {
  if (!props.projectId || !props.agentId) return
  await state.run(async () => {
    const list = await api.cronjobs.list(props.projectId)
    cronJobs.value = list
    return list.some((job) => job.agentId === props.agentId)
  })
}

watch(() => [props.projectId, props.agentId], () => {
  void load()
}, { immediate: true })
</script>
