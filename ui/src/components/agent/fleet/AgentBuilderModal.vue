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
        <TextField id="sb-builder-name" v-model="builder.form.name" :label="t('components.agentGroupMembers.agentName')" :placeholder="t('pages.agentFleet.builderNamePlaceholder')" />
        <SelectField :label="t('components.agentGroupMembers.agentModule')" :model-value="builder.form.module" @update:model-value="onModuleChange" id="sb-builder-module" class="w-full sm:w-72" size="sm" :placeholder="t('components.agentGroupMembers.agentModule')" :options="moduleOptions" />
        <SelectField :label="t('pages.agentDetail.identityMode')" :hint="t('pages.agentDetail.identityHint')" :model-value="builder.form.identityMode" @update:model-value="builder.setIdentityMode($event === 'autonomous' ? 'autonomous' : 'delegated')" id="sb-builder-identity" class="w-full sm:w-72" size="sm" :options="identityOptions" />
      </section>

      <!-- ② 模型与指令 -->
      <section v-else-if="builder.step.value === 'model'" class="flex flex-col gap-4">
        <SelectField :label="t('pages.agentDetail.model')" :model-value="builder.form.model" @update:model-value="builder.form.model = String($event ?? '')" id="sb-builder-model" class="w-full sm:w-72" size="sm" :placeholder="t('pages.agentDetail.model')" :options="modelOptions" />
        <div class="flex flex-col gap-2">
          <label class="text-sm font-medium" for="sb-builder-instruction">{{ t('pages.agentFleet.builderSystemPrompt') }}</label>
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
          <TextField v-for="f in guardrailFields" :key="f.key" :id="`sb-builder-${f.id}`" type="number" min="1" :label="f.label" :model-value="builder.form.guardrails[f.key]" @update:model-value="builder.setGuardrails({ [f.key]: Number($event) })" />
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
            <dt class="text-xs text-muted-foreground">{{ t('pages.agentFleet.builderSystemPrompt') }}</dt>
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
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import SbModal from '@/components/modal/SbModal.vue'
import AgentMcpToolTree from '@/components/agent/detail/AgentMcpToolTree.vue'
import { useAgentBuilder } from '@/composables/useAgentBuilder'
import { i18n, type LocaleCode } from '@/locales'
import { defaultAgentName } from '@/utils/agent-names'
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

const lastAutoName = ref('')

/** 打开时灌入目标助手（新建时清空）。 */
watch(
  () => [props.open, props.agent?.id],
  ([open]) => {
    lastAutoName.value = ''
    if (open) builder.open(props.agent)
  },
  // 弹窗可能一开始就以 open=true 挂载（父级直接渲染），此时也要灌入目标助手。
  { immediate: true }
)

const moduleOptions = computed(() => props.modules.map((item) => ({ value: item.id, label: moduleLabel(item) })))
const identityOptions = computed(() => [
  { value: 'autonomous', label: t('pages.agentFleet.identityAutonomous') },
  { value: 'delegated', label: t('pages.agentFleet.identityDelegated') }
])
const modelOptions = computed(() => props.models.map((item) => ({ value: item, label: item })))
const guardrailFields = computed(() => [
  { key: 'repeatWarn' as const, id: 'warn', label: t('pages.agentDetail.repeatWarn') },
  { key: 'repeatPause' as const, id: 'pause', label: t('pages.agentDetail.repeatPause') },
  { key: 'maxConcurrency' as const, id: 'concurrency', label: t('pages.agentDetail.maxConcurrency') },
  { key: 'idleTimeoutSeconds' as const, id: 'idle', label: t('pages.agentDetail.idleTimeout') },
  { key: 'hardTimeoutSeconds' as const, id: 'hard', label: t('pages.agentDetail.hardTimeout') }
])

function moduleLabel(item: AgentModuleInfo): string {
  const mapped = defaultAgentName(item.id, i18n.global.locale.value as LocaleCode)
  return mapped && mapped !== item.id ? mapped : item.name
}

function onModuleChange(value: unknown): void {
  const nextModule = String(value ?? '')
  builder.form.module = nextModule
  if (builder.editing.value || !nextModule) return
  if (!builder.form.name.trim() || builder.form.name === lastAutoName.value) {
    const mapped = defaultAgentName(nextModule, i18n.global.locale.value as LocaleCode)
    const fallback = props.modules.find((item) => item.id === nextModule)?.name ?? ''
    const nextName = mapped && mapped !== nextModule ? mapped : fallback || mapped
    if (nextName) {
      builder.form.name = nextName
      lastAutoName.value = nextName
    }
  }
}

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
