<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.functionTriggers.subtitle')">
      <SbListCard
        :title="t('pages.functionTriggers.cardTitle')"
        :description="t('pages.functionTriggers.cardDesc', { n: total })"
        :pager="{ page, pageSize, total, pageCount }"
        :card-attrs="{ 'data-tour': 'function-triggers-card' }"
        @update:page="page = $event"
      >
        <template #actions>
          <SbRefreshButton :pending="pending" @click="load" />
          <Button v-if="canWrite" size="sm" data-tour="function-triggers-create" @click="openCreate">
            <PlusIcon data-icon="inline-start" />
            {{ t('pages.functionTriggers.create') }}
          </Button>
        </template>
        <!-- 筛选栏：标签在上、sm 下拉，与 Sandboxes / Users 一致；一个触发器都没有时不显示 -->
        <template v-if="records.length > 0" #toolbar>
          <div class="flex flex-col gap-1">
            <span class="text-xs text-muted-foreground">{{ t('pages.functionTriggers.kind') }}</span>
            <SelectField
              :model-value="kindFilter"
              class="w-40"
              size="sm"
              data-filter="kind"
              :aria-label="t('pages.functionTriggers.kind')"
              :options="kindOptions"
              @update:model-value="(v: string) => (kindFilter = v)"
            />
          </div>
          <div class="flex flex-col gap-1">
            <span class="text-xs text-muted-foreground">{{ t('common.enabledSw') }}</span>
            <SelectField
              :model-value="enabledFilter"
              class="w-32"
              size="sm"
              data-filter="enabled"
              :aria-label="t('common.enabledSw')"
              :options="enabledOptions"
              @update:model-value="(v: string) => (enabledFilter = v)"
            />
          </div>
        </template>
        <div>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead class="min-w-40">{{ t('pages.functionTriggers.kind') }}</TableHead>
                <TableHead class="sb-col-name">{{ t('pages.functionTriggers.target') }}</TableHead>
                <TableHead class="sb-col-name">{{ t('pages.functionTriggers.function') }}</TableHead>
                <TableHead class="sb-col-sm">{{ t('common.enabledSw') }}</TableHead>
                <TableHead class="sb-col-act min-w-40">{{ t('common.actions') }}</TableHead>
              </TableRow>
            </TableHeader>
            <SbAsyncRegion
              as="tbody"
              :columns="5"
              :state="loadState"
              :empty-title="isAdmin ? t('pages.functionTriggers.emptyAdminTitle') : t('pages.functionTriggers.empty')"
              :empty-description="isAdmin ? t('pages.functionTriggers.emptyAdminDesc') : t('pages.functionTriggers.emptyDesc')"
              :empty-action-text="canWrite ? t('pages.functionTriggers.create') : undefined"
              @retry="load"
              @empty-action="openCreate"
            >
              <!-- 默认槽只在列表有数据时渲染：此处为空即「筛选后无匹配」 -->
              <TableEmpty v-if="filtered.length === 0" :colspan="5">
                <SbEmptyState
                  :description="t('common.noMatchFilter')"
                  :action-text="t('common.clearFilter')"
                  :action-icon="XIcon"
                  @action="clearFilters"
                />
              </TableEmpty>
              <TableRow v-for="item in paged" :key="item.id">
                <TableCell>
                  <div class="flex flex-col gap-0.5">
                    <span class="sb-mono text-xs font-medium">{{ item.kind }}</span>
                    <span class="text-xs text-muted-foreground">{{ item.events.join(',') }}</span>
                  </div>
                </TableCell>
                <TableCell>
                  <div class="flex max-w-80 flex-col gap-0.5">
                    <span class="sb-mono truncate text-xs" :title="item.target">{{ item.target || '—' }}</span>
                    <span v-if="item.filter" class="truncate text-xs text-muted-foreground" :title="item.filter">{{ item.filter }}</span>
                  </div>
                </TableCell>
                <TableCell><span class="sb-mono text-sm">{{ item.funcFile }}.{{ item.funcExport }}</span></TableCell>
                <TableCell :data-tour="item === paged[0] ? 'function-triggers-enabled' : undefined">
                  <Switch
                    :model-value="item.enabled"
                    :disabled="!canWrite || toggling.has(item.id)"
                    @update:model-value="toggle(item, $event)"
                  />
                </TableCell>
                <TableCell :data-tour="item === paged[0] ? 'function-triggers-row-actions' : undefined">
                  <div v-if="canWrite" class="flex flex-wrap justify-center gap-1">
                    <Button size="sm" variant="ghost" @click="openEdit(item)">{{ t('common.edit') }}</Button>
                    <ConfirmAction
                      v-if="item.kind === 'http' && item.enabled"
                      :title="t('pages.functionTriggers.invokeConfirm')"
                      @confirm="invoke(item)"
                    >
                      <Button size="sm" variant="ghost" :disabled="invoking.has(item.id)">
                        <Spinner v-if="invoking.has(item.id)" data-icon="inline-start" />
                        {{ t('pages.functionTriggers.invoke') }}
                      </Button>
                    </ConfirmAction>
                    <ConfirmAction :title="t('pages.functionTriggers.deleteConfirm')" @confirm="remove(item)">
                      <Button size="sm" variant="destructiveGhost" :disabled="removing.has(item.id)">
                        <Spinner v-if="removing.has(item.id)" data-icon="inline-start" />
                        {{ t('common.del') }}
                      </Button>
                    </ConfirmAction>
                  </div>
                  <span v-else class="text-xs text-muted-foreground">—</span>
                </TableCell>
              </TableRow>
          </SbAsyncRegion>
          </Table>
        </div>
      </SbListCard>

      <FunctionTriggerModal v-model:open="modalOpen" :project-id="projectId" :trigger="editing" @saved="load" />
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import { toast } from 'vue-sonner'
import { PlusIcon, XIcon } from '@lucide/vue'
import { api } from '@/services/api'
import type { FunctionTrigger } from '@/services/types'
import { useProjectStore } from '@/stores/project'
import { useLoadState } from '@/composables/useLoadState'
import { useCanWrite } from '@/composables/useCanWrite'
import { useProjectReload } from '@/composables/useProjectReload'
import { useRowAction } from '@/composables/useRowAction'
import { usePagination } from '@/composables/usePagination'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import SbListCard from '@/components/SbListCard.vue'
import SbEmptyState from '@/components/SbEmptyState.vue'
import SelectField from '@/components/SelectField.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import FunctionTriggerModal from '@/components/gofunction/FunctionTriggerModal.vue'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Table, TableCell, TableEmpty, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { runAction } from '@/utils/action'

const { t } = useI18n()
const project = useProjectStore()
const { projectId, isAdmin } = storeToRefs(project)
const canWrite = useCanWrite()
const records = ref<FunctionTrigger[]>([])
const toggling = useRowAction()
const invoking = useRowAction()
const removing = useRowAction()
const modalOpen = ref(false)
// 正在编辑的触发器；null 表示新建。弹窗关闭后保留不影响下次打开（openCreate / openEdit 都会重设）。
const editing = ref<FunctionTrigger | null>(null)
let listRequest = 0

/** reka-ui 的 SelectItem 不允许空字符串 value，用哨兵值表示「全部」。 */
const FILTER_ALL = '__all__'
/** 事件类型取值与 FunctionTriggerModal 的 kindOptions 一致（后端枚举，不翻译）。 */
const TRIGGER_KINDS = ['record_change', 'object_event', 'http']
const kindFilter = ref(FILTER_ALL)
const enabledFilter = ref(FILTER_ALL)
const kindOptions = computed(() => [
  { value: FILTER_ALL, label: t('common.all') },
  ...TRIGGER_KINDS.map((k) => ({ value: k, label: k }))
])
const enabledOptions = computed(() => [
  { value: FILTER_ALL, label: t('common.all') },
  { value: 'on', label: t('common.enabled') },
  { value: 'off', label: t('common.disabled') }
])
// 先筛选再分页：total / pageCount 都读筛选后的结果，否则翻页器会和可见行数对不上。
const filtered = computed(() => records.value.filter((item) =>
  (kindFilter.value === FILTER_ALL || item.kind === kindFilter.value) &&
  (enabledFilter.value === FILTER_ALL || item.enabled === (enabledFilter.value === 'on'))))

const { page, pageSize, total, pageCount, items: paged } = usePagination(filtered)
watch([kindFilter, enabledFilter], () => { page.value = 1 })

function clearFilters() {
  kindFilter.value = FILTER_ALL
  enabledFilter.value = FILTER_ALL
}
const loadState = useLoadState({
  fallback: 'pages.functionTriggers.loadFailed'
})
const { pending, run } = loadState

function load() {
  const currentProject = projectId.value
  const request = ++listRequest
  return run(async () => {
    if (!currentProject || isAdmin.value) {
      records.value = []
      page.value = 1
      return false
    }
    const data = await api.triggers.list(currentProject)
    if (request !== listRequest || currentProject !== projectId.value) return records.value.length > 0
    records.value = data || []
    return records.value.length > 0
  })
}
function openCreate() {
  if (!canWrite.value) return
  editing.value = null
  modalOpen.value = true
}
function openEdit(item: FunctionTrigger) {
  if (!canWrite.value) return
  editing.value = item
  modalOpen.value = true
}
async function toggle(item: FunctionTrigger, enabled: boolean) {
  if (!canWrite.value) return
  await toggling.run(item.id, async () => {
    await runAction(async () => {
      const updated = await api.triggers.patch(projectId.value, item.id, { enabled })
      Object.assign(item, updated)
      toast.success(t(updated.enabled ? 'pages.functionTriggers.enabledToast' : 'pages.functionTriggers.pausedToast'))
    }, t('pages.functionTriggers.toggleFailed'))
  })
}
async function invoke(item: FunctionTrigger) {
  if (!canWrite.value) return
  await invoking.run(item.id, async () => {
    await runAction(async () => {
      await api.triggers.invoke(projectId.value, item.id, {})
      toast.success(t('pages.functionTriggers.invoked'))
    }, t('pages.functionTriggers.invokeFailed'))
  })
}
async function remove(item: FunctionTrigger) {
  if (!canWrite.value) return
  await removing.run(item.id, async () => {
    await runAction(async () => {
      await api.triggers.remove(projectId.value, item.id)
      toast.success(t('pages.functionTriggers.deleted'))
      await load()
    }, t('pages.functionTriggers.deleteFailed'))
  })
}

useProjectReload(projectId, load, { onSwitch: () => { modalOpen.value = false; editing.value = null; clearFilters(); page.value = 1 } })
</script>
