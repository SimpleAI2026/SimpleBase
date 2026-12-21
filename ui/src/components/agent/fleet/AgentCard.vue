<template>
  <!-- 助手卡片：只保留标签（模块 / 身份 / 内核 / 状态）、描述与运行 / 设置按钮。 -->
  <Card size="sm" class="flex min-w-0 flex-col" :data-agent-id="agent.agentId">
    <CardHeader class="pb-2">
      <CardTitle class="flex items-center gap-2 text-sm">
        <component :is="iconForAgentModule(agent.module)" class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span class="min-w-0 truncate">{{ agent.name }}</span>
      </CardTitle>
      <CardDescription class="flex flex-wrap items-center gap-1.5 text-xs">
        <Badge variant="outline" class="text-xs">{{ agent.module || '-' }}</Badge>
        <Badge :variant="agent.identityMode === 'autonomous' ? 'secondary' : 'outline'" class="text-xs">
          {{ identityLabel }}
        </Badge>
        <Badge v-if="agent.framework" variant="outline" class="text-xs">{{ agent.framework }}</Badge>
        <Badge :variant="agent.enabled ? 'secondary' : 'outline'" class="text-xs">
          {{ agent.enabled ? t('status.ready') : t('common.disabled') }}
        </Badge>
      </CardDescription>
    </CardHeader>
    <CardContent v-if="agent.description" class="pt-0">
      <p class="line-clamp-2 text-xs text-muted-foreground">{{ agent.description }}</p>
    </CardContent>
    <CardFooter class="mt-auto flex flex-wrap items-center gap-2">
      <Button size="sm" :disabled="busy || runDisabled || !agent.enabled" data-agent-run @click="emit('run', agent)">
        <PlayIcon data-icon="inline-start" />
        {{ t('pages.agentFleet.runAction') }}
      </Button>
      <Button variant="outline" size="sm" data-agent-settings @click="emit('settings', agent)">
        <SettingsIcon data-icon="inline-start" />
        {{ t('pages.agentFleet.settingsAction') }}
      </Button>
    </CardFooter>
  </Card>
</template>

<script setup lang="ts">
/**
 * AgentCard：云助手「助手」页签里的单个助手卡。
 *
 * 展示身份模式 / 执行内核 / 就绪状态标签与描述，并给出「运行」「设置」两个入口。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { PlayIcon, SettingsIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { iconForAgentModule } from '@/components/nav-icons'
import type { FleetAgentRow } from '@/composables/useAgentFleet'

const props = defineProps<{
  agent: FleetAgentRow
  /** 正在发起运行（禁用按钮防重复提交）。 */
  busy?: boolean
  /** 运行能力明确不可用时禁用发起。 */
  runDisabled?: boolean
}>()

const emit = defineEmits<{
  run: [agent: FleetAgentRow]
  settings: [agent: FleetAgentRow]
}>()

const { t } = useI18n()

const identityLabel = computed(() =>
  props.agent.identityMode === 'autonomous'
    ? t('pages.agentFleet.identityAutonomous')
    : t('pages.agentFleet.identityDelegated')
)
</script>
