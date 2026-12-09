import { describe, expect, it } from 'vitest'
import { agentErrorText, agentRunFailureText } from '@/utils/agent-errors'

describe('agent-errors', () => {
  it('maps known codes to labels', () => {
    expect(agentErrorText({ code: 'llm_auth_failed' })).toContain('鉴权失败')
    expect(agentErrorText({ code: 'invalid_retry' })).toContain('无法重试')
    expect(agentErrorText({ code: 'agent_thread_busy' })).toContain('运行中')
    expect(agentErrorText({ code: 'human_policy_disabled' })).toContain('人工任务')
    expect(agentErrorText({ code: 'invalid_dispatch_graph' })).toContain('任务关系')
  })

  it('falls back to message or default', () => {
    expect(agentErrorText({ code: 'unknown_x', message: 'boom' })).toBe('boom')
    expect(agentErrorText({ code: 'unknown_x' }, 'fb')).toBe('fb')
    expect(agentErrorText(null, 'fb')).toBe('fb')
    expect(agentErrorText('llm_timeout')).toContain('超时')
  })
})

describe('agentRunFailureText 运行失败详情', () => {
  it('有具体错误时输出「运行失败: <详情>」', () => {
    // 已映射的错误码优先用 i18n 文案（后端 message 是固定中文，直接展示会破坏多语言）。
    expect(agentRunFailureText({ code: 'llm_auth_failed', message: '模型服务鉴权失败' })).toBe('运行失败: 模型服务鉴权失败，请检查 API Key')
    expect(agentRunFailureText({ code: 'unknown_x', message: 'boom' })).toBe('运行失败: boom')
    expect(agentRunFailureText({ message: 'upstream 401' })).toBe('运行失败: upstream 401')
  })

  it('区分 run 级超时与模型超时', () => {
    expect(agentRunFailureText({ code: 'run_timeout' })).toBe('运行失败: 任务运行超时，可继续')
    expect(agentRunFailureText({ code: 'llm_timeout' })).toBe('运行失败: 模型响应超时，请稍后重试')
  })

  it('无详情时回退错误码映射文案', () => {
    expect(agentRunFailureText({ code: 'llm_auth_failed' })).toBe('运行失败: 模型服务鉴权失败，请检查 API Key')
    // 占位 message（与笼统「运行失败」同文）不算详情，回退映射文案。
    expect(agentRunFailureText({ code: 'llm_timeout', message: '运行失败' })).toContain('超时')
    expect(agentRunFailureText({ code: 'llm_timeout', message: '运行失败' })).toMatch(/^运行失败: /)
  })

  it('详情与映射都缺失时只显示「运行失败」', () => {
    expect(agentRunFailureText({ code: 'unknown_x' })).toBe('运行失败')
    expect(agentRunFailureText({})).toBe('运行失败')
    expect(agentRunFailureText(null)).toBe('运行失败')
  })
})
