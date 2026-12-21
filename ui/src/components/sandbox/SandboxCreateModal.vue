<template>
  <SbModal
    :open="open"
    :title="t('components.sandboxCreate.title')"
    :description="t('components.sandboxCreate.description')"
    :confirm-loading="saving"
    :ok-button-props="{ disabled: !valid }"
    @update:open="$emit('update:open', $event)"
    @ok="save"
  >
    <FieldGroup class="py-3">
      <TextField id="sb-create-name" v-model="name" placeholder="etl-check" :label="t('components.sandboxCreate.nameLabel')" :error="nameInvalid ? t('components.sandboxCreate.nameInvalid') : ''" :aria-label="t('components.sandboxCreate.nameAria')" :aria-invalid="nameInvalid ? true : undefined" />
      <SelectField id="sb-create-image" v-model="image" :label="t('components.sandboxCreate.templateLabel')" class="w-full" :options="imageOptions" :aria-label="t('components.sandboxCreate.templateAria')" />
      <TextField id="sb-create-timeout" type="number" min="1" :max="timeoutMax" :label="t('components.sandboxCreate.timeoutLabel')" :error="timeoutInvalid ? t('components.sandboxCreate.timeoutInvalid', { max: timeoutMax }) : ''" :model-value="timeoutS" :aria-label="t('components.sandboxCreate.timeoutAria')" @update:model-value="(v) => (timeoutS = Number(v))" />
    </FieldGroup>
  </SbModal>
</template>
<script setup lang="ts">
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { api } from '../../services/api'
import type { SandboxCapabilities } from '../../services/types'
import { FieldGroup } from '@/components/ui/field'
import SbModal from '../modal/SbModal.vue'
import { pickDefaultImage, templateLabel } from './templates'
import { runAction } from '@/utils/action'

const SANDBOX_NAME_RE = /^[a-z0-9][a-z0-9-]{0,62}$/

const props = defineProps<{ open: boolean; projectId: string; capabilities: SandboxCapabilities | null }>()
const emit = defineEmits<{ 'update:open': [value: boolean]; saved: [] }>()

const { t } = useI18n()

const name = ref('')
const image = ref('')
const timeoutS = ref(300)
const saving = ref(false)

const nameInvalid = computed(() => Boolean(name.value) && !SANDBOX_NAME_RE.test(name.value))
const imageOptions = computed(() => (props.capabilities?.images || []).map((option) => ({ value: option, label: templateLabel(props.capabilities, option) })))
const timeoutMax = computed(() => props.capabilities?.timeoutMaxS || 3600)
const timeoutInvalid = computed(() => !Number.isInteger(timeoutS.value) || timeoutS.value < 1 || timeoutS.value > timeoutMax.value)

const valid = computed(() => !nameInvalid.value && !timeoutInvalid.value)

watch(() => props.open, (open) => {
  if (!open) return
  name.value = ''
  image.value = pickDefaultImage(props.capabilities)
  timeoutS.value = props.capabilities?.timeoutDefaultS || 300
})

async function save() {
  if (!valid.value || saving.value) return
  saving.value = true
  await runAction(async () => {
    await api.sandboxes.create(props.projectId, {
      name: name.value || undefined,
      templateId: image.value || undefined,
      timeoutS: timeoutS.value
    })
    emit('update:open', false)
    emit('saved')
    toast.success(t('components.sandboxCreate.created'))
  }, t('components.sandboxCreate.createFailed'))
    saving.value = false
}
</script>
