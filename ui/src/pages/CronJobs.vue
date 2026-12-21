<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.cronJobs.subtitle')">
      <SbListCard
        :title="t('pages.cronJobs.cardTitle')"
        :description="t('pages.cronJobs.cardDesc', { n: total })"
        :pager="{ page, pageSize, total, pageCount }"
        :card-attrs="{ 'data-tour': 'cron-jobs-card' }"
        @update:page="page = $event"
      >
        <template #actions>
          <SbRefreshButton :pending="pending" @click="load" />
          <Button v-if="canWrite" size="sm" data-tour="cron-jobs-create" @click="openCreate()">
            <PlusIcon data-icon="inline-start" />
            {{ t('pages.cronJobs.create') }}
          </Button>
        </template>
        <div>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead class="min-w-40 max-w-56">{{ t('pages.cronJobs.colName') }}</TableHead>
                <TableHead class="sb-col-md">{{ t('pages.cronJobs.colSchedule') }}</TableHead>
                <TableHead class="sb-col-name">{{ t('pages.cronJobs.colTarget') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('pages.cronJobs.colStatus') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('pages.cronJobs.colEnabled') }}</TableHead>
                <TableHead class="sb-col-act min-w-56">{{ t('pages.cronJobs.colActions') }}</TableHead>
              </TableRow>
            </TableHeader>
            <SbAsyncRegion
              as="tbody"
              :columns="6"
              :state="loadState"
              :empty-title="isAdminProject ? t('pages.cronJobs.emptyAdminTitle') : t('pages.cronJobs.emptyTitle')"
              :empty-description="isAdminProject ? t('pages.cronJobs.emptyAdminDesc') : t('pages.cronJobs.emptyDesc')"
              :empty-action-text="canWrite ? t('pages.cronJobs.create') : undefined"
              @retry="load"
              @empty-action="openCreate()"
            >
              <TableRow v-for="record in paged" :key="record.id">
                <TableCell>
                  <TooltipProvider :delay-duration="200">
                    <Tooltip>
                      <TooltipTrigger as-child>
                        <span class="inline-flex flex-col gap-0.5">
                          <span class="sb-mono font-medium">{{ record.name }}</span>
                          <span v-if="record.description" class="truncate text-xs text-muted-foreground">
                            {{ record.description }}
                          </span>
                        </span>
                      </TooltipTrigger>
                      <TooltipContent>{{ record.description || record.name }}</TooltipContent>
                    </Tooltip>
                  </TooltipProvider>
                </TableCell>
                <TableCell>
                  <div class="flex flex-col gap-0.5">
                    <span class="sb-mono text-xs">{{ scheduleText(record) }}</span>
                    <span class="text-xs text-muted-foreground">
                      {{ scheduleKindText(record.scheduleKind) }}
                      <template v-if="record.enabled && record.nextRunAt">
                        {{ t('pages.cronJobs.nextRun', { time: formatTime(record.nextRunAt) }) }}
                      </template>
                    </span>
                  </div>
                </TableCell>
                <TableCell>
                  <span
                    class="sb-mono inline-flex items-center gap-1.5 text-sm"
                    :class="record.targetMissing ? 'text-destructive' : ''"
                  >
                    <template v-if="record.targetMissing">
                      <TooltipProvider :delay-duration="200">
                        <Tooltip>
                          <TooltipTrigger as-child>
                            <span class="inline-flex items-center gap-1.5">
                              <AlertTriangleIcon class="size-3.5 text-destructive" />
                              {{ targetText(record) }}
                            </span>
                          </TooltipTrigger>
                          <TooltipContent>{{ t('pages.cronJobs.targetMissing') }}</TooltipContent>
                        </Tooltip>
                      </TooltipProvider>
                    </template>
                    <template v-else>{{ targetText(record) }}</template>
                  </span>
                </TableCell>
                <TableCell>
                  <div class="flex flex-col gap-0.5">
                    <Badge :variant="cronStatusVariant(record.lastStatus)" class="w-fit">
                      {{ cronStatusText(record.lastStatus) }}
                    </Badge>
                    <span class="text-xs text-muted-foreground">
                      {{ record.lastRunAt ? formatTime(record.lastRunAt) : t('pages.cronJobs.neverRun') }}
                    </span>
                  </div>
                </TableCell>
                <TableCell :data-tour="record === paged[0] ? 'cron-jobs-enabled' : undefined">
                  <Switch
                    :model-value="record.enabled"
                    :disabled="!canWrite || toggling.has(record.id)"
                    @update:model-value="toggleEnabled(record)"
                  />
                </TableCell>
                <TableCell :data-tour="record === paged[0] ? 'cron-jobs-row-actions' : undefined">
                  <div class="flex flex-wrap items-center justify-center gap-1">
                    <Button variant="ghost" size="sm" @click="openRuns(record, { trigger: true })">
                      {{ t('pages.cronJobs.runNow') }}
                    </Button>
                    <Button variant="ghost" size="sm" @click="openRuns(record)">
                      {{ t('pages.cronJobs.runs') }}
                    </Button>
                    <Button v-if="canWrite" variant="ghost" size="sm" @click="openEdit(record)">
                      {{ t('pages.cronJobs.edit') }}
                    </Button>
                    <ConfirmAction
                      v-if="canWrite"
                      :title="t('pages.cronJobs.deleteConfirm', { name: record.name })"
                      @confirm="remove(record)"
                    >
                      <Button variant="destructiveGhost" size="sm">
                        {{ t('pages.cronJobs.delete') }}
                      </Button>
                    </ConfirmAction>
                  </div>
                </TableCell>
              </TableRow>
            </SbAsyncRegion>
          </Table>
        </div>
      </SbListCard>

      <CronJobModal
        v-model:open="modalOpen"
        :target="modalTarget"
        :preset-agent-id="modalPresetAgentId"
        @saved="load"
      />
      <CronJobRunsModal
        v-model:open="runsOpen"
        :job="runsJob"
        :auto-trigger="runsAutoTrigger"
        @triggered="load"
      />
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * 定时任务列表页。
 * 调度/目标/状态快照/启用 Switch；立即执行触发后刷新；删除走 ConfirmAction。
 */
import { computed, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { toast } from 'vue-sonner'
import { AlertTriangleIcon, PlusIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableCell,
  TableHead,
  TableHeader,
  TableRow
} from '@/components/ui/table'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { api } from '@/services/api'
import type { CloudAgent, CronJobItem } from '@/services/api'
import { i18n, type LocaleCode } from '@/locales'
import { agentDisplayName } from '@/utils/agent-names'
import { useProjectStore } from '@/stores/project'
import { useLoadState } from '@/composables/useLoadState'
import { useCanWrite } from '@/composables/useCanWrite'
import { useProjectReload } from '@/composables/useProjectReload'
import { usePagination } from '@/composables/usePagination'
import { cronStatusText, cronStatusVariant } from '@/utils/status'
import { formatTime } from '@/utils/format'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import SbListCard from '@/components/SbListCard.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import CronJobModal from '@/components/cronjob/CronJobModal.vue'
import CronJobRunsModal from '@/components/cronjob/CronJobRunsModal.vue'
import { runAction } from '@/utils/action'

const projectStore = useProjectStore()
const { t } = useI18n()
const { projectId, isAdmin: isAdminProject } = storeToRefs(projectStore)
const canWrite = useCanWrite()

const records = ref<CronJobItem[]>([])
const toggling = ref(new Set<string>())

const { page, pageSize, total, pageCount, items: paged } = usePagination(records)
const loadState = useLoadState({
  fallback: 'pages.cronJobs.loadFailed'
})
const { pending, run } = loadState

/** 助手 id → 显示名称，仅用于列表展示；加载失败时回退显示 id，不影响主列表。 */
const rawAgents = ref<CloudAgent[]>([])
const agentNames = computed(() => {
  const locale = i18n.global.locale.value as LocaleCode
  return new Map(rawAgents.value.map((a) => [a.id, agentDisplayName(a, locale)]))
})

async function loadAgentNames() {
  try {
    rawAgents.value = await api.agents.list(projectId.value)
  } catch {
    rawAgents.value = []
  }
}

function load() {
  if (!projectId.value) return Promise.resolve()
  void loadAgentNames()
  return run(async () => {
    const data = await api.cronjobs.list(projectId.value)
    records.value = data
    return data.length > 0
  })
}

/** 目标列文案：云函数 file.export；助手「助手：名称」。 */
function targetText(record: CronJobItem): string {
  if (record.targetKind === 'agent') {
    const id = record.agentId ?? ''
    return t('pages.cronJobs.targetAgent', { name: agentNames.value.get(id) || id })
  }
  return `${record.funcFile}.${record.funcExport}`
}

/** 调度人类化：cron 原样等宽；interval 转「每 N 分钟/小时/天」；once 显示执行时刻 */
function scheduleText(record: CronJobItem): string {
  if (record.scheduleKind === 'cron') return record.cronExpr
  if (record.scheduleKind === 'once') return record.runAt ? formatTime(record.runAt) : '—'
  const s = record.intervalSeconds ?? 0
  if (s % 86400 === 0) return t('pages.cronJobs.everyDays', { n: s / 86400 })
  if (s % 3600 === 0) return t('pages.cronJobs.everyHours', { n: s / 3600 })
  if (s % 60 === 0) return t('pages.cronJobs.everyMinutes', { n: s / 60 })
  return t('pages.cronJobs.everySeconds', { n: s })
}

function scheduleKindText(kind: CronJobItem['scheduleKind']): string {
  if (kind === 'cron') return t('cron.kindCron')
  if (kind === 'once') return t('cron.kindOnce')
  return t('cron.kindInterval')
}

async function toggleEnabled(record: CronJobItem) {
  toggling.value.add(record.id)
  await runAction(async () => {
    const updated = await api.cronjobs.update(projectId.value, record.id, { enabled: !record.enabled })
    Object.assign(record, updated)
    toast.success(
      updated.enabled
        ? t('pages.cronJobs.enabledToast', { name: record.name })
        : t('pages.cronJobs.pausedToast', { name: record.name })
    )
  }, t('pages.cronJobs.toggleFailed'))
    toggling.value.delete(record.id)
}

async function remove(record: CronJobItem) {
  await runAction(async () => {
    await api.cronjobs.remove(projectId.value, record.id)
    toast.success(t('pages.cronJobs.deletedToast', { name: record.name }))
    await load()
  }, t('pages.cronJobs.deleteFailed'))
}

/* ---------- 弹窗与抽屉 ---------- */

const modalOpen = ref(false)
const modalTarget = ref<CronJobItem>()
const modalPresetAgentId = ref<string>()

function openCreate(presetAgentId?: string) {
  modalTarget.value = undefined
  modalPresetAgentId.value = presetAgentId
  modalOpen.value = true
}
function openEdit(record: CronJobItem) {
  modalTarget.value = record
  modalPresetAgentId.value = undefined
  modalOpen.value = true
}

const runsOpen = ref(false)
// 弹窗读的是「列表里当前这一项」而不是打开瞬间的对象：弹窗内触发执行会让列表重新加载，
// 持有旧对象会让副标题里的执行次数停在打开时的值（CR-06）。快照只在任务已不在列表时兜底。
const runsJobId = ref('')
const runsJobSnapshot = shallowRef<CronJobItem>()
const runsJob = computed(() => records.value.find((job) => job.id === runsJobId.value) ?? runsJobSnapshot.value)
const runsAutoTrigger = ref(false)

/** 「记录」只打开弹窗；「立即执行」打开后由弹窗内部触发并轮询 */
function openRuns(record: CronJobItem, opts?: { trigger?: boolean }) {
  runsJobSnapshot.value = record
  runsJobId.value = record.id
  runsAutoTrigger.value = !!opts?.trigger
  runsOpen.value = true
}

useProjectReload(projectId, load, { onSwitch: () => { page.value = 1 } })

/** AgentWorkspace 的「定时任务」菜单跳转而来：?agent=<id> 直接打开新建弹窗并预选该助手。 */
const route = useRoute()
const router = useRouter()
const presetFromQuery = typeof route.query.agent === 'string' ? route.query.agent : ''
if (presetFromQuery) {
  openCreate(presetFromQuery)
  void router.replace({ name: route.name ?? undefined, query: {} })
}
</script>
