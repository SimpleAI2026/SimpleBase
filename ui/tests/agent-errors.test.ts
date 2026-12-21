import { describe, expect, it } from 'vitest'
import { agentErrorText, agentRunFailureText } from '@/utils/agent-errors'
import { setI18nLocale } from '@/locales'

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

// C 组语义：带错误码的失败直接展示它自己的码，不再被「再规划次数已用完」盖掉；
// replan_* 只在计划级缺陷时出现，作为兜底分支保留可读文案。
describe('失败提示按 error_code 展示', () => {
  it('执行层错误码优先于兜底文案', () => {
    for (const code of ['subprocess_exit', 'acp_handshake_failed', 'acp_unavailable', 'run_timeout']) {
      const text = agentRunFailureText({ code, message: 'auto execution failed' })
      expect(text).not.toContain('auto execution failed')
      expect(text).toContain('运行失败')
    }
  })

  // 握手失败必须带出阶段与原因：只看「请检查实例配置」无法判断改什么。
  it('握手失败保留后端诊断原因', () => {
    const text = agentRunFailureText({
      code: 'acp_handshake_failed',
      message: 'Agent 握手失败 (initialize): acp: connection closed (stderr: env: node: No such file or directory)'
    })
    expect(text).toContain('initialize')
    expect(text).toContain('node: No such file or directory')
    // 前半句与 i18n 文案重复，只保留一次。
    expect(text.match(/握手失败/g)?.length).toBe(1)
  })

  it('护栏暂停保留触发工具与次数（实时 SSE 共用入口）', () => {
    const text = agentRunFailureText({
      code: 'guardrail_paused',
      message: '连续重复调用触发护栏，本轮已中止：重复调用 `mcp__runtime__get_goal` 8 次'
    })
    expect(text).toBe('运行失败: 已因护栏暂停：重复调用 `mcp__runtime__get_goal` 8 次')
  })

  it('旧护栏记录无诊断时只显示固定句，不出现空冒号', () => {
    for (const err of [
      { code: 'guardrail_paused', message: '连续重复调用触发护栏，本轮已中止' },
      { code: 'guardrail_paused' }
    ]) {
      expect(agentRunFailureText(err)).toBe('运行失败: 已因护栏暂停')
    }
  })

  it('护栏前缀后的自由文本不回显', () => {
    const text = agentRunFailureText({
      code: 'guardrail_paused',
      message: '连续重复调用触发护栏，本轮已中止：任意后端文本'
    })
    expect(text).toBe('运行失败: 已因护栏暂停')
  })

  it('英文固定句同样附带诊断片段', () => {
    setI18nLocale('en-US')
    try {
      const text = agentRunFailureText({
        code: 'guardrail_paused',
        message: '连续重复调用触发护栏，本轮已中止：重复调用 `mcp__runtime__get_goal` 8 次'
      })
      expect(text).toBe('Run failed: Paused by the guardrail：重复调用 `mcp__runtime__get_goal` 8 次')
    } finally {
      setI18nLocale('zh-CN')
    }
  })

  it('replan_budget_exhausted 与 replan_failed 有可读文案（兜底分支）', () => {
    expect(agentRunFailureText({ code: 'replan_budget_exhausted' })).toContain('再规划次数已用完')
    expect(agentRunFailureText({ code: 'replan_failed' })).toContain('重新规划本轮失败')
  })

  it('未知错误码回退后端原始 message', () => {
    expect(agentRunFailureText({ code: 'mystery_code', message: 'odd failure' })).toContain('odd failure')
  })
})
