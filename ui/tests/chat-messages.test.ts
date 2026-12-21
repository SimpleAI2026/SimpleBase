import { describe, expect, it } from 'vitest'
import { toChatMessage } from '@/utils/chat-messages'
import type { AgentMessage } from '@/services/types'

function message(partial: Partial<AgentMessage>): AgentMessage {
  return { id: 'm1', role: 'assistant', content: '', created_at: '2026-11-30T00:00:00Z', ...partial }
}

describe('toChatMessage 失败消息还原', () => {
  it('已知错误码用 i18n 文案而非后端 message', () => {
    const msg = toChatMessage(message({ error_code: 'llm_auth_failed', error_message: '模型服务鉴权失败', run_status: 'failed' }))
    expect(msg.error).toBe('运行失败: 模型服务鉴权失败，请检查 API Key')
  })

  it('run_timeout 与 llm_timeout 文案不同，且都可继续', () => {
    const run = toChatMessage(message({ error_code: 'run_timeout', run_status: 'failed' }))
    expect(run.error).toBe('运行失败: 任务运行超时，可继续')
    expect(run.resumable).toBe(true)
    expect(run.toolCalls).toBeUndefined()
    const sub = toChatMessage(message({ error_code: 'run_timeout', error_message: '任务运行超时', run_status: 'failed', tool_calls: [{ id: 'c1', name: 't', arguments: '{}', status: 'running' }] as never }))
    expect(sub.toolCalls?.[0].status).toBe('timeout')
  })

  it('旧数据只有错误码时回退映射文案', () => {
    const msg = toChatMessage(message({ error_code: 'llm_auth_failed', run_status: 'failed' }))
    expect(msg.error).toBe('运行失败: 模型服务鉴权失败，请检查 API Key')
  })

  it('未知错误码且无详情时只显示「运行失败」', () => {
    const msg = toChatMessage(message({ error_code: 'unknown_x', run_status: 'failed' }))
    expect(msg.error).toBe('运行失败')
  })

  it('无错误时不设置 error', () => {
    const msg = toChatMessage(message({ run_status: 'completed' }))
    expect(msg.error).toBeUndefined()
  })

  it('护栏暂停历史消息保留诊断，旧记录只显示固定句', () => {
    const msg = toChatMessage(message({
      error_code: 'guardrail_paused',
      error_message: '连续重复调用触发护栏，本轮已中止：重复调用 `mcp__runtime__get_goal` 8 次',
      run_status: 'failed'
    }))
    expect(msg.error).toBe('运行失败: 已因护栏暂停：重复调用 `mcp__runtime__get_goal` 8 次')

    const legacy = toChatMessage(message({
      error_code: 'guardrail_paused',
      error_message: '连续重复调用触发护栏，本轮已中止',
      run_status: 'failed'
    }))
    expect(legacy.error).toBe('运行失败: 已因护栏暂停')
  })
})

describe('toChatMessage 再执行标记', () => {
  const base = { id: 'm1', role: 'assistant', content: 'x', created_at: '2026-01-01T00:00:00Z' }

  it('超时：可重试且可继续', () => {
    const msg = toChatMessage({ ...base, error_code: 'llm_timeout', error_message: '模型响应超时' })
    expect(msg.retryable).toBe(true)
    expect(msg.resumable).toBe(true)
    expect(msg.error).toContain('运行失败')
  })

  it('鉴权失败：两个入口都不给', () => {
    const msg = toChatMessage({ ...base, error_code: 'llm_auth_failed', error_message: '模型服务鉴权失败' })
    expect(msg.retryable).toBe(false)
    expect(msg.resumable).toBe(false)
  })
})


describe('toChatMessage runId', () => {
  it('助手消息带上 run_id，刷新后仍能定位要重试 / 继续的 run', () => {
    const msg = toChatMessage(message({ run_id: 'run-9', error_code: 'llm_upstream_error', run_status: 'failed' }))
    expect(msg.runId).toBe('run-9')
    expect(msg.retryable).toBe(true)
    expect(toChatMessage(message({ role: 'user', run_id: 'run-9' })).runId).toBeUndefined()
  })
})

describe('toChatMessage 工具卡历史终态', () => {
  const cards = [
    { call_id: 'done', name: 'search_logs', status: 'success', content: 'ok' },
    { call_id: 'wait', name: 'search_logs', status: 'running' }
  ]

  it('失败历史按 llm_timeout 收敛为 timeout，已有结果不变', () => {
    const msg = toChatMessage(message({ run_status: 'failed', error_code: 'llm_timeout', tool_calls: cards }))
    expect(msg.toolCalls?.[0]).toMatchObject({ status: 'success', content: 'ok' })
    expect(msg.toolCalls?.[1].status).toBe('timeout')
    expect(msg.resumable).toBe(true)
  })

  it('普通失败与取消历史分别收敛为 interrupted / canceled', () => {
    const failed = toChatMessage(message({ run_status: 'failed', error_code: 'llm_upstream_error', tool_calls: cards }))
    const canceled = toChatMessage(message({ run_status: 'canceled', tool_calls: cards }))
    expect(failed.toolCalls?.[1].status).toBe('interrupted')
    expect(canceled.toolCalls?.[1].status).toBe('canceled')
  })

  it('运行中或已完成历史不改写工具卡', () => {
    for (const status of ['running', 'completed']) {
      const msg = toChatMessage(message({ run_status: status, tool_calls: cards }))
      expect(msg.toolCalls).toBe(cards)
    }
  })
})
