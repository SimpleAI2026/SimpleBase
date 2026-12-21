<template>
  <SbModal
    :open="open"
    :title="isEdit ? t('components.functionTriggerModal.titleEdit') : t('components.functionTriggerModal.title')"
    :max-width="720"
    :confirm-loading="saving"
    :ok-text="t('common.save')"
    :ok-button-props="{ disabled: !canSave }"
    @update:open="emit('update:open', $event)"
    @ok="save"
  >
    <FieldGroup>
      <div class="grid gap-5 md:grid-cols-2">
        <SelectField id="trigger-kind" :label="t('components.functionTriggerModal.kind')" :model-value="form.kind" :disabled="isEdit" @update:model-value="selectKind" :options="kindOptions" />
        <TextField v-if="form.kind !== 'http'" :label="t('components.functionTriggerModal.target')" :hint="t('components.functionTriggerModal.targetHint')" id="trigger-target" v-model="form.target" placeholder="tasks, images/ or *" />
        <TextField :label="t('components.functionTriggerModal.events')" id="trigger-events" v-model="eventsText" placeholder="create,update,delete or *" />
        <Field>
          <FieldLabel id="trigger-function-label">{{ t('components.functionTriggerModal.function') }}</FieldLabel>
          <SbBlockSkeleton v-if="pending && functions.length === 0" variant="lines" :count="2" />
          <SelectField v-else bare :model-value="form.funcFile || undefined" @update:model-value="selectFunction" aria-labelledby="trigger-function-label" :disabled="Boolean(loadError)" :placeholder="t('components.functionTriggerModal.selectFunction')" :options="functionOptions" />
          <FieldDescription v-if="staleFunction">
            {{ t('components.functionTriggerModal.reselectFunction', { name: trigger?.funcFile }) }}
          </FieldDescription>
          <FieldDescription v-else-if="!pending && !loadError && functions.length > 0 && availableFunctions.length === 0">
            {{ t('components.functionTriggerModal.noPublished') }}
          </FieldDescription>
          <FieldDescription v-else-if="!pending && !loadError && functions.length === 0">
            {{ t('components.functionTriggerModal.noFunctions') }}
          </FieldDescription>
        </Field>
        <SelectField id="trigger-export" :label="t('components.functionTriggerModal.export')" v-model="form.funcExport" :disabled="!form.funcFile" :placeholder="t('components.functionTriggerModal.selectExport')" :options="exportOptions" />
        <TextField :label="t('components.functionTriggerModal.filter')" field-class="md:col-span-2" id="trigger-filter" v-model="form.filter" placeholder='status="open"' />
      </div>

      <SbAsyncRegion
        v-if="loadError"
        :show-error="true"
        :error="loadError"
        @retry="loadFunctions"
      />

      <Field>
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="form.enabled" />
          {{ t('common.enabledSw') }}
        </label>
      </Field>
      <FieldError v-if="formError" class="whitespace-pre-wrap break-words">{{ formError }}</FieldError>
    </FieldGroup>
  </SbModal>
</template>

<script setup lang="ts">
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { api } from '@/services/api'
import type { FunctionTrigger, FunctionTriggerInput, GoFunctionItem } from '@/services/types'
import { errorMessage } from '@/utils/format'
import SbModal from '../modal/SbModal.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbBlockSkeleton from '@/components/SbBlockSkeleton.vue'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'

const props = defineProps<{
  open: boolean
  projectId: string
  /** 传入则为编辑模式：预填该触发器、类型不可改、保存走 PATCH；省略 / null 为创建。 */
  trigger?: FunctionTrigger | null
}>()
const emit = defineEmits<{
  'update:open': [value: boolean]
  saved: []
}>()

const { t } = useI18n()
const isEdit = computed(() => Boolean(props.trigger))
const functions = ref<GoFunctionItem[]>([])
const pending = ref(false)
const loadError = ref('')
const saving = ref(false)
const formError = ref('')
const eventsText = ref('*')
const form = reactive<FunctionTriggerInput>({
  kind: 'record_change',
  target: '*',
  events: ['*'],
  funcFile: '',
  funcExport: '',
  filter: '',
  enabled: true
})
let functionsRequest = 0

const availableFunctions = computed(() => functions.value.filter((fn) => fn.published && fn.activeVersion > 0))
const kindOptions = [
  { value: 'record_change', label: 'record_change' },
  { value: 'object_event', label: 'object_event' },
  { value: 'http', label: 'http' }
]
const functionOptions = computed(() => availableFunctions.value.map((fn) => ({ value: fn.name, label: fn.file })))
const exportOptions = computed(() => currentExports.value.map((name) => ({ value: name, label: name })))
const currentExports = computed(() => functions.value.find((fn) => fn.name === form.funcFile)?.exports || [])
const canSave = computed(() => {
  if (pending.value || loadError.value || saving.value) return false
  if (form.kind !== 'http' && !form.target.trim()) return false
  if (!eventsText.value.split(',').some((value) => value.trim())) return false
  if (!form.funcFile || !form.funcExport) return false
  return availableFunctions.value.some((fn) => fn.name === form.funcFile)
})

// 编辑时原绑定的云函数已删除 / 未发布：函数列表已加载成功、表单里的函数已被清空，提示用户重选。
const staleFunction = computed(
  () => isEdit.value && !pending.value && !loadError.value && !form.funcFile && functions.value.length > 0 && Boolean(props.trigger?.funcFile)
)

function resetForm() {
  form.kind = 'record_change'
  form.target = '*'
  form.events = ['*']
  form.funcFile = ''
  form.funcExport = ''
  form.filter = ''
  form.enabled = true
  eventsText.value = '*'
  formError.value = ''
}
/** 编辑模式：用被编辑触发器的当前配置预填表单。 */
function fillForm(item: FunctionTrigger) {
  form.kind = item.kind
  form.target = item.target
  form.events = [...item.events]
  form.funcFile = item.funcFile
  form.funcExport = item.funcExport
  form.filter = item.filter || ''
  form.enabled = item.enabled
  eventsText.value = item.events.join(',')
}
function selectKind(kind: FunctionTrigger['kind']) {
  form.kind = kind
  form.target = kind === 'http' ? '' : form.target || '*'
}
function selectFunction(name: string) {
  form.funcFile = name
  form.funcExport = functions.value.find((fn) => fn.name === name)?.exports[0] || ''
}
async function loadFunctions() {
  const currentProject = props.projectId
  const request = ++functionsRequest
  if (!currentProject) {
    functions.value = []
    return
  }
  pending.value = true
  loadError.value = ''
  try {
    const list = await api.gofunctions.list(currentProject)
    if (request !== functionsRequest || currentProject !== props.projectId) return
    functions.value = list
    const available = list.filter((fn) => fn.published && fn.activeVersion > 0)
    if (!available.some((fn) => fn.name === form.funcFile)) {
      // 创建：默认选第一个可用函数。编辑：原函数已不可用时清空，要求用户显式重选，不静默换成别的函数。
      form.funcFile = isEdit.value ? '' : available[0]?.name || ''
      form.funcExport = isEdit.value ? '' : available[0]?.exports[0] || ''
    } else if (!currentExports.value.includes(form.funcExport)) {
      form.funcExport = isEdit.value ? '' : currentExports.value[0] || ''
    }
  } catch (error) {
    if (request !== functionsRequest || currentProject !== props.projectId) return
    functions.value = []
    // 编辑时保留原绑定：加载失败不代表函数不可用，重试成功后仍应是原函数（失败期间 canSave 为 false）。
    if (!isEdit.value) {
      form.funcFile = ''
      form.funcExport = ''
    }
    loadError.value = errorMessage(error, t('components.functionTriggerModal.loadFunctionsFailed'))
  } finally {
    if (request === functionsRequest) pending.value = false
  }
}
async function save() {
  if (!canSave.value) return
  const currentProject = props.projectId
  saving.value = true
  formError.value = ''
  try {
    const payload: FunctionTriggerInput = {
      kind: form.kind,
      target: form.kind === 'http' ? '' : form.target.trim(),
      events: eventsText.value.split(',').map((value) => value.trim()).filter(Boolean),
      funcFile: form.funcFile,
      funcExport: form.funcExport,
      filter: form.filter?.trim() || '',
      enabled: form.enabled
    }
    form.events = payload.events
    form.target = payload.target
    if (props.trigger) {
      await api.triggers.patch(currentProject, props.trigger.id, payload)
    } else {
      await api.triggers.create(currentProject, payload)
    }
    if (currentProject !== props.projectId) return
    toast.success(t(isEdit.value ? 'components.functionTriggerModal.savedEdit' : 'components.functionTriggerModal.saved'))
    emit('saved')
    emit('update:open', false)
  } catch (error) {
    formError.value = errorMessage(error, t('components.functionTriggerModal.saveFailed'))
  } finally {
    saving.value = false
  }
}

watch(
  // 只跟踪被编辑对象的 id：父页刷新列表换了同一条的新对象时，不应冲掉用户正在填的内容
  () => [props.open, props.projectId, props.trigger?.id],
  ([open]) => {
    functionsRequest++
    if (!open) return
    resetForm()
    if (props.trigger) fillForm(props.trigger)
    functions.value = []
    loadError.value = ''
    void loadFunctions()
  },
  { immediate: true }
)
</script>
