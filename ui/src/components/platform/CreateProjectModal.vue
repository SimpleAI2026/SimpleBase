<template>
  <SbModal
    :open="open"
    :title="t('components.createProject.title')"
    :confirm-loading="submitting"
    :ok-button-props="{ disabled: !canSubmit }"
    @ok="submit"
    @update:open="emit('update:open', $event)"
  >
    <p v-if="quotaApplies" class="mb-4 text-sm text-muted-foreground" data-project-quota>
      {{ t(quotaExceeded ? 'components.createProject.quotaExceeded' : 'components.createProject.quotaUsage', { used: quotaUsed, limit: USER_PROJECT_LIMIT }) }}
    </p>
    <FieldGroup>
      <TextField id="project-name" v-model="name" :label="t('components.createProject.name')" :placeholder="t('components.createProject.namePlaceholder')" maxlength="128" :error="nameError" :aria-invalid="nameError ? true : undefined" @keydown.enter="submit" />
      <TextField id="project-id" v-model="customId" :label="t('components.createProject.projectId')" :placeholder="t('components.createProject.projectIdPlaceholder')" class="font-mono" maxlength="8" :hint="idError || t('components.createProject.projectIdHint')" :aria-invalid="idError ? true : undefined" @keydown.enter="submit" />
      <SelectField v-model="engine" id="project-engine" class="w-full" data-project-engine :label="t('components.createProject.engine')" :hint="t('components.createProject.engineHint')" :options="engineOptions" />
    </FieldGroup>
  </SbModal>
</template>

<script setup lang="ts">
import { isProjectQuotaExceeded } from '@/utils/api-errors'
import { errorMessage } from '@/utils/format'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { FieldGroup } from '@/components/ui/field'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { api } from '@/services/api'
import type { ProjectItem } from '@/services/types'
import SbModal from '@/components/modal/SbModal.vue'
import { USER_PROJECT_LIMIT, useProjectQuota } from '@/composables/useProjectQuota'
import { validateProjectName } from '@/utils/project-id'

const PROJECT_ID_RE = /^[A-Za-z0-9-]{8}$/

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  created: [project: ProjectItem]
}>()

const { t } = useI18n()
const {
  applies: quotaApplies,
  used: quotaUsed,
  quotaExceeded,
  canCreateProject,
  refresh
} = useProjectQuota()

const name = ref('')
const customId = ref('')
const engine = ref<'duckdb' | 'sqlite'>('duckdb')
const engineOptions = [
  { value: 'duckdb', label: 'DuckDB' },
  { value: 'sqlite', label: 'SQLite' }
]
const submitting = ref(false)

const nameError = computed(() => validateProjectName(name.value, t))

const idError = computed(() => {
  const id = customId.value.trim()
  if (!id) return ''
  if (!PROJECT_ID_RE.test(id)) return t('components.createProject.projectIdInvalid')
  return ''
})

const canSubmit = computed(() => canCreateProject.value && name.value.trim().length > 0 && !nameError.value && !idError.value)

watch(
  () => props.open,
  (v) => {
    if (v) {
      name.value = ''
      customId.value = ''
      engine.value = 'duckdb'
      submitting.value = false
    }
  }
)

async function submit() {
  if (!canSubmit.value) {
    if (quotaExceeded.value) {
      toast.warning(t('components.createProject.quotaExceeded', { used: quotaUsed.value, limit: USER_PROJECT_LIMIT }))
    } else if (!name.value.trim()) {
      toast.warning(t('components.createProject.nameRequired'))
    }
    return
  }
  submitting.value = true
  try {
    const created = await api.projects.create({
      name: name.value.trim(),
      id: customId.value.trim() || undefined,
      engine: engine.value
    })
    await refresh()
    toast.success(t('components.createProject.created', { name: created.name || created.id }))
    emit('created', created)
    emit('update:open', false)
  } catch (e) {
    if (isProjectQuotaExceeded(e)) {
      await refresh()
      toast.error(t('components.createProject.quotaExceeded', { used: quotaUsed.value, limit: USER_PROJECT_LIMIT }))
    } else {
      toast.error(errorMessage(e, t('components.createProject.createFailed')))
    }
  } finally {
    submitting.value = false
  }
}
</script>
