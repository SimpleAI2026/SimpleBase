// fix-agent-skill-rejection-and-plan-output B3/F1：与 Go 侧 ReplayCall / mergeUpdate 同口径的合并与重放。
import { describe, expect, it } from 'vitest'
import { applyPlanDecision, parsePlanArguments, replayPlanDecisions } from '@/utils/plan-replay'
import type { AgentPlanDecision } from '@/services/types'

function decision(patch: Partial<AgentPlanDecision>): AgentPlanDecision {
  return {
    action: 'create', goal: 'g', complexity: 'complex', steps: [], dispatches: [],
    confirm: { required: false, reason: '', reasons: [], question: '', options: [], editable: true },
    progress: { percent: 0, note: '' }, findings: [], unknowns: [], shouldSummarize: false,
    ...patch
  }
}

describe('plan-replay', () => {
  it('create / replan 替换；update 只合并步骤、进度、发现、未知项', () => {
    const created = decision({ goal: 'build app', steps: [{ id: 's1', title: 'schema', status: 'in_progress', note: '' }, { id: 's2', title: 'page', status: 'pending', note: '' }], dispatches: [{ ref: 'd1', targetKind: 'agent', targetId: 'a1', message: 'm', dependsOn: [], contextFrom: [], stepId: '', risk: '', expectedOutput: '' }] })
    const updated = applyPlanDecision(created, decision({ action: 'update', goal: '', steps: [{ id: 's1', title: '', status: 'done', note: 'sql ok' }], progress: { percent: 50, note: 'half' }, findings: ['learned'] }))
    expect(updated?.goal).toBe('build app')
    expect(updated?.steps.map((s) => [s.id, s.status, s.note])).toEqual([['s1', 'done', 'sql ok'], ['s2', 'pending', '']])
    expect(updated?.progress).toEqual({ percent: 50, note: 'half' })
    expect(updated?.findings).toEqual(['learned'])
    expect(updated?.dispatches).toHaveLength(1)
    expect(updated?.action).toBe('update')
    // 没有进度的 update 沿用旧进度；complete 把未完成步骤收尾并归 100%。
    const completed = applyPlanDecision(updated, decision({ action: 'complete' }))
    expect(completed?.steps.map((s) => s.status)).toEqual(['done', 'done'])
    expect(completed?.progress.percent).toBe(100)
    const replanned = applyPlanDecision(completed, decision({ action: 'replan', goal: 'new goal' }))
    expect(replanned?.goal).toBe('new goal')
    expect(replanned?.steps).toEqual([])
  })

  it('没有既有计划时忽略 update / complete；update 新增未知步骤会追加', () => {
    expect(applyPlanDecision(null, decision({ action: 'update' }))).toBeNull()
    const base = decision({ steps: [{ id: 's1', title: 'a', status: 'pending', note: '' }] })
    expect(applyPlanDecision(base, decision({ action: 'update', steps: [{ id: 's9', title: 'extra', status: 'done', note: '' }] }))?.steps.map((s) => s.id)).toEqual(['s1', 's9'])
  })

  it('历史重放按顺序叠加，失败的 plan 调用不计入', () => {
    const plan = replayPlanDecisions([
      { toolCalls: [{ name: 'plan', arguments: '{"action":"create","goal":"failed"}', content: '{"error":{"code":"invalid_plan"}}', is_error: true }] },
      { toolCalls: [{ name: 'simplebase', arguments: '{}', content: '{"ok":true}' }, { name: 'plan', arguments: '说明 {"action":"create","goal":"real","steps":[{"id":"s1","title":"a","status":"pending"}]}', content: '{"ok":true}' }] },
      { toolCalls: [{ name: 'plan', arguments: '{"action":"update","progress":{"percent":90}}', content: '{"ok":false}' }] },
      { toolCalls: [{ name: 'plan', arguments: '{"action":"update","steps":[{"id":"s1","status":"completed","evidence":"ok"}]}', content: '{"ok":true}' }] }
    ])
    expect(plan?.goal).toBe('real')
    expect(plan?.progress.percent).toBe(0)
    expect(plan?.steps[0]).toMatchObject({ id: 's1', status: 'done' })
    expect(replayPlanDecisions([{ toolCalls: [{ name: 'plan', arguments: 'not json' }] }])).toBeNull()
    expect(replayPlanDecisions([])).toBeNull()
  })

  it('parsePlanArguments 容忍代码块包裹与首尾杂文', () => {
    expect(parsePlanArguments('```json\n{"action":"create","goal":"x"}\n```')?.goal).toBe('x')
    expect(parsePlanArguments('no json here')).toBeNull()
    expect(parsePlanArguments('{"action":"create"')).toBeNull()
  })
})
