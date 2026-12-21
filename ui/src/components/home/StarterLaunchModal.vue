<template>
  <SbModal
    :open="open"
    :title="t('components.starter.modalTitle')"
    :description="template ? t(template.descKey) : undefined"
    :ok-text="t('components.starter.start')"
    :confirm-loading="launching"
    :ok-button-props="{ disabled: !canSubmit }"
    @ok="submit"
    @update:open="emit('update:open', $event)"
  >
    <FieldGroup>
      <TextField id="starter-project-name" v-model="name" maxlength="128" :label="t('components.createProject.name')" :error="nameError" :aria-invalid="nameError ? true : undefined" @keydown.enter="submit" />
      <SelectField id="starter-project-engine" v-model="engine" :label="t('components.createProject.engine')" :hint="t('components.createProject.engineHint')" class="w-full" :options="engineOptions" />
    </FieldGroup>

    <p class="mt-4 mb-0 text-xs leading-5 text-muted-foreground" data-starter-notice>{{ t('components.starter.newProjectNotice') }}</p>

    <details v-if="template" class="mt-3 rounded-lg border border-border bg-muted/40 px-3 py-2" data-starter-preview>
      <summary class="cursor-pointer text-xs font-medium text-foreground">{{ t('components.starter.previewPrompt') }}</summary>
      <pre class="mt-2 mb-0 max-h-48 overflow-auto text-xs leading-5 whitespace-pre-wrap text-text-secondary">{{ previewText }}</pre>
    </details>
  </SbModal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { FieldGroup } from '@/components/ui/field'
import SbModal from '@/components/modal/SbModal.vue'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { findStarterTemplate } from '@/constants/starter-prompts'
import { validateProjectName } from '@/utils/project-id'

const props = defineProps<{
  open: boolean
  templateId: string
  launching?: boolean
  /** 从登录续跑恢复时预填的项目名 / 引擎。 */
  initialName?: string
  initialEngine?: 'duckdb' | 'sqlite'
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  confirm: [payload: { name: string; engine: 'duckdb' | 'sqlite' }]
}>()

const { t } = useI18n()

const template = computed(() => findStarterTemplate(props.templateId))
const name = ref('')
const engine = ref<'duckdb' | 'sqlite'>('duckdb')
const engineOptions = [{ value: 'duckdb', label: 'DuckDB' }, { value: 'sqlite', label: 'SQLite' }]

/** 预览里的项目上下文占位：真实 ID 在创建后才知道。 */
const previewText = computed(() => {
  const tpl = template.value
  if (!tpl) return ''
  return t(tpl.promptKey, { projectId: '…', siteBaseUrl: '…', publishable: '…' })
})

const nameError = computed(() => validateProjectName(name.value, t))

const canSubmit = computed(() => !!template.value && name.value.trim().length > 0 && !nameError.value && !props.launching)

watch(
  () => [props.open, props.templateId] as const,
  ([open]) => {
    if (!open) return
    name.value = props.initialName?.trim() || (template.value ? t(template.value.titleKey) : '')
    engine.value = props.initialEngine === 'sqlite' ? 'sqlite' : 'duckdb'
  },
  { immediate: true }
)

function submit() {
  if (!canSubmit.value) return
  emit('confirm', { name: name.value.trim(), engine: engine.value })
}
</script>
