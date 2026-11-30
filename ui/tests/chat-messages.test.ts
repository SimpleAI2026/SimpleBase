import { describe, expect, it } from 'vitest'
import { toChatMessage } from '@/utils/chat-messages'
import type { AgentMessage } from '@/services/types'

function message(partial: Partial<AgentMessage>): AgentMessage {
  return { id: 'm1', role: 'assistant', content: '', created_at: '2026-11-30T00:00:00Z', ...partial }
}

describe('toChatMessage 失败消息还原', () => {
  it('有错误详情时展示「运行失败: <具体错误>」', () => {
    const msg = toChatMessage(message({ error_code: 'llm_auth_failed', error_message: '模型服务鉴权失败', run_status: 'failed' }))
    expect(msg.error).toBe('运行失败: 模型服务鉴权失败')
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
})
