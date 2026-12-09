<template>
  <!-- AgentPlanCard：群轮次的 Plan 卡（planv6.8 §13.9）。
       头部：目标 + 复杂度徽标 + 进度；简单计划（simple 且未确认）默认折叠为单行摘要，
       展开后显示步骤（complex）/ 任务分工（目标、指令、依赖、风险、状态）与发现。
       与气泡区用虚线边框区分为「系统决策」；取消 / 确认在 Plan 弹窗与输入区，不堆在卡片里。 -->
  <div
    v-if="plan"
    class="rounded-lg border border-dashed border-border bg-muted/40 px-3 py-2"
    data-agent-plan-card
    :data-plan-action="plan.decision.action"
    :data-plan-collapsed="collapsed ? 'true' : 'false'"
  >
    <div class="flex flex-wrap items-start gap-x-2 gap-y-1">
      <button
        v-if="collapsible"
        type="button"
        class="flex min-w-0 flex-1 items-start gap-1 text-left"
        :aria-expanded="!collapsed"
        data-plan-toggle
        @click="toggle"
      >
        <ChevronRight
          class="mt-0.5 size-3.5 shrink-0 text-muted-foreground transition-transform"
          :class="collapsed ? '' : 'rotate-90'"
          aria-hidden="true"
        />
        <span class="min-w-0 truncate text-sm font-medium text-foreground" data-plan-goal>{{ goalText }}</span>
      </button>
      <h3 v-else class="min-w-0 flex-1 text-sm font-medium text-foreground" data-plan-goal>{{ goalText }}</h3>
      <Badge
        v-if="plan.decision.complexity === 'complex'"
        variant="outline"
        class="shrink-0 text-xs"
        data-plan-complexity="complex"
      >{{ t('components.agentWorkspace.planComplex') }}</Badge>
      <span v-if="tasks.length" class="shrink-0 text-xs text-muted-foreground" data-plan-progress-label>{{ progress.done }}/{{ progress.total }}</span>
      <span v-else class="shrink-0 text-xs text-muted-foreground" data-plan-progress-label>{{ percent }}%</span>
    </div>
    <div
      class="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-border"
      role="progressbar"
      aria-valuemin="0"
      aria-valuemax="100"
      :aria-valuenow="percent"
      :aria-label="t('components.agentWorkspace.planProgress')"
    >
      <div class="h-full rounded-full bg-primary transition-[width]" :style="{ width: `${percent}%` }" data-plan-progress-bar />
    </div>

    <template v-if="!collapsed">
      <p v-if="progressNote" class="mt-1 whitespace-pre-line text-xs text-muted-foreground" data-plan-summary>{{ progressNote }}</p>

      <ol v-if="showSteps" class="mt-2 flex flex-col gap-1" data-plan-steps>
        <li
          v-for="step in plan.decision.steps"
          :key="step.id"
          class="flex items-start gap-1.5 text-xs"
          :data-plan-step="step.id"
          :data-plan-step-status="stepStatus(step)"
        >
          <span class="mt-1 size-1.5 shrink-0 rounded-full" :class="dotClass(stepStatus(step))" aria-hidden="true" />
          <span class="shrink-0 font-medium">{{ step.title }}</span>
          <span v-if="step.note" class="min-w-0 truncate text-muted-foreground">{{ step.note }}</span>
        </li>
      </ol>

      <ol class="mt-2 flex flex-col gap-1" data-plan-tasks>
        <li
          v-for="(task, i) in tasks"
          :key="task.id"
          class="flex flex-wrap items-start gap-x-1.5 gap-y-0.5 text-xs"
          :data-dispatch-step="task.id"
          :data-dispatch-status="task.status"
        >
          <span
            class="mt-1 size-1.5 shrink-0 rounded-full"
            :class="dotClass(task.status)"
            :aria-label="t(`components.agentWorkspace.taskStatus.${task.status}`)"
          />
          <span class="min-w-0 flex-1 basis-40 break-words leading-relaxed">
            <span class="font-medium text-foreground">{{ i + 1 }}. </span>
            <span class="text-foreground">{{ labelOf(task) }}</span>
            <span class="text-muted-foreground">：{{ task.instruction }}</span>
            <span v-if="task.dependsOn.length" class="block text-xs text-muted-foreground">
              {{ task.dependsOn.join(' → ') }} → {{ task.ref || task.id }}
            </span>
          </span>
          <span v-if="task.risk" class="shrink-0 text-xs text-muted-foreground" :data-dispatch-risk="task.risk">
            {{ t(`components.agentWorkspace.risk.${task.risk}`) }}
          </span>
          <span class="shrink-0 text-xs text-muted-foreground">{{ t(`components.agentWorkspace.taskStatus.${task.status}`) }}</span>
          <button
            v-if="task.status === 'failed' || task.status === 'interrupted' || task.status === 'blocked'"
            type="button"
            class="shrink-0 text-xs text-primary hover:underline"
            :data-dispatch-retry="task.id"
            @click="emit('retry-task', task.id)"
          >{{ t('components.agentWorkspace.retryTask') }}</button>
        </li>
      </ol>

      <details v-if="plan.decision.findings.length" class="mt-2 text-xs text-muted-foreground" data-plan-findings>
        <summary class="cursor-pointer select-none">{{ t('components.agentWorkspace.planFindings') }}</summary>
        <ul class="mt-1 list-disc pl-5">
          <li v-for="(finding, i) in plan.decision.findings" :key="i">{{ finding }}</li>
        </ul>
      </details>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import type { AgentPlanSnapshot, AgentPlanStep, AgentTask } from '@/services/types'

const props = withDefaults(defineProps<{
  /** 轮次的 Plan 快照（栅栏决策 + 确认状态）；没有决策时不渲染。 */
  plan: AgentPlanSnapshot | null
  /** 本轮任务（任务状态是执行推进的事实来源）。 */
  tasks?: AgentTask[]
  /** agentId → 显示名（人被指派时用「需要你处理」）。 */
  names?: Record<string, string>
}>(), { tasks: () => [], names: () => ({}) })

const emit = defineEmits<{ (e: 'retry-task', taskId: string): void }>()

const { t } = useI18n()

const goalText = computed(() => props.plan?.decision.goal || t('components.agentWorkspace.dispatchTitle'))

const progress = computed(() => {
  const list = props.tasks ?? []
  return { done: list.filter((task) => task.status === 'completed').length, total: list.length }
})
/** 进度：有任务按完成数归约；单助手计划没有任务，取 Plan 自己记录的百分比。 */
const percent = computed(() => {
  if (progress.value.total) return Math.round((progress.value.done / progress.value.total) * 100)
  return Math.min(100, Math.max(0, Number(props.plan?.decision.progress.percent || 0)))
})
/** 进度摘要：优先 Plan 自带的 summary / next（多行），其次是任务计数。 */
const progressNote = computed(() => {
  const note = props.plan?.decision.progress.note?.trim()
  if (note) return note
  return progress.value.total ? t('components.agentWorkspace.planProgressCount', { done: progress.value.done, total: progress.value.total }) : ''
})
const showSteps = computed(() => props.plan?.decision.complexity === 'complex' && props.plan.decision.steps.length > 0)

/** 只有简单且无需确认的计划可折叠：复杂计划与待确认计划必须默认展开，避免藏起待办。 */
const collapsible = computed(() => {
  const snapshot = props.plan
  if (!snapshot) return false
  return snapshot.decision.complexity !== 'complex' && snapshot.confirmState !== 'required'
})

const collapsed = ref(collapsible.value)

// 计划变化时回到「按复杂度决定」的默认折叠状态。
watch(collapsible, (next) => {
  collapsed.value = next
}, { immediate: true })

function toggle(): void {
  collapsed.value = !collapsed.value
}

/** 步骤状态：Plan 记录的 done/in_progress/blocked/skipped 原样使用，否则按关联任务的完成度归约。 */
function stepStatus(step: AgentPlanStep): string {
  if (step.status && step.status !== 'pending') return step.status
  const linked = (props.tasks ?? []).filter((task) => task.stepId === step.id)
  if (!linked.length) return step.status || 'pending'
  if (linked.every((task) => task.status === 'completed')) return 'done'
  if (linked.some((task) => task.status === 'running')) return 'in_progress'
  return step.status || 'pending'
}

/** 任务目标显示名：助手名，或「需要你处理」。 */
function labelOf(task: AgentTask): string {
  if (task.targetKind === 'human') return t('components.agentWorkspace.humanTaskTitle')
  return props.names?.[task.targetId] || task.targetId
}

/** 状态点：完成=绿、执行中=主色、等人=琥珀、失败=红。 */
function dotClass(status: string): string {
  switch (status) {
    case 'completed':
    case 'done':
      return 'bg-emerald-500'
    case 'running':
    case 'in_progress':
      return 'bg-primary animate-pulse motion-reduce:animate-none'
    case 'waiting_human':
      return 'bg-amber-500'
    case 'failed':
    case 'blocked':
    case 'interrupted':
      return 'bg-destructive'
    default:
      return 'bg-muted-foreground/40'
  }
}
</script>
