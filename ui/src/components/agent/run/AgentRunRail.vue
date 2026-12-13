<template>
  <!-- 运行检查（右栏）：参与人 / 来源链路 / 运行环境 / 用量与护栏 / 关联历史。 -->
  <div class="flex flex-col gap-5 p-4">
    <section class="flex flex-col gap-2">
      <h3 class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.railPeople') }}</h3>
      <ul class="flex flex-col gap-1 text-sm">
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentRuns.initiator', { name: initiator }) }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentRuns.colAgent') }}</span>
          <span class="min-w-0 truncate">{{ agent?.name || '-' }}</span>
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-2">
      <h3 class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.railLinks') }}</h3>
      <ul class="flex flex-col gap-1 text-sm">
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentRuns.colSource') }}</span>
          <span>{{ sourceLabel(run?.source || '') }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('components.agentRun.railThread') }}</span>
          <span class="sb-mono min-w-0 truncate">{{ threadId || '-' }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('components.agentRun.railRunId') }}</span>
          <span class="sb-mono min-w-0 truncate">{{ run?.id || '-' }}</span>
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-2">
      <h3 class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.railRuntime') }}</h3>
      <ul class="flex flex-col gap-1 text-sm">
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentDetail.frameworkLabel') }}</span>
          <span class="sb-mono">{{ capabilities?.runtime || agent?.framework || '-' }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentDetail.modelLabel') }}</span>
          <span class="sb-mono min-w-0 truncate">{{ run?.model || '-' }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentDetail.identityLabel') }}</span>
          <span>{{ identityLabel }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('components.agentRun.railProtocol') }}</span>
          <span class="tabular-nums">{{ capabilities?.protocolVersion || '-' }}</span>
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-2">
      <h3 class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.usage') }}</h3>
      <ul class="flex flex-col gap-1 text-sm">
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentFleet.tokensIn', { n: '' }) }}</span>
          <span class="tabular-nums">{{ formatTokenCount(run?.promptTokens ?? 0) }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('pages.agentFleet.tokensOut', { n: '' }) }}</span>
          <span class="tabular-nums">{{ formatTokenCount(run?.completionTokens ?? 0) }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('components.agentRun.cachedTokens', { n: '' }) }}</span>
          <span class="tabular-nums">{{ formatTokenCount(run?.cachedTokens ?? 0) }}</span>
        </li>
        <li class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('components.agentRun.duration', { duration: '' }) }}</span>
          <span class="tabular-nums">{{ formatDuration(run?.durationMs ?? 0) }}</span>
        </li>
      </ul>
      <ul v-if="warnings.length" class="flex flex-col gap-1">
        <li
          v-for="(warning, index) in warnings"
          :key="index"
          class="flex items-center justify-between gap-2 text-xs text-warning"
        >
          <span class="min-w-0 truncate">{{ warning.tool || warning.kind }}</span>
          <span class="tabular-nums">{{ warning.count }}</span>
        </li>
      </ul>
      <p v-else class="text-xs text-muted-foreground">{{ t('components.agentRun.guardrailCount', { count: 0 }) }}</p>
    </section>

    <section v-if="history.length" class="flex flex-col gap-2">
      <h3 class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.railHistory') }}</h3>
      <ul class="flex flex-col gap-1 text-sm">
        <li v-for="item in history" :key="item.id" class="flex items-center justify-between gap-2">
          <span class="flex min-w-0 items-center gap-2">
            <span
              class="size-2 shrink-0 rounded-full"
              :class="item.status === 'failed' ? 'bg-destructive' : 'bg-success'"
              aria-hidden="true"
            />
            <span class="min-w-0 truncate">{{ item.title || item.id }}</span>
          </span>
          <span class="shrink-0 tabular-nums text-xs text-muted-foreground">{{ formatDuration(item.durationMs) }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentRunRail：运行工作台右栏的内省面板。
 *
 * 展示本次运行的参与人、来源链路、运行环境、用量与护栏，以及该助手的历史运行。
 * 只读面板：数据由页面传入，组件不发请求。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDuration, formatTokenCount, type AgentView, type CapabilityFlags, type GuardrailWarning, type RunView } from '@/components/agent/agent-view'

const props = withDefaults(
  defineProps<{
    run: RunView | null
    agent?: AgentView | null
    capabilities?: CapabilityFlags | null
    /** 护栏告警（重复调用等）。 */
    warnings?: GuardrailWarning[]
    /** 关联历史运行。 */
    history?: RunView[]
    /** 会话 id。 */
    threadId?: string
    /** 发起人显示名。 */
    initiatorName?: string
  }>(),
  { warnings: () => [], history: () => [], threadId: '', initiatorName: '' }
)

const { t } = useI18n()

const initiator = computed(() => props.initiatorName || props.run?.initiatorId || '-')

const identityLabel = computed(() =>
  props.agent?.identityMode === 'autonomous'
    ? t('pages.agentFleet.identityAutonomous')
    : t('pages.agentFleet.identityDelegated')
)

function sourceLabel(source: string): string {
  if (source === 'cron') return t('pages.agentRuns.sourceCron')
  if (source === 'trigger') return t('pages.agentRuns.sourceTrigger')
  if (source === 'collab') return t('pages.agentRuns.sourceCollab')
  if (source === 'manual') return t('pages.agentRuns.sourceManual')
  return '-'
}
</script>
