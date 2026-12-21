<template>
  <SbModal
    :open="open"
    :title="t('pages.agentFleet.launchTitle')"
    :description="t('pages.agentFleet.launchDesc')"
    hide-footer
    @update:open="emit('update:open', $event)"
  >
    <div class="flex flex-col gap-4">
      <Textarea
        :model-value="modelValue"
        :rows="4"
        :placeholder="t('pages.agentFleet.launchPlaceholder')"
        @update:model-value="emit('update:modelValue', String($event))"
      />
      <p v-if="error" class="text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <Button variant="outline" size="sm" @click="emit('update:open', false)">{{ t('common.cancel') }}</Button>
        <Button size="sm" :disabled="launching" v-bind="confirmAttrs" @click="emit('confirm')">
          <Spinner v-if="launching" data-icon="inline-start" />
          {{ t('pages.agentFleet.launchConfirm') }}
        </Button>
      </div>
    </div>
  </SbModal>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import SbModal from '@/components/modal/SbModal.vue'

defineProps<{
  open: boolean
  modelValue: string
  error: string
  launching: boolean
  confirmAttrs?: Record<string, unknown>
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  'update:modelValue': [value: string]
  confirm: []
}>()

const { t } = useI18n()
</script>
