<template>
  <!-- 权限与护栏：身份模式 + 护栏阈值 + 并发上限。 -->
  <Card size="sm">
    <CardHeader class="border-b">
      <CardTitle class="text-sm">{{ t('pages.agentDetail.guardrailsLabel') }}</CardTitle>
      <CardDescription class="text-xs">
        {{ t('pages.agentDetail.guardrailsSummary', { warn: local.repeatWarn, pause: local.repeatPause, concurrency: local.maxConcurrency }) }}
      </CardDescription>
    </CardHeader>
    <CardContent class="flex flex-col gap-5 pt-4">
      <SelectField :label="t('pages.agentDetail.identityMode')" :hint="t('pages.agentDetail.identityHint')" :model-value="identityMode" :disabled="disabled" @update:model-value="onIdentity" id="sb-identity-mode" class="w-full sm:w-56" size="sm" :placeholder="t('pages.agentDetail.identityMode')" :options="identityOptions" />

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <TextField v-for="f in numberFields" :key="f.key" :id="f.id" type="number" min="1" :label="f.label" :hint="f.hint" :model-value="local[f.key]" :disabled="disabled" @update:model-value="setNumber(f.key, $event)" />
      </div>

      <div class="flex flex-wrap items-center gap-3">
        <Button size="sm" :disabled="disabled || saving" data-guardrail-save @click="submit">
          <Spinner v-if="saving" data-icon="inline-start" />
          {{ t('common.save') }}
        </Button>
        <p v-if="error" class="text-xs text-destructive">{{ error }}</p>
      </div>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
/**
 * AgentGuardrailsForm：身份模式与护栏阈值编辑。
 *
 * 只改身份模式与护栏（updateAgentIdentityAndGuardrails），其余助手配置在向导里改。
 * 委托型身份的权限取「助手权限 ∩ 发起人实时权限」，这里只展示语义说明。
 */
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { Spinner } from '@/components/ui/spinner'
import type { AgentGuardrails, AgentIdentityMode } from '@/services/types/agent'

const props = withDefaults(
  defineProps<{
    identityMode: AgentIdentityMode
    guardrails: AgentGuardrails
    saving?: boolean
    disabled?: boolean
    error?: string
  }>(),
  { saving: false, disabled: false, error: '' }
)

const emit = defineEmits<{
  save: [payload: { identityMode: AgentIdentityMode; guardrails: AgentGuardrails }]
}>()

const { t } = useI18n()

const local = reactive<AgentGuardrails>({ ...props.guardrails })
const localIdentity = ref<AgentIdentityMode>(props.identityMode)
const identityOptions = computed(() => [
  { value: 'autonomous', label: t('pages.agentFleet.identityAutonomous') },
  { value: 'delegated', label: t('pages.agentFleet.identityDelegated') }
])
const numberFields = computed(() => [
  { key: 'repeatWarn' as const, id: 'sb-guardrail-warn', label: t('pages.agentDetail.repeatWarn'), hint: '' },
  { key: 'repeatPause' as const, id: 'sb-guardrail-pause', label: t('pages.agentDetail.repeatPause'), hint: t('pages.agentDetail.repeatPauseHint') },
  { key: 'maxConcurrency' as const, id: 'sb-guardrail-concurrency', label: t('pages.agentDetail.maxConcurrency'), hint: t('pages.agentDetail.maxConcurrencyHint') },
  { key: 'idleTimeoutSeconds' as const, id: 'sb-guardrail-idle', label: t('pages.agentDetail.idleTimeout'), hint: t('pages.agentDetail.timeoutHint') },
  { key: 'hardTimeoutSeconds' as const, id: 'sb-guardrail-hard', label: t('pages.agentDetail.hardTimeout'), hint: '' }
])

watch(
  () => props.guardrails,
  (value) => {
    Object.assign(local, value)
  }
)
watch(
  () => props.identityMode,
  (value) => {
    localIdentity.value = value
  }
)

function setNumber(key: keyof AgentGuardrails, value: unknown): void {
  const n = Number(value)
  local[key] = Number.isFinite(n) && n > 0 ? Math.floor(n) : 0
}

function onIdentity(value: unknown): void {
  localIdentity.value = value === 'autonomous' ? 'autonomous' : 'delegated'
}

function submit(): void {
  emit('save', { identityMode: localIdentity.value, guardrails: { ...local } })
}
</script>
