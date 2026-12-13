<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.agentRuns.subtitle')">
      <SbListCard
        :title="t('pages.agentRuns.title')"
        :description="t('pages.agentRuns.cardDesc', { n: feed.total.value })"
        :pager="{ page: feed.page.value, pageSize: feed.pageSize, total: feed.total.value, pageCount: feed.pageCount.value }"
        @update:page="feed.page.value = $event"
      >
        <template #actions>
          <label class="flex items-center gap-2 text-xs text-muted-foreground">
            <Switch
              :model-value="feed.autoRefresh.value"
              data-auto-refresh
              @update:model-value="feed.autoRefresh.value = Boolean($event)"
            />
            {{ t('pages.agentRuns.autoRefresh') }}
          </label>
          <SbRefreshButton :pending="feed.state.value.pending" @click="feed.load()" />
        </template>

        <template #toolbar>
          <!-- 状态筛选 -->
          <div class="flex flex-wrap items-center gap-2">
            <Button
              v-for="option in statusOptions"
              :key="option.value"
              :variant="feed.status.value === option.value ? 'default' : 'outline'"
              size="sm"
              :data-run-status="option.value"
              @click="feed.status.value = option.value"
            >
              {{ option.label }}
            </Button>
          </div>
          <!-- 来源筛选 -->
          <Select :model-value="feed.source.value" @update:model-value="feed.source.value = String($event ?? '')">
            <SelectTrigger class="w-36" size="sm" :aria-label="t('pages.agentRuns.sourceAll')">
              <SelectValue :placeholder="t('pages.agentRuns.sourceAll')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="option in sourceOptions" :key="option.value" :value="option.value">
                {{ option.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <!-- 搜索 -->
          <Input
            v-model="feed.searchInput.value"
            class="w-full sm:w-64"
            :placeholder="t('pages.agentRuns.searchPlaceholder')"
            :aria-label="t('pages.agentRuns.searchPlaceholder')"
            data-run-search
          />
        </template>

        <SbAsyncRegion
          block="lines"
          :columns="6"
          :state="feed.state.value"
          :empty-title="t('pages.agentRuns.emptyTitle')"
          :empty-description="t('pages.agentRuns.emptyDesc')"
          @retry="feed.load()"
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colStatus') }}</TableHead>
                <TableHead class="sb-col-name">{{ t('pages.agentRuns.colTitle') }}</TableHead>
                <TableHead class="sb-col-md">{{ t('pages.agentRuns.colAgent') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colSource') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colDuration') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colStarted') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow
                v-for="run in feed.runs.value"
                :key="run.id"
                class="cursor-pointer"
                :data-run-id="run.id"
                @click="openRun(run)"
              >
                <TableCell>
                  <Badge variant="outline" class="text-xs">{{ statusLabel(run.status) }}</Badge>
                </TableCell>
                <TableCell>
                  <span class="block max-w-72 truncate text-sm">{{ run.title || run.id }}</span>
                </TableCell>
                <TableCell class="text-sm">{{ agentName(run.agentId) }}</TableCell>
                <TableCell class="text-xs text-muted-foreground">{{ sourceLabel(run.source) }}</TableCell>
                <TableCell class="tabular-nums text-xs">{{ formatDuration(run.durationMs) }}</TableCell>
                <TableCell class="text-xs text-muted-foreground">{{ formatTime(run.createdAt) }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </SbAsyncRegion>
      </SbListCard>
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * AgentRuns：全局运行监控（design §9.2）。
 *
 * 跨助手查看手动对话、定时任务、事件触发与协作群子任务。
 * 筛选与搜索走服务端（GET /agent-runs），分页用 TablePager，自动刷新可开关。
 */
import { computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbListCard from '@/components/SbListCard.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import { useGlobalRunsFeed } from '@/composables/useGlobalRunsFeed'
import { useAgentDirectory } from '@/composables/useAgentDirectory'
import { formatDuration, type RunView } from '@/components/agent/agent-view'
import { formatTime } from '@/utils/format'
import { useProjectStore } from '@/stores/project'

const { t } = useI18n()
const router = useRouter()
const project = useProjectStore()

const feed = useGlobalRunsFeed({ projectId: () => project.id })

/** 助手名：运行列表按 agent_id 显示名称。 */
const directory = useAgentDirectory({ projectId: () => project.id })

const statusOptions = computed(() => [
  { value: '', label: t('pages.agentRuns.statusAll') },
  { value: 'running', label: t('pages.agentRuns.statusRunning') },
  { value: 'queued', label: t('pages.agentRuns.statusQueued') },
  { value: 'awaiting_confirm', label: t('pages.agentRuns.statusAwaitingConfirm') },
  { value: 'completed', label: t('pages.agentRuns.statusCompleted') },
  { value: 'failed', label: t('pages.agentRuns.statusFailed') },
  { value: 'canceled', label: t('pages.agentRuns.statusCanceled') }
])

const sourceOptions = computed(() => [
  { value: '', label: t('pages.agentRuns.sourceAll') },
  { value: 'manual', label: t('pages.agentRuns.sourceManual') },
  { value: 'cron', label: t('pages.agentRuns.sourceCron') },
  { value: 'trigger', label: t('pages.agentRuns.sourceTrigger') },
  { value: 'collab', label: t('pages.agentRuns.sourceCollab') }
])

function statusLabel(status: string): string {
  if (status === 'running') return t('pages.agentRuns.statusRunning')
  if (status === 'queued') return t('pages.agentRuns.statusQueued')
  if (status === 'awaiting_confirm') return t('pages.agentRuns.statusAwaitingConfirm')
  if (status === 'completed') return t('pages.agentRuns.statusCompleted')
  if (status === 'failed') return t('pages.agentRuns.statusFailed')
  if (status === 'canceled') return t('pages.agentRuns.statusCanceled')
  return status || '-'
}

function sourceLabel(source: string): string {
  if (source === 'cron') return t('pages.agentRuns.sourceCron')
  if (source === 'trigger') return t('pages.agentRuns.sourceTrigger')
  if (source === 'collab') return t('pages.agentRuns.sourceCollab')
  if (source === 'manual') return t('pages.agentRuns.sourceManual')
  return '-'
}

function agentName(agentId: string): string {
  if (!agentId) return '-'
  return directory.displayedAgentById.value.get(agentId)?.name ?? agentId
}

/** 点运行行：进入单 run 工作台（有 agentId 时带上助手路径）。 */
function openRun(run: RunView): void {
  if (run.agentId) {
    void router.push(`/console/agents/${run.agentId}/runs/${run.id}`)
    return
  }
  void router.push(`/console/runs?run=${run.id}`)
}

watch(
  () => project.id,
  () => {
    void feed.load()
    void directory.loadAgents()
  },
  { immediate: true }
)

onMounted(() => {
  feed.startPolling()
})
</script>
