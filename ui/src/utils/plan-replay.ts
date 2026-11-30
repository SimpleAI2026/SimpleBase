// plan-replay.ts — Plan 决策的合并规则与从会话历史重放当前计划。
//
// 与后端 gocloudagent/plan 的 ReplayCall / mergeUpdate 同口径（用例一一对应）：
// create / replan 整份替换；update / complete 只合并步骤状态、进度、发现与未知项；
// 历史里失败的 plan 调用（is_error）不计入。

import type { AgentPlanDecision, AgentPlanStep, AgentToolCallCard } from '@/services/types'
import { toAgentPlanDecision } from '@/services/converters/agent'
import type { WireRecord } from '@/services/wire'

/** 步骤状态同义词 → 标准值（与 gocloudagent/plan 的 normalizeStepStatus 同表）。 */
const STEP_STATUS: Record<string, string> = {
  done: 'done', completed: 'done', complete: 'done', finished: 'done', ok: 'done',
  in_progress: 'in_progress', 'in-progress': 'in_progress', inprogress: 'in_progress', running: 'in_progress', active: 'in_progress', doing: 'in_progress', current: 'in_progress',
  pending: 'pending', todo: 'pending', not_started: 'pending', new: 'pending', upcoming: 'pending', queued: 'pending',
  blocked: 'blocked', failed: 'blocked', error: 'blocked', stuck: 'blocked',
  skipped: 'skipped', canceled: 'skipped', cancelled: 'skipped'
}

function statusOf(step: AgentPlanStep): string {
  const key = (step.status || '').trim().toLowerCase()
  return STEP_STATUS[key] ?? (key || 'pending')
}

/** 把一次 plan 决策叠加到既有计划上；没有既有计划时只接受 create / replan。 */
export function applyPlanDecision(prev: AgentPlanDecision | null, next: AgentPlanDecision): AgentPlanDecision | null {
  switch (next.action) {
    case 'create':
    case 'replan':
      return { ...next, steps: next.steps.map((step) => ({ ...step, status: statusOf(step) })) }
    case 'update':
    case 'complete': {
      if (!prev) return null
      const byId = new Map(prev.steps.map((step) => [step.id, step] as const))
      const steps = prev.steps.map((step) => {
        const upd = next.steps.find((candidate) => candidate.id === step.id)
        if (!upd) return step
        return {
          ...step,
          title: upd.title || step.title,
          status: statusOf(upd),
          note: upd.note || step.note
        }
      })
      for (const upd of next.steps) {
        if (!byId.has(upd.id)) steps.push({ ...upd, status: statusOf(upd) })
      }
      const complete = next.action === 'complete'
      if (complete) {
        for (const step of steps) {
          if (step.status === 'pending' || step.status === 'in_progress') step.status = 'done'
        }
      }
      const findings = [...prev.findings]
      for (const finding of next.findings) if (!findings.includes(finding)) findings.push(finding)
      return {
        ...prev,
        action: next.action,
        steps,
        progress: next.progress.percent || next.progress.note ? { ...next.progress } : complete ? { ...prev.progress, percent: 100 } : prev.progress,
        findings,
        unknowns: next.unknowns.length ? [...next.unknowns] : prev.unknowns
      }
    }
    default:
      return prev
  }
}

/** 解析一次 plan 调用的 arguments；不是合法对象时返回 null。 */
export function parsePlanArguments(args: unknown): AgentPlanDecision | null {
  let raw: unknown = args
  if (typeof raw !== 'string') return null
  const text = raw as string
  const start = text.indexOf('{')
  const end = text.lastIndexOf('}')
  if (start < 0 || end <= start) return null
  try {
    raw = JSON.parse(text.slice(start, end + 1)) as WireRecord
  } catch {
    return null
  }
  if (!raw || typeof raw !== 'object') return null
  return toAgentPlanDecision(raw as WireRecord)
}

/** 从消息（历史或实时气泡）里的 plan 工具卡片按顺序重放，得到当前计划；没有可用 create 时返回 null。 */
export function replayPlanDecisions(messages: { toolCalls?: AgentToolCallCard[] }[]): AgentPlanDecision | null {
  let plan: AgentPlanDecision | null = null
  for (const message of messages) {
    for (const card of message.toolCalls ?? []) {
      if (card.name !== 'plan' || failedCard(card)) continue
      const next = parsePlanArguments(card.arguments)
      if (!next) continue
      plan = applyPlanDecision(plan, next)
    }
  }
  return plan
}

function failedCard(card: AgentToolCallCard): boolean {
  if (card.is_error === true) return true
  const body = String(card.content ?? '').trim()
  return body.startsWith('{"error"') || body.startsWith('{"ok":false')
}
