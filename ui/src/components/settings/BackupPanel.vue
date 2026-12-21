<template>
  <div class="flex flex-col gap-3">
    <!-- 备份未启用（后端 503 backup_disabled）：只给说明，不展示写入口、空表与重试 -->
    <Alert v-if="disabled" data-backup-disabled>
      <AlertTitle>{{ t('components.backups.disabledTitle') }}</AlertTitle>
      <AlertDescription>{{ t('components.backups.disabledDesc') }}</AlertDescription>
    </Alert>
    <template v-else>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-sm text-muted-foreground">{{ t('components.backups.hint') }}</p>
      <Button size="sm" :disabled="creating || project.isAdmin" @click="create"><Spinner v-if="creating" data-icon="inline-start" /><PlusIcon v-else data-icon="inline-start" />{{ t('components.backups.create') }}</Button>
    </div>
    <div class="overflow-x-auto rounded-lg border border-border">
      <Table>
        <TableHeader><TableRow>
          <TableHead>{{ t('components.backups.createdAt') }}</TableHead>
          <TableHead>{{ t('components.backups.engine') }}</TableHead>
          <TableHead>{{ t('components.backups.size') }}</TableHead>
          <TableHead class="w-64">{{ t('common.actions') }}</TableHead>
        </TableRow></TableHeader>
        <SbAsyncRegion
          :state="loadState"
          as="tbody" :columns="4"
          :empty-description="t('components.backups.empty')" @retry="load"
        >
          <TableRow v-for="item in items" :key="item.id">
            <TableCell>{{ formatTime(item.createdAt) }}</TableCell>
            <TableCell>{{ item.engine }}</TableCell>
            <TableCell>{{ formatBytes(item.sizeBytes) }}</TableCell>
            <TableCell>
              <div class="flex flex-wrap gap-1">
                <Button size="sm" variant="ghost" @click="download(item)">{{ t('components.backups.download') }}</Button>
                <ConfirmAction :title="t('components.backups.restoreConfirm')" @confirm="restore(item.id)">
                  <Button size="sm" variant="ghost" :disabled="project.isAdmin">{{ t('components.backups.restore') }}</Button>
                </ConfirmAction>
                <ConfirmAction :title="t('components.backups.deleteConfirm')" @confirm="remove(item.id)">
                  <Button size="sm" variant="destructiveGhost" :disabled="project.isAdmin">{{ t('common.del') }}</Button>
                </ConfirmAction>
              </div>
            </TableCell>
          </TableRow>
        </SbAsyncRegion>
      </Table>
    </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { PlusIcon } from '@lucide/vue'
import { api } from '@/services/api'
import type { BackupItem } from '@/services/types'
import { useProjectStore } from '@/stores/project'
import { downloadBlob } from '@/utils/download'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import { useLoadState } from '@/composables/useLoadState'
import { runAction } from '@/utils/action'
import { isFeatureDisabled } from '@/utils/api-errors'
import { formatBytes, formatTime } from '@/utils/format'

const { t } = useI18n()
const project = useProjectStore()
const items = ref<BackupItem[]>([])
const creating = ref(false)
// 实例未启用备份（503 backup_disabled）：与「加载失败」区分，展示说明而不是 Not Found + 重试。
const disabled = ref(false)
const loadState = useLoadState({ fallback: 'components.backups.loadFailed' })
const { run } = loadState
function load() {
  if (!project.id || project.isAdmin) {
    items.value = []
    return Promise.resolve()
  }
  disabled.value = false
  return run(async () => {
    try {
      items.value = await api.backups.list(project.id)
    } catch (e) {
      if (!isFeatureDisabled(e, 'backup_disabled')) throw e
      disabled.value = true
      items.value = []
      return false
    }
    return items.value.length > 0
  })
}
async function create() {
  creating.value = true
  await runAction(async () => {
    await api.backups.create(project.id)
    toast.success(t('components.backups.created'))
    await load()
  }, t('components.backups.createFailed'))
    creating.value = false
}
async function restore(id: string) {
  await runAction(async () => {
    await api.backups.restore(project.id, id)
    toast.success(t('components.backups.restored'))
  }, t('components.backups.restoreFailed'))
}
async function remove(id: string) {
  await runAction(async () => {
    await api.backups.remove(project.id, id)
    toast.success(t('components.backups.deleted'))
    await load()
  }, t('components.backups.deleteFailed'))
}
async function download(item: BackupItem) {
  await runAction(async () => {
    const blob = await api.backups.download(project.id, item.id)
    downloadBlob(blob, `${item.id}.${item.engine}`)
  }, t('components.backups.downloadFailed'))
}
watch(() => project.id, load, { immediate: true })
</script>
