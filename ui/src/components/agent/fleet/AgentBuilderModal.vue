<template>
  <!-- 新建 / 配置助手向导：身份 → 模型与指令 → 工具与 MCP → 护栏与并发 → 确认。 -->
  <SbModal
    :open="open"
    :title="builder.editing.value ? t('pages.agentFleet.configure') : t('pages.agentFleet.newAgent')"
    :description="t('pages.agentFleet.subtitle')"
    :max-width="760"
    hide-footer
    @update:open="emit('update:open', $event)"
  >
    <div class="flex flex-col gap-5">
      <!-- 步骤条 -->
      <ol class="flex flex-wrap items-center gap-2 text-xs">
        <li
          v-for="(item, index) in stepLabels"
          :key="item.value"
          class="flex items-center gap-2"
          :class="index === builder.stepIndex.value ? 'text-foreground' : 'text-muted-foreground'"
        >
          <span
            class="flex size-5 items-center justify-center rounded-full border text-[11px]"
            :class="index <= builder.stepIndex.value ? 'border-primary bg-primary/10 text-primary' : 'border-border'"
          >
            {{ index + 1 }}
          </span>
          <span>{{ item.label }}</span>
          <span v-if="index < stepLabels.length - 1" aria-hidden="true">·</span>
        </li>
      </ol>

      <!-- ① 身份 -->
      <section v-if="builder.step.value === 'identity'" class="flex flex-col gap-4">
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-name">{{ t('components.agentGroupMembers.agentName') }}</label>
          <Input id="sb-builder-name" v-model="builder.form.name" :placeholder="t('pages.agentFleet.builderNamePlaceholder')" />
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-module">{{ t('components.agentGroupMembers.agentModule') }}</label>
          <Select :model-value="builder.form.module" @update:model-value="builder.form.module = String($event ?? '')">
            <SelectTrigger id="sb-builder-module" class="w-full sm:w-72" size="sm">
              <SelectValue :placeholder="t('components.agentGroupMembers.agentModule')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="item in modules" :key="item.id" :value="item.id">
                {{ item.name }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-identity">{{ t('pages.agentDetail.identityMode') }}</label>
          <Select :model-value="builder.form.identityMode" @update:model-value="builder.setIdentityMode($event === 'autonomous' ? 'autonomous' : 'delegated')">
            <SelectTrigger id="sb-builder-identity" class="w-full sm:w-72" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="autonomous">{{ t('pages.agentFleet.identityAutonomous') }}</SelectItem>
              <SelectItem value="delegated">{{ t('pages.agentFleet.identityDelegated') }}</SelectItem>
            </SelectContent>
          </Select>
          <p class="text-xs text-muted-foreground">{{ t('pages.agentDetail.identityHint') }}</p>
        </div>
      </section>

      <!-- ② 模型与指令 -->
      <section v-else-if="builder.step.value === 'model'" class="flex flex-col gap-4">
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-model">{{ t('pages.agentDetail.model') }}</label>
          <Select :model-value="builder.form.model" @update:model-value="builder.form.model = String($event ?? '')">
            <SelectTrigger id="sb-builder-model" class="w-full sm:w-72" size="sm">
              <SelectValue :placeholder="t('pages.agentDetail.model')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="item in models" :key="item" :value="item">{{ item }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-instruction">{{ t('components.agentGroupMembers.agentDesc') }}</label>
          <Textarea id="sb-builder-instruction" v-model="builder.form.instruction" :rows="6" :placeholder="t('pages.agentFleet.builderInstructionPlaceholder')" />
        </div>
      </section>

      <!-- ③ 工具与 MCP -->
      <section v-else-if="builder.step.value === 'tools'" class="flex flex-col gap-4">
        <div class="flex flex-col gap-2">
          <span class="text-sm font-medium">{{ t('pages.agentFleet.builderTools') }}</span>
          <p v-if="!builder.availableTools.value.length" class="text-sm text-muted-foreground">
            {{ t('pages.agentFleet.builderToolsEmpty') }}
          </p>
          <ul v-else class="flex flex-wrap gap-3">
            <li v-for="tool in builder.availableTools.value" :key="tool">
              <label class="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  class="size-3.5 accent-primary"
                  :checked="builder.form.toolIds.includes(tool)"
                  @change="builder.toggleTool(tool)"
                />
                <span class="sb-mono text-xs">{{ tool }}</span>
              </label>
            </li>
          </ul>
        </div>
        <div class="flex flex-col gap-2">
          <span class="text-sm font-medium">{{ t('pages.agentDetail.mcpTitle') }}</span>
          <AgentMcpToolTree :servers="mcpServers" :builtin="builtinServers" />
        </div>
      </section>

      <!-- ④ 护栏与并发 -->
      <section v-else-if="builder.step.value === 'guardrails'" class="flex flex-col gap-4">
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div class="flex flex-col gap-2">
            <label class="text-sm font-medium" for="sb-builder-warn">{{ t('pages.agentDetail.repeatWarn') }}</label>
            <Input id="sb-builder-warn" type="number" min="1" :model-value="builder.form.guardrails.repeatWarn" @update:model-value="builder.setGuardrails({ repeatWarn: Number($event) })" />
          </div>
          <div class="flex flex-col gap-2">
            <label class="text-sm font-medium" for="sb-builder-pause">{{ t('pages.agentDetail.repeatPause') }}</label>
            <Input id="sb-builder-pause" type="number" min="1" :model-value="builder.form.guardrails.repeatPause" @update:model-value="builder.setGuardrails({ repeatPause: Number($event) })" />
          </div>
          <div class="flex flex-col gap-2">
            <label class="text-sm font-medium" for="sb-builder-concurrency">{{ t('pages.agentDetail.maxConcurrency') }}</label>
            <Input id="sb-builder-concurrency" type="number" min="1" :model-value="builder.form.guardrails.maxConcurrency" @update:model-value="builder.setGuardrails({ maxConcurrency: Number($event) })" />
          </div>
          <div class="flex flex-col gap-2">
            <label class="text-sm font-medium" for="sb-builder-idle">{{ t('pages.agentDetail.idleTimeout') }}</label>
            <Input id="sb-builder-idle" type="number" min="1" :model-value="builder.form.guardrails.idleTimeoutSeconds" @update:model-value="builder.setGuardrails({ idleTimeoutSeconds: Number($event) })" />
          </div>
          <div class="flex flex-col gap-2">
            <label class="text-sm font-medium" for="sb-builder-hard">{{ t('pages.agentDetail.hardTimeout') }}</label>
            <Input id="sb-builder-hard" type="number" min="1" :model-value="builder.form.guardrails.hardTimeoutSeconds" @update:model-value="builder.setGuardrails({ hardTimeoutSeconds: Number($event) })" />
          </div>
        </div>
      </section>

      <!-- ⑤ 确认 -->
      <section v-else class="flex flex-col gap-3">
        <dl class="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
          <div class="flex flex-col gap-0.5">
            <dt class="text-xs text-muted-foreground">{{ t('components.agentGroupMembers.agentName') }}</dt>
            <dd>{{ builder.form.name || '-' }}</dd>
          </div>
          <div class="flex flex-col gap-0.5">
            <dt class="text-xs text-muted-foreground">{{ t('components.agentGroupMembers.agentModule') }}</dt>
            <dd>{{ builder.form.module || '-' }}</dd>
          </div>
          <div class="flex flex-col gap-0.5">
            <dt class="text-xs text-muted-foreground">{{ t('pages.agentDetail.identityMode') }}</dt>
            <dd>{{ builder.form.identityMode === 'autonomous' ? t('pages.agentFleet.identityAutonomous') : t('pages.agentFleet.identityDelegated') }}</dd>
          </div>
          <div class="flex flex-col gap-0.5">
            <dt class="text-xs text-muted-foreground">{{ t('pages.agentDetail.model') }}</dt>
            <dd class="sb-mono">{{ builder.form.model || '-' }}</dd>
          </div>
          <div class="flex flex-col gap-0.5 sm:col-span-2">
            <dt class="text-xs text-muted-foreground">{{ t('components.agentGroupMembers.agentDesc') }}</dt>
            <dd class="whitespace-pre-wrap text-xs">{{ builder.form.instruction || '-' }}</dd>
          </div>
        </dl>
        <p class="text-xs text-muted-foreground">{{ t('pages.agentFleet.builderConfirmFoot') }}</p>
      </section>

      <p v-if="builder.error.value" class="text-sm text-destructive">{{ builder.error.value }}</p>

      <div class="flex flex-wrap items-center justify-end gap-2">
        <Button variant="outline" size="sm" @click="emit('update:open', false)">{{ t('common.cancel') }}</Button>
        <Button v-if="builder.stepIndex.value > 0" variant="outline" size="sm" @click="builder.prev()">
          {{ t('components.tour.prev') }}
        </Button>
        <Button v-if="!builder.isLastStep.value" size="sm" :disabled="!builder.canNext()" data-builder-next @click="builder.next()">
          {{ t('components.tour.next') }}
        </Button>
        <Button v-else size="sm" :disabled="builder.saving.value" data-builder-submit @click="submit">
          <Spinner v-if="builder.saving.value" data-icon="inline-start" />
          {{ builder.editing.value ? t('common.save') : t('common.create') }}
        </Button>
      </div>
    </div>
  </SbModal>
</template>

<script setup lang="ts">
/**
 * AgentBuilderModal：助手新建 / 配置向导（5 步）。
 *
 * 状态与校验在 useAgentBuilder 里；本组件只渲染每一步的表单并转发提交。
 */
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import SbModal from '@/components/modal/SbModal.vue'
import AgentMcpToolTree from '@/components/agent/detail/AgentMcpToolTree.vue'
import { useAgentBuilder } from '@/composables/useAgentBuilder'
import type { AgentModuleInfo } from '@/services/types'
import type { McpBuiltinServer, McpServer } from '@/services/types/agent'
import type { AgentView } from '@/components/agent/agent-view'

const props = withDefaults(
  defineProps<{
    open: boolean
    projectId: string
    modules: AgentModuleInfo[]
    models: string[]
    /** 编辑模式的目标助手。 */
    agent?: AgentView | null
    mcpServers?: McpServer[]
    builtinServers?: McpBuiltinServer[]
  }>(),
  {
    agent: null,
    mcpServers: () => [],
    builtinServers: () => []
  }
)

const emit = defineEmits<{
  'update:open': [value: boolean]
  saved: [agentId: string]
}>()

const { t } = useI18n()

const builder = useAgentBuilder({
  projectId: () => props.projectId,
  modules: () => props.modules,
  models: () => props.models,
  agent: () => props.agent
})

/** 打开时灌入目标助手（新建时清空）。 */
watch(
  () => [props.open, props.agent?.id],
  ([open]) => {
    if (open) builder.open(props.agent)
  },
  // 弹窗可能一开始就以 open=true 挂载（父级直接渲染），此时也要灌入目标助手。
  { immediate: true }
)

const stepLabels = computed(() => [
  { value: 'identity', label: t('pages.agentDetail.identityMode') },
  { value: 'model', label: t('pages.agentDetail.model') },
  { value: 'tools', label: t('pages.agentDetail.mcpLabel') },
  { value: 'guardrails', label: t('pages.agentDetail.guardrailsLabel') },
  { value: 'confirm', label: t('common.ok') }
])

async function submit(): Promise<void> {
  const id = await builder.submit()
  if (id) {
    emit('saved', id)
    emit('update:open', false)
  }
}
</script>
