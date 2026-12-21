<template>
  <!-- 会话重命名：会话操作收进「⋯」菜单。 -->
  <SbModal
    :open="open"
    :title="t('pages.agents.renameThreadTitle')"
    :confirm-loading="saving"
    :ok-button-props="{ disabled: !modelValue.trim() }"
    @ok="emit('submit')"
    @update:open="(v: boolean) => emit('update:open', v)"
  >
    <FieldGroup>
      <TextField id="thread-rename" :model-value="modelValue" :label="t('pages.agents.renameThreadLabel')" :placeholder="t('pages.agents.renameThreadPlaceholder')" @update:model-value="(v: string | number) => emit('update:modelValue', String(v))" @keydown.enter="emit('submit')" />
    </FieldGroup>
  </SbModal>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { FieldGroup } from '@/components/ui/field'
import TextField from '@/components/TextField.vue'
import SbModal from '@/components/modal/SbModal.vue'

defineProps<{
  open: boolean
  /** 标题输入框的值（v-model）。 */
  modelValue: string
  saving?: boolean
}>()
const emit = defineEmits<{
  'update:open': [value: boolean]
  'update:modelValue': [value: string]
  submit: []
}>()
const { t } = useI18n()
</script>
