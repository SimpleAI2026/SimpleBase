// fix-agent-skill-rejection-and-plan-output F2：plan 决策转换对齐后端字段（evidence / summary+next / confirm.* / need_summary）。
import { describe, expect, it } from 'vitest'
import { fromAgentTagInput, toAgentPlanDecision, toAgentProgress, toAgentTag } from '@/services/converters/agent'

describe('toAgentPlanDecision', () => {
  it('映射后端 snake_case 字段，不再读不存在的 note / reasons / should_summarize', () => {
    const d = toAgentPlanDecision({
      action: 'update', goal: '核对', complexity: 'complex',
      steps: [{ id: 's1', title: 'schema', status: 'done', evidence: 'sql exec ok' }],
      dispatches: [{ ref: 'd1', target_kind: 'agent', target_id: 'a1', message: 'm', depends_on: [], context_from: [], risk: 'write' }],
      confirm: { required: true, reason: '包含破坏性操作（本轮包含 3 个任务）', question: '发布到哪个环境？', options: ['测试', '生产'], editable: false },
      progress: { percent: 50, summary: '一半', next: '发布站点' },
      findings: ['f1'], unknowns: [], need_summary: true
    })
    expect(d.steps[0]).toEqual({ id: 's1', title: 'schema', status: 'done', note: 'sql exec ok' })
    expect(d.confirm).toEqual({ required: true, reason: '包含破坏性操作（本轮包含 3 个任务）', reasons: ['包含破坏性操作', '本轮包含 3 个任务'], question: '发布到哪个环境？', options: ['测试', '生产'], editable: false })
    expect(d.progress).toEqual({ percent: 50, note: '一半\n发布站点' })
    expect(d.shouldSummarize).toBe(true)
    expect(d).not.toHaveProperty('shouldContinue')
    expect(d).not.toHaveProperty('sources')
  })

  it('editable 缺省为 true，空字段兜底', () => {
    const d = toAgentPlanDecision({ action: 'create' })
    expect(d.confirm.editable).toBe(true)
    expect(d.confirm.reasons).toEqual([])
    expect(d.progress).toEqual({ percent: 0, note: '' })
  })

  it('progress 帧 → AgentProgressEvent', () => {
    expect(toAgentProgress({ percent: 75, summary: 's', steps: [{ id: 's1', title: 't', status: 'in_progress' }] }, 'turn-9')).toEqual({
      turnId: 'turn-9', percent: 75, summary: 's', steps: [{ id: 's1', title: 't', status: 'in_progress', note: '' }]
    })
  })
})

describe('标签配置的再规划预算', () => {
  it('读写 max_replans 往返一致，缺省为 undefined', () => {
    const tag = toAgentTag({ id: 't1', name: 'g', agent_ids: [], prompts: [], max_replans: 3, version: 1 })
    expect(tag.maxReplans).toBe(3)
    expect(fromAgentTagInput({ agentIds: [], prompts: [], maxReplans: 0 })).toMatchObject({ max_replans: 0 })
    const noBudget = toAgentTag({ id: 't2', name: 'g2', agent_ids: [], prompts: [], version: 1 })
    expect(noBudget.maxReplans).toBeUndefined()
    expect(fromAgentTagInput({ agentIds: [], prompts: [] })).not.toHaveProperty('max_replans')
  })
})
