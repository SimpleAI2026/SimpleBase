// agent-collab-plan.ts — 协作轮次的 Plan 应用与确认层。
//
// 从 useAgentCollaboration 拆出（A-01）：applyPlan（plan 帧落任务与整轮确认栅栏）、
// plan_confirmation 帧应用、confirmPlan（批准 / 编辑后批准 / 拒绝整轮）。
// 共享状态经 createCollabPlan(deps) 注入；任务与气泡操作复用 agent-collab-events。
//
// 调用架构：useAgentCollaboration → createCollabPlan → agent-collab-events 的注入函数。
import type { Ref } from 'vue'
import { api } from '@/services/api'
import type { AgentPlanDecision, AgentPlanEdit, AgentPlanEvent, AgentProgressEvent, AgentTask, AgentTurn, ChatMsg } from '@/services/types'
import type { PendingPlan, TaskRuntime } from './agent-collab-events'

export interface CollabPlanDeps {
  turn: Ref<AgentTurn | null>
  pendingPlan: Ref<PendingPlan | null>
  running: Ref<boolean>
  confirmingPlan: Ref<boolean>
  projectId: () => string
  onError?: (e: unknown) => void
  ensureTurnContainer: (turnId: string) => void
  ensureRuntime: (task: AgentTask) => TaskRuntime
  ensureBubble: (task: AgentTask) => ChatMsg
  syncTasks: (list: AgentTask[]) => void
  /** 断开当前连接（由 useAgentCollaboration 提供）。 */
  detach: () => void
  /** 从指定序号续接（由 useAgentCollaboration 提供）。 */
  attach: (turnId: string, after: number) => void
  /** 轮次结束后刷新会话消息（由 useAgentCollaboration 提供）。 */
  reloadMessages: () => void
}

/** 建立计划与确认层；函数语义与拆分前逐字一致。 */
export function createCollabPlan(deps: CollabPlanDeps) {
  const { turn, pendingPlan, running } = deps
  void deps.reloadMessages

  /** plan 帧：落任务列表并维护整轮确认栅栏（awaiting_plan_confirm）。 */
  function applyPlan(ev: AgentPlanEvent): void {
    deps.ensureTurnContainer(ev.turnId)
    const current = turn.value!
    if (!current.id) current.id = ev.turnId
    // 来自执行中助手的 plan 帧（带 taskId）只更新进度与步骤：任务列表与状态由引擎的 task 帧决定。
    if (ev.taskId) {
      if (current.plan) {
        current.plan.decision = {
          ...current.plan.decision,
          steps: ev.decision.steps.length ? ev.decision.steps : current.plan.decision.steps,
          progress: ev.decision.progress,
          findings: ev.decision.findings,
          unknowns: ev.decision.unknowns
        }
      }
      return
    }
    const previous = current.tasks
    current.plan = {
      version: current.plan?.version ?? 0,
      decision: ev.decision,
      confirmState: ev.confirmRequired ? 'required' : '',
      replans: current.plan?.replans ?? 0
    }
    if (ev.confirmRequired) {
      current.status = 'awaiting_plan_confirm'
      pendingPlan.value = { turnId: current.id, decision: ev.decision }
      running.value = false
    } else {
      pendingPlan.value = null
      if (current.status === 'awaiting_plan_confirm') current.status = 'running'
    }
    if (!ev.decision.dispatches.length && (ev.decision.action === 'update' || ev.decision.action === 'complete')) return
    current.tasks = ev.decision.dispatches.map((dispatch, index) => {
      const old = previous.find((task) => task.ref === dispatch.ref)
      if (old?.status === 'completed') return old
      const task: AgentTask = {
        id: `${current.id}-${dispatch.ref}`,
        turnId: current.id,
        seq: index + 1,
        ref: dispatch.ref,
        targetKind: dispatch.targetKind,
        targetId: dispatch.targetId,
        instruction: dispatch.message,
        status: 'pending',
        attempt: 0,
        dependsOn: dispatch.dependsOn,
        contextFrom: dispatch.contextFrom,
        stepId: dispatch.stepId,
        risk: dispatch.risk,
        expectedOutput: dispatch.expectedOutput,
        version: 0,
        createdAt: new Date().toISOString()
      }
      deps.ensureRuntime(task)
      if (task.targetKind === 'agent') deps.ensureBubble(task)
      return task
    })
  }

  /** progress 帧：任务完成后引擎归约的进度（百分比、摘要、步骤状态），不依赖助手是否调用 plan update。 */
  function applyProgress(ev: AgentProgressEvent): void {
    if (ev.turnId) deps.ensureTurnContainer(ev.turnId)
    const current = turn.value
    if (!current) return
    if (!current.plan) {
      current.plan = { version: 0, decision: emptyDecision(), confirmState: '', replans: 0 }
    }
    const decision = current.plan.decision
    const byId = new Map(ev.steps.map((step) => [step.id, step] as const))
    current.plan.decision = {
      ...decision,
      steps: decision.steps.map((step) => {
        const reduced = byId.get(step.id)
        return reduced && reduced.status && reduced.status !== 'pending' ? { ...step, status: reduced.status, note: reduced.note || step.note } : step
      }),
      progress: { percent: ev.percent, note: ev.summary || decision.progress.note }
    }
  }

  /** plan_confirmation 帧：required 时暂停轮次并记录待确认决策。 */
  function applyPlanConfirmation(ev: { turnId?: string; state: string; edited: boolean; version?: number }): void {
    if (ev.turnId) deps.ensureTurnContainer(ev.turnId)
    if (ev.state === 'required') {
      running.value = false
      if (turn.value) {
        turn.value.status = 'awaiting_plan_confirm'
        if (turn.value.plan) {
          turn.value.plan.confirmState = 'required'
          pendingPlan.value = { turnId: turn.value.id, decision: turn.value.plan.decision }
        }
      }
    } else {
      pendingPlan.value = null
      if (turn.value?.plan) turn.value.plan.confirmState = ev.state
    }
  }

  /** 批准 / 编辑后批准 / 拒绝整轮 Plan；与单次工具确认完全分离。 */
  async function confirmPlan(approve: boolean, edits: AgentPlanEdit[] = []): Promise<void> {
    const current = turn.value
    const projectId = deps.projectId()
    if (!current || !projectId || deps.confirmingPlan.value) return
    deps.confirmingPlan.value = true
    deps.detach()
    try {
      const fresh = await api.agentTurns.confirmPlan(projectId, current.id, {
        approve, edits, expectedVersion: current.version
      })
      turn.value = fresh
      deps.syncTasks(fresh.tasks)
      pendingPlan.value = fresh.status === 'awaiting_plan_confirm' && fresh.plan
        ? { turnId: fresh.id, decision: fresh.plan.decision }
        : null
      if (fresh.status === 'running') deps.attach(fresh.id, fresh.lastEventSeq)
    } catch (e) {
      deps.onError?.(e)
    } finally {
      deps.confirmingPlan.value = false
    }
  }

  return { applyPlan, applyProgress, applyPlanConfirmation, confirmPlan }
}
function emptyDecision(): AgentPlanDecision {
  return {
    action: 'create', goal: '', complexity: '', steps: [], dispatches: [],
    confirm: { required: false, reason: '', reasons: [], question: '', options: [], editable: true },
    progress: { percent: 0, note: '' }, findings: [], unknowns: [], shouldSummarize: false
  }
}


/** 协作 Plan 应用与确认层的返回类型。 */
export type CollabPlan = ReturnType<typeof createCollabPlan>
