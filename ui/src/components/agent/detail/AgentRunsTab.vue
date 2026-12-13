<template>
  <!-- 运行记录页签：状态筛选 + 表格 + 分页。 -->
  <Card size="sm">
    <CardHeader class="flex-wrap gap-3 border-b">
      <CardTitle class="text-sm">{{ t('pages.agentRuns.title') }}</CardTitle>
      <div class="ms-auto flex flex-wrap items-center gap-2">
        <Select :model-value="status" @update:model-value="onStatus">
          <SelectTrigger class="w-40" size="sm">
            <SelectValue :placeholder="t('pages.agentRuns.statusAll')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="item in statusOptions" :key="item.value" :value="item.value">
              {{ item.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
    </CardHeader>
    <CardContent class="pt-4">
      <SbAsyncRegion
        block="lines"
        :columns="5"
        :state="state"
        :empty-title="t('pages.agentRuns.emptyTitle')"
        @retry="emit('reload')"
      >
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colStatus') }}</TableHead>
              <TableHead class="sb-col-name">{{ t('pages.agentRuns.colTitle') }}</TableHead>
              <TableHead class="sb-col-md">{{ t('pages.agentRuns.colSource') }}</TableHead>
              <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colDuration') }}</TableHead>
              <TableHead class="sb-col-sm">{{ t('pages.agentRuns.colStarted') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="run in runs" :key="run.id">
              <TableCell>
                <Badge variant="outline" class="text-xs">{{ run.status || '-' }}</Badge>
              </TableCell>
              <TableCell>
                <span class="block max-w-72 truncate text-sm">{{ run.title || run.id }}</span>
              </TableCell>
              <TableCell class="text-xs text-muted-foreground">{{ run.source || '-' }}</TableCell>
              <TableCell class="tabular-nums text-xs">{{ formatDuration(run.durationMs) }}</TableCell>
              <TableCell class="text-xs text-muted-foreground">{{ formatTime(run.createdAt) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </SbAsyncRegion>
      <TablePager
        v-if="total > 0"
        variant="footer"
        class="border-t border-border"
        :page="page"
        :page-size="pageSize"
        :total="total"
        :page-count="pageCount"
        @update:page="emit('update:page', $event)"
      />
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
/**
 * AgentRunsTab：单助手的运行记录。
 *
 * 分页与状态筛选由 useAgentDetail 持有，这里只渲染表格并抛事件。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import TablePager from '@/components/TablePager.vue'
import { formatDuration, type RunView } from '@/components/agent/agent-view'
import { formatTime } from '@/utils/format'
import type { LoadState } from '@/composables/useLoadState'

const props = defineProps<{
  runs: RunView[]
  total: number
  page: number
  pageSize: number
  status: string
  state: LoadState
}>()

const emit = defineEmits<{
  'update:page': [value: number]
  'update:status': [value: string]
  reload: []
}>()

const { t } = useI18n()

const pageCount = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))

const statusOptions = computed(() => [
  { value: '', label: t('pages.agentRuns.statusAll') },
  { value: 'running', label: t('pages.agentRuns.statusRunning') },
  { value: 'queued', label: t('pages.agentRuns.statusQueued') },
  { value: 'completed', label: t('pages.agentRuns.statusCompleted') },
  { value: 'failed', label: t('pages.agentRuns.statusFailed') },
  { value: 'canceled', label: t('pages.agentRuns.statusCanceled') }
])

function onStatus(value: unknown): void {
  emit('update:status', String(value ?? ''))
}
</script>
