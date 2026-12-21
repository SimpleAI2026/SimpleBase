<template>
  <!-- 运行能力提示：版本不匹配 / 已确认不可用 / 状态未知（可重试）。
       「状态未知」不是「引擎不可用」：探测失败只说明无法判断，不阻断发送。 -->
  <div v-if="versionMismatch || unavailable || unknown" class="flex flex-col gap-2">
    <p
      v-if="versionMismatch"
      class="rounded-xl border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive"
      data-agent-version-mismatch
    >
      {{ t('components.agentRun.versionMismatch') }}
    </p>
    <p
      v-else-if="unavailable"
      class="rounded-xl border border-warning/40 bg-warning/5 p-3 text-sm text-warning"
      :data-agent-engine-unavailable="detail || 'unavailable'"
    >
      {{ unavailableText }}
    </p>
    <p
      v-else-if="unknown"
      class="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-muted/40 p-3 text-sm text-muted-foreground"
      data-agent-engine-unknown
    >
      <span class="min-w-0 flex-1">{{ t('components.agentRun.engineStatusUnknown') }}</span>
      <Button variant="outline" size="sm" :disabled="pending" data-agent-engine-retry @click="emit('reload')">
        {{ t('components.agentRun.engineStatusRetry') }}
      </Button>
    </p>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentCapabilityNotice：云助手四页共用的运行能力提示。
 *
 * - versionMismatch：前后端 SSE 协议不一致，必须明确失败；
 * - unavailable：服务端成功响应并确认不可用（未启用 / 内核缺失），文案按 acpDetail 区分；
 * - unknown：探测请求失败，只说明状态未知，给出重试入口且不禁用发送。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'

const props = withDefaults(
  defineProps<{
    versionMismatch?: boolean
    /** 已确认不可用。 */
    unavailable?: boolean
    /** 尚未成功探测。 */
    unknown?: boolean
    /** 后端 acp_detail：disabled / executor_injected / 探活失败原文。 */
    detail?: string
    /** 是否还在探测（重试按钮 pending）。 */
    pending?: boolean
  }>(),
  { versionMismatch: false, unavailable: false, unknown: false, detail: '', pending: false }
)

const emit = defineEmits<{ reload: [] }>()
const { t } = useI18n()

const unavailableText = computed(() => {
  if (props.detail === 'disabled') return t('components.agentRun.engineDisabled')
  return t('components.agentRun.engineUnavailable')
})
</script>
