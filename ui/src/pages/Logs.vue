<template>
  <ProjectScope>
  <PageContainer :subtitle="t('pages.logs.subtitle')">
    <Card>
      <CardHeader class="border-b">
        <CardTitle>{{ t('pages.logs.cardTitle') }}</CardTitle>
        <CardDescription>{{ t('pages.logs.cardDesc') }}</CardDescription>
        <!-- 保留策略是低频设置：收进卡片头的 Popover -->
        <CardAction>
          <Popover>
            <PopoverTrigger as-child>
              <Button variant="outline" size="sm" data-action="retention">
                <SettingsIcon data-icon="inline-start" />{{ t('pages.logs.retentionTitle') }}
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" class="w-72">
              <div class="flex flex-col gap-1">
                <span class="text-xs text-muted-foreground">{{ t('pages.logs.retentionDays') }}</span>
                <Input id="keep-days" v-model="keepDaysText" type="number" class="w-full" :min="KEEP_DAYS_MIN" :max="KEEP_DAYS_MAX" />
              </div>
              <span v-if="retentionUpdatedAt" class="text-xs text-muted-foreground">{{ t('pages.logs.retentionUpdatedAt', { time: retentionUpdatedAt }) }}</span>
              <Button size="sm" class="self-end" :disabled="savingRetention" @click="saveRetention">
                <Spinner v-if="savingRetention" data-icon="inline-start" />
                {{ t('common.save') }}
              </Button>
            </PopoverContent>
          </Popover>
        </CardAction>
      </CardHeader>
      <CardContent class="flex flex-wrap items-end gap-2.5 border-b py-4">
        <div class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{{ t('pages.logs.level') }}</span>
          <SelectField :model-value="level ?? LEVEL_ALL" @update:model-value="(v: string) => (level = v && v !== LEVEL_ALL ? v : undefined)" class="w-30" size="sm" :placeholder="t('pages.logs.level')" :options="levelOptions" />
        </div>
        <div class="flex min-w-55 flex-1 flex-col gap-1 sm:max-w-80">
          <span class="text-xs text-muted-foreground">{{ t('pages.logs.keyword') }}</span>
          <InputGroup>
            <InputGroupAddon>
              <FilterIcon />
            </InputGroupAddon>
            <InputGroupInput v-model="keyword" :placeholder="t('pages.logs.keyword')" />
          </InputGroup>
        </div>
        <div class="flex w-full min-w-0 flex-col gap-2 sm:w-auto sm:flex-row sm:items-end">
          <div class="flex w-full min-w-0 flex-col gap-1 sm:w-52 sm:flex-none">
            <span class="text-xs text-muted-foreground">{{ t('pages.logs.start') }}</span>
            <Input v-model="from" type="datetime-local" class="w-full" :aria-invalid="rangeInvalid || undefined" />
          </div>
          <span class="pb-2 text-xs text-muted-foreground">{{ t('pages.logs.to') }}</span>
          <div class="flex min-w-0 flex-1 flex-col gap-1 sm:w-52 sm:flex-none">
            <span class="text-xs text-muted-foreground">{{ t('pages.logs.end') }}</span>
            <Input v-model="to" type="datetime-local" class="w-full" :aria-invalid="rangeInvalid || undefined" />
          </div>
        </div>
        <!-- 主按钮按筛选条件查询（文案「查询」） -->
        <Button size="sm" :disabled="pending || rangeInvalid" @click="search">
          <Spinner v-if="pending" data-icon="inline-start" />
          <SearchIcon v-else data-icon="inline-start" />
          {{ t('common.query') }}
        </Button>
        <Button size="sm" variant="outline" :disabled="rangeInvalid" @click="exportCSV">{{ t('pages.logs.export') }}</Button>
        <div class="flex items-center gap-2 pb-1">
          <Switch :model-value="autoRefresh" @update:model-value="autoRefresh = $event" />
          <span class="text-sm text-muted-foreground">{{ autoRefresh ? t('pages.logs.autoRefresh', { n: POLL_SEC }) : t('pages.logs.manualRefresh') }}</span>
        </div>
        <span class="w-full text-xs text-muted-foreground sm:ml-auto sm:w-auto sm:pb-1">{{ t('pages.logs.loaded', { n: events.length }) }}</span>
        <p v-if="rangeInvalid" role="alert" data-range-invalid class="w-full text-xs text-destructive">{{ t('pages.logs.rangeInvalid') }}</p>
      </CardContent>
      <!-- 趋势紧跟筛选栏，无需先滚过日志行 -->
      <CardContent class="border-b py-3">
        <TrendChart v-model:mode="trendMode" :points="trendPoints" dense />
      </CardContent>
      <div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead class="sb-col-md">{{ t('pages.logs.colTime') }}</TableHead>
              <TableHead class="sb-col-sm">{{ t('pages.logs.colLevel') }}</TableHead>
              <TableHead class="sb-col-sm">{{ t('pages.logs.colSource') }}</TableHead>
              <TableHead class="max-w-lg text-left">{{ t('pages.logs.colMessage') }}</TableHead>
              <TableHead class="sb-col-id">Request ID</TableHead>
            </TableRow>
          </TableHeader>
          <SbAsyncRegion
            :state="loadState"
            as="tbody"
            :columns="5"
            :empty-description="t('pages.logs.emptyDesc')"
            :empty-action-text="hasFilter ? t('pages.logs.clearFilter') : undefined"
            @retry="search"
            @empty-action="clearFilters"
          >
            <TableRow v-for="record in paged" :key="record.id" class="font-mono text-xs">
              <TableCell class="text-muted-foreground">{{ formatTime(record.occurredAt) }}</TableCell>
              <TableCell>
                <Badge :variant="logLevelVariant(record.level)">{{ logLevelText(record.level) }}</Badge>
              </TableCell>
              <TableCell class="text-muted-foreground">{{ record.logger }}</TableCell>
              <TableCell class="max-w-md truncate text-left font-sans text-xs text-foreground">{{ record.message }}</TableCell>
              <TableCell class="sb-col-id truncate text-muted-foreground">{{ record.requestId }}</TableCell>
            </TableRow>
          </SbAsyncRegion>
        </Table>
        <TablePager
          variant="footer"
          :page="page"
          :page-size="pageSize"
          :total="total"
          :page-count="pageCount"
          @update:page="page = $event"
        />
      </div>
    </Card>

  </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { FilterIcon, SearchIcon, SettingsIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import SelectField from '@/components/SelectField.vue'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/services/api'
import type { LogEvent, TrendPoint } from '@/services/api'
import TrendChart, { type ChartMode } from '@/components/TrendChart.vue'
import { useProjectStore } from '@/stores/project'
import { useLoadState } from '@/composables/useLoadState'
import { usePagination } from '@/composables/usePagination'
import { logLevelText, logLevelVariant } from '@/utils/status'
import { downloadBlob } from '@/utils/download'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import TablePager from '@/components/TablePager.vue'
import { runAction } from '@/utils/action'
import { formatTime } from '@/utils/format'

const POLL_MS = 10000
const POLL_SEC = POLL_MS / 1000
/** reka-ui 的 SelectItem 不允许空字符串 value，用哨兵值表示「全部级别」。 */
const LEVEL_ALL = '__all__'
const KEEP_DAYS_MIN = 1
const KEEP_DAYS_MAX = 365

const { t } = useI18n()
const projectStore = useProjectStore()
const level = ref<string | undefined>()
const levelOptions = computed(() => [
  { value: LEVEL_ALL, label: t('common.all') },
  { value: 'info', label: logLevelText('info') },
  { value: 'warn', label: logLevelText('warn') },
  { value: 'error', label: logLevelText('error') }
])
const keyword = ref('')
const from = ref('')
const to = ref('')
const events = ref<LogEvent[]>([])
const trendPoints = ref<TrendPoint[]>([])
const trendMode = ref<ChartMode>('line')
const { page, pageSize, total, pageCount, items: paged } = usePagination(events)
const loadState = useLoadState({
  fallback: 'pages.logs.loadFailed'
})
const { pending, run } = loadState
const autoRefresh = ref(false)
const keepDays = ref(14)
const keepDaysText = computed({
  get: () => String(keepDays.value),
  // 清空 / 非数字 / 越界不再提交 0 或负数：空与非数字保持原值，越界夹到 [1, 365]（B4）
  set: (v: string | number) => {
    if (String(v).trim() === '') return
    const n = Math.round(Number(v))
    if (!Number.isFinite(n)) return
    keepDays.value = Math.min(KEEP_DAYS_MAX, Math.max(KEEP_DAYS_MIN, n))
  },
})
const savingRetention = ref(false)
const retentionUpdatedAt = ref('')
const retentionLoadedFor = ref('')
const hasFilter = computed(() => Boolean(level.value || keyword.value.trim() || from.value || to.value))
let timer: number | null = null

// 开始晚于结束时查询没有意义：在输入处提示并禁用查询 / 导出，自动刷新也跳过；只填一端不校验。
const rangeInvalid = computed(() => {
  if (!from.value || !to.value) return false
  const start = new Date(from.value).getTime()
  const end = new Date(to.value).getTime()
  return Number.isFinite(start) && Number.isFinite(end) && start > end
})

function queryParams() {
  return {
    level: level.value || undefined,
    q: keyword.value.trim() || undefined,
    // 未指定开始时默认最近 24h，后端据此做文件剪枝
    from: from.value
      ? new Date(from.value).toISOString()
      : new Date(Date.now() - 24 * 3600 * 1000).toISOString(),
    to: to.value ? new Date(to.value).toISOString() : undefined,
    limit: 200
  }
}

function load() {
  if (!projectStore.id) return Promise.resolve()
  return run(async () => {
    // retention 每项目只取一次（poll 不再重复拉取）
    const needRetention = retentionLoadedFor.value !== projectStore.id
    const [list, retention, stats] = await Promise.all([
      api.logs.list(projectStore.id, queryParams()),
      needRetention ? api.logs.getRetention(projectStore.id) : Promise.resolve(null),
      api.logs.stats(projectStore.id, queryParams(), 'hour').catch(() => [])
    ])
    events.value = list
    trendPoints.value = stats.map((item) => ({ date: item.key, requests: item.count, errors: item.errors }))
    if (retention) {
      keepDays.value = retention.keepDays
      retentionUpdatedAt.value = retention.updatedAt ? formatTime(retention.updatedAt) : ''
      retentionLoadedFor.value = projectStore.id
    }
    return list.length > 0
  })
}

/** 由「查询」与错误态「重试」触发：区间倒置时不发请求。保留策略保存后的刷新仍直接走 load。 */
function search() {
  if (rangeInvalid.value) return Promise.resolve()
  return load()
}

function clearFilters() {
  level.value = undefined
  keyword.value = ''
  from.value = ''
  to.value = ''
  void load()
}

async function exportCSV() {
  if (rangeInvalid.value) return
  await runAction(async () => {
    const blob = await api.logs.export(projectStore.id, queryParams())
    downloadBlob(blob, 'logs.csv')
  }, t('pages.logs.exportFailed'))
}

async function saveRetention() {
  if (!projectStore.id) return
  savingRetention.value = true
  await runAction(async () => {
    await api.logs.putRetention(projectStore.id, keepDays.value)
    toast.success(t('pages.logs.retentionSaved'))
    retentionLoadedFor.value = ''
    await load()
  }, t('pages.logs.saveFailed'))
    savingRetention.value = false
}

function stopPolling() {
  if (timer != null) {
    window.clearInterval(timer)
    timer = null
  }
}

watch(autoRefresh, (on) => {
  stopPolling()
  if (on) {
    // 页面隐藏时跳过本轮（与数据看板一致）
    timer = window.setInterval(() => {
      if (document.visibilityState !== 'hidden' && !rangeInvalid.value) void load()
    }, POLL_MS)
  }
})

watch(
  () => projectStore.id,
  () => {
    void load()
  }
)

void load()
onBeforeUnmount(stopPolling)
</script>
