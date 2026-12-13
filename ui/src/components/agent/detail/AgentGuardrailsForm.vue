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
      <div class="flex flex-col gap-2">
        <label class="text-sm font-medium" for="sb-identity-mode">{{ t('pages.agentDetail.identityMode') }}</label>
        <Select :model-value="identityMode" :disabled="disabled" @update:model-value="onIdentity">
          <SelectTrigger id="sb-identity-mode" class="w-full sm:w-56" size="sm">
            <SelectValue :placeholder="t('pages.agentDetail.identityMode')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="autonomous">{{ t('pages.agentFleet.identityAutonomous') }}</SelectItem>
            <SelectItem value="delegated">{{ t('pages.agentFleet.identityDelegated') }}</SelectItem>
          </SelectContent>
        </Select>
        <p class="text-xs text-muted-foreground">{{ t('pages.agentDetail.identityHint') }}</p>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-guardrail-warn">{{ t('pages.agentDetail.repeatWarn') }}</label>
          <Input id="sb-guardrail-warn" type="number" min="1" :model-value="local.repeatWarn" :disabled="disabled" @update:model-value="setNumber('repeatWarn', $event)" />
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-guardrail-pause">{{ t('pages.agentDetail.repeatPause') }}</label>
          <Input id="sb-guardrail-pause" type="number" min="1" :model-value="local.repeatPause" :disabled="disabled" @update:model-value="setNumber('repeatPause', $event)" />
          <p class="text-xs text-muted-foreground">{{ t('pages.agentDetail.repeatPauseHint') }}</p>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-guardrail-concurrency">{{ t('pages.agentDetail.maxConcurrency') }}</label>
          <Input id="sb-guardrail-concurrency" type="number" min="1" :model-value="local.maxConcurrency" :disabled="disabled" @update:model-value="setNumber('maxConcurrency', $event)" />
          <p class="text-xs text-muted-foreground">{{ t('pages.agentDetail.maxConcurrencyHint') }}</p>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-guardrail-idle">{{ t('pages.agentDetail.idleTimeout') }}</label>
          <Input id="sb-guardrail-idle" type="number" min="1" :model-value="local.idleTimeoutSeconds" :disabled="disabled" @update:model-value="setNumber('idleTimeoutSeconds', $event)" />
          <p class="text-xs text-muted-foreground">{{ t('pages.agentDetail.timeoutHint') }}</p>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-guardrail-hard">{{ t('pages.agentDetail.hardTimeout') }}</label>
          <Input id="sb-guardrail-hard" type="number" min="1" :model-value="local.hardTimeoutSeconds" :disabled="disabled" @update:model-value="setNumber('hardTimeoutSeconds', $event)" />
        </div>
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
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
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
