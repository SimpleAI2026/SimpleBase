// 文件说明：useAgentBuilder.ts — 助手新建 / 配置向导（components/agent/fleet/AgentBuilderModal.vue）的状态机。
//
// 用法 / 调用架构：
//   向导 5 步：身份 → 模型与指令 → 工具 / MCP → 护栏与并发 → 确认。
//   状态全部收在这里（表单 + 当前步 + 校验），弹窗只负责渲染与收集输入。
//   提交分两步：先 POST /agents（名称 / 模块 / 指令 / 工具 / 模型），
//   再 PATCH 身份模式与护栏阈值（updateAgentIdentityAndGuardrails）。
//
// 主要符号：useAgentBuilder / AgentBuilderStep / AgentBuilderForm
import { computed, reactive, ref } from 'vue'
import { api } from '@/services/api'
import type { AgentGuardrails, AgentIdentityMode, AgentModuleInfo } from '@/services/types'
import { DEFAULT_GUARDRAILS, type AgentView } from '@/components/agent/agent-view'

/** 向导步骤。 */
export type AgentBuilderStep = 'identity' | 'model' | 'tools' | 'guardrails' | 'confirm'

/** 向导步骤顺序（页面按它渲染步骤条）。 */
export const AGENT_BUILDER_STEPS: AgentBuilderStep[] = [
  'identity',
  'model',
  'tools',
  'guardrails',
  'confirm'
]

/** 向导表单。 */
export interface AgentBuilderForm {
  name: string
  module: string
  identityMode: AgentIdentityMode
  instruction: string
  model: string
  toolIds: string[]
  guardrails: AgentGuardrails
}

export interface UseAgentBuilderOptions {
  projectId: () => string
  /** 能力模块（决定可选工具与默认指令）。 */
  modules: () => AgentModuleInfo[]
  /** 模型候选。 */
  models: () => string[]
  /** 编辑模式的目标助手；为空表示新建。 */
  agent?: () => AgentView | null
}

function emptyForm(): AgentBuilderForm {
  return {
    name: '',
    module: '',
    identityMode: 'delegated',
    instruction: '',
    model: '',
    toolIds: [],
    guardrails: { ...DEFAULT_GUARDRAILS }
  }
}

/**
 * useAgentBuilder：向导状态机。
 *
 * - 每步一个校验函数，next() 在当前步不合法时不动；
 * - 编辑模式打开时把已有助手灌进表单；
 * - submit() 返回创建 / 更新后的助手 id，失败时返回 null（错误由页面提示）。
 */
export function useAgentBuilder(opts: UseAgentBuilderOptions) {
  const step = ref<AgentBuilderStep>('identity')
  const form = reactive<AgentBuilderForm>(emptyForm())
  const saving = ref(false)
  const error = ref('')

  const stepIndex = computed(() => AGENT_BUILDER_STEPS.indexOf(step.value))
  const isLastStep = computed(() => stepIndex.value === AGENT_BUILDER_STEPS.length - 1)
  const editing = computed(() => Boolean(opts.agent?.()))

  /** 当前模块的默认可用工具（工具步骤的勾选来源）。 */
  const availableTools = computed<string[]>(() => {
    const module = opts.modules().find((m) => m.id === form.module)
    return module?.default_tools ?? []
  })

  function reset(): void {
    Object.assign(form, emptyForm())
    step.value = 'identity'
    error.value = ''
  }

  /** 打开向导：编辑模式灌入已有助手，新建模式清空。 */
  function open(target?: AgentView | null): void {
    reset()
    const source = target ?? opts.agent?.() ?? null
    if (!source) return
    form.name = source.name
    form.module = source.module
    form.identityMode = source.identityMode
    form.instruction = source.description
    form.guardrails = { ...source.guardrails }
  }

  /** 当前步是否可以继续。 */
  function canNext(): boolean {
    if (step.value === 'identity') return form.name.trim().length > 0 && form.module.trim().length > 0
    if (step.value === 'model') return form.instruction.trim().length > 0
    return true
  }

  function next(): void {
    if (!canNext()) return
    const index = stepIndex.value
    if (index < AGENT_BUILDER_STEPS.length - 1) {
      step.value = AGENT_BUILDER_STEPS[index + 1]
    }
  }

  function prev(): void {
    const index = stepIndex.value
    if (index > 0) step.value = AGENT_BUILDER_STEPS[index - 1]
  }

  /** 工具勾选：在当前模块可用工具内切换。 */
  function toggleTool(toolId: string): void {
    const index = form.toolIds.indexOf(toolId)
    if (index >= 0) form.toolIds.splice(index, 1)
    else form.toolIds.push(toolId)
  }

  function setIdentityMode(mode: AgentIdentityMode): void {
    form.identityMode = mode
  }

  function setGuardrails(patch: Partial<AgentGuardrails>): void {
    form.guardrails = { ...form.guardrails, ...patch }
  }

  /**
   * 提交：先建 / 改助手主体，再单独 PATCH 身份模式与护栏。
   * 返回助手 id；失败返回 null 并写入 error。
   */
  async function submit(): Promise<string | null> {
    const projectId = opts.projectId()
    if (!projectId) return null
    saving.value = true
    error.value = ''
    try {
      const body = {
        name: form.name.trim(),
        module: form.module.trim(),
        description: form.instruction.trim(),
        system_prompt: form.instruction.trim(),
        tool_ids: [...form.toolIds],
        model_override: form.model
      }
      const target = opts.agent?.() ?? null
      const saved = target
        ? await api.agents.patch(projectId, target.id, body)
        : await api.agents.create(projectId, body)
      await api.agents.updateIdentityAndGuardrails(projectId, saved.id, {
        identityMode: form.identityMode,
        guardrails: form.guardrails
      })
      return saved.id
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e)
      return null
    } finally {
      saving.value = false
    }
  }

  return {
    step,
    form,
    saving,
    error,
    stepIndex,
    isLastStep,
    editing,
    availableTools,
    open,
    reset,
    canNext,
    next,
    prev,
    toggleTool,
    setIdentityMode,
    setGuardrails,
    submit
  }
}
