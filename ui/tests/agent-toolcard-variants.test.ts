import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import AgentToolCard from '@/components/agent/AgentToolCard.vue'
import ConversationView from '@/components/agent/ConversationView.vue'
import type { ChatMsg } from '@/services/types'

describe('AgentToolCard variants', () => {
  it('renders sandbox stdout/stderr with exit code after expanding', async () => {
    // 成功态默认折叠（planv6.0 §3.6 #3）：展开后才渲染 stdout/stderr。
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'sandbox_exec', content: '{"stdout":"ok","stderr":"warn","exit_code":0}' } }
    })
    await wrapper.get('[data-tool-summary="sandbox_exec"]').trigger('click')
    expect(wrapper.text()).toContain('exit 0')
    expect(wrapper.text()).toContain('ok')
    expect(wrapper.text()).toContain('warn')
  })

  it('renders truncated flag badge after expanding', async () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'search_logs', content: '...', truncated: true } }
    })
    await wrapper.get('[data-tool-summary="search_logs"]').trigger('click')
    expect(wrapper.text()).toContain('已截断')
  })

  it('renders duration when present', () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'head_object', content: '{}', duration_ms: 120 } }
    })
    expect(wrapper.text()).toContain('120ms')
  })

  it('falls back to raw text for non-json content', async () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'search_logs', content: 'plain text result' } }
    })
    await wrapper.get('[data-tool-summary="search_logs"]').trigger('click')
    expect(wrapper.text()).toContain('plain text result')
  })

  it('pretty-prints json arguments', async () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'readonly_sql', arguments: '{"sql":"SELECT 1"}', content: '{"Columns":[],"Rows":[],"RowCount":0}' } }
    })
    await wrapper.get('[data-tool-summary="readonly_sql"]').trigger('click') // 展开折叠行
    const summary = wrapper.findAll('summary')
    await summary[0].trigger('click') // 参数展开
    expect(wrapper.text()).toContain('SELECT 1')
    expect(wrapper.text()).toContain('共 0 行')
  })

  it('renders timeout, canceled and interrupted as collapsed terminal states', async () => {
    for (const [status, label] of [['timeout', '已超时'], ['canceled', '已取消'], ['interrupted', '已中断']] as const) {
      const wrapper = mount(AgentToolCard, {
        props: { tool: { name: 'search_logs', status, arguments: '{}' } }
      })
      expect(wrapper.html()).toContain(`data-status="${status}"`)
      expect(wrapper.text()).toContain(label)
      expect(wrapper.text()).not.toContain('正在调用')
      const summary = wrapper.get(`[data-tool-summary="search_logs"]`)
      expect(summary.attributes('aria-expanded')).toBe('false')
      await summary.trigger('click')
      expect(wrapper.text()).toContain('参数')
      expect(wrapper.text()).not.toContain('正在调用')
      wrapper.unmount()
    }
  })
})

describe('ConversationView extra branches', () => {
  it('renders thinking details and canceled marker', () => {
    const wrapper = mount(ConversationView, {
      props: {
        messages: [
          { role: 'assistant', content: '答', thinking: '推理链', canceled: true, toolCalls: [] }
        ],
        sending: false
      }
    })
    expect(wrapper.text()).toContain('思考过程')
    expect(wrapper.text()).toContain('已停止')
  })

  it('follows streaming content, tools, terminal states and confirmation changes', async () => {
    const wrapper = mount(ConversationView, {
      props: { messages: [{ role: 'assistant' as const, content: '', toolCalls: [] }], sending: true }
    })
    const scroller = wrapper.findComponent({ name: 'MessageScroller' })
    let previousKey = scroller.props('followKey')
    const messages: ChatMsg[] = [{ role: 'assistant', content: '首句', toolCalls: [] }]
    await wrapper.setProps({ messages })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'query', status: 'running' }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'query', status: 'running', duration_ms: 2000 }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'search', status: 'running', duration_ms: 2000 }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'search', status: 'running', duration_ms: 2000, is_error: true }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'search', status: 'running', duration_ms: 2000, is_error: true, truncated: true }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].toolCalls = [{ name: 'search', status: 'success', content: 'ok', duration_ms: 2000 }]
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].error = '运行失败'
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].iterationLimited = true
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    messages[0].canceled = true
    await wrapper.setProps({ messages: [...messages] })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    previousKey = scroller.props('followKey')
    await wrapper.setProps({ confirmation: { message: '继续？', argv: [] } })
    expect(scroller.props('followKey')).not.toBe(previousKey)

    await wrapper.setProps({ resetKey: 'thread-2' })
    expect(scroller.props('resetKey')).toBe('thread-2')
  })

  it('renders empty state via slot', () => {
    const wrapper = mount(ConversationView, {
      props: { messages: [], sending: false },
      slots: { empty: '<div class="custom-empty">空空如也</div>' }
    })
    expect(wrapper.text()).toContain('空空如也')
  })
})
