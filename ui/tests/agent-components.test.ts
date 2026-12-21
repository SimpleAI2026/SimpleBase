import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import AgentToolCard from '@/components/agent/AgentToolCard.vue'
import ConversationView from '@/components/agent/ConversationView.vue'
import AgentWorkspaceSidebar from '@/components/agent/AgentWorkspaceSidebar.vue'
import { uiStubs } from '@/test/helpers'

describe('AgentToolCard', () => {
  it('folds failed results by default and marks them red (BUG-02)', async () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'readonly_sql', content: '{"error":"write not allowed","is_error":true}' } }
    })
    const summary = wrapper.get('[data-tool-summary="readonly_sql"]')
    expect(summary.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('[data-status="error"]').classes()).toContain('border-destructive/40')
    expect(summary.find('.text-destructive').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('write not allowed')
    await summary.trigger('click')
    expect(wrapper.text()).toContain('失败')
    expect(wrapper.text()).toContain('write not allowed')
  })

  it('detects error structure without is_error flag', async () => {
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'list_databases', content: '{"error":"boom"}' } }
    })
    expect(wrapper.get('[data-tool-summary="list_databases"]').attributes('aria-expanded')).toBe('false')
    await wrapper.get('[data-tool-summary="list_databases"]').trigger('click')
    expect(wrapper.text()).toContain('失败')
  })

  it('renders running state without content', () => {
    const wrapper = mount(AgentToolCard, { props: { tool: { name: 'search_logs', arguments: '{"q":"x"}' } } })
    expect(wrapper.text()).toContain('正在调用')
    expect(wrapper.text()).toContain('search_logs')
  })

  it('renders sql table result', async () => {
    // 成功态默认折叠成一行摘要，展开后才是表格（planv6.0 §3.6 #3）。
    const wrapper = mount(AgentToolCard, {
      props: { tool: { name: 'readonly_sql', content: '{"Columns":["id"],"Rows":[[1]],"RowCount":1}' } }
    })
    expect(wrapper.text()).toContain('共 1 行')
    expect(wrapper.text()).not.toContain('id')
    await wrapper.get('[data-tool-summary="readonly_sql"]').trigger('click')
    expect(wrapper.text()).toContain('id')
  })
})

describe('ConversationView', () => {
  it('renders user/assistant bubbles, tool cards and loading', () => {
    const wrapper = mount(ConversationView, {
      props: {
        messages: [
          { role: 'user', content: '查库' },
          { role: 'assistant', content: '结果', toolCalls: [{ name: 'list_databases', content: '[]' }] }
        ],
        sending: true,
        canRetry: false
      }
    })
    expect(wrapper.text()).toContain('查库')
    expect(wrapper.text()).toContain('list_databases')
    expect(wrapper.find('[role="status"][aria-label="正在加载"]').exists()).toBe(true)
    const circles = wrapper.findAll('.size-7.rounded-full')
    expect(circles.length).toBe(2)
    const userIcon = wrapper.get('[data-user-avatar] svg')
    expect(userIcon.classes()).toContain('size-4')
    // planv6.0 v2 D-A1：头像恒为模块图标，忙碌态不再占用头像位。
    const assistantIcon = wrapper.get('[data-agent-icon] svg')
    expect(assistantIcon.classes()).not.toContain('animate-spin')
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(true)
    expect(wrapper.findAll('[role="status"][aria-label="正在加载"]')).toHaveLength(1)
  })

  it('keeps the module avatar and stops the typing dots after completion', async () => {
    const wrapper = mount(ConversationView, {
      props: { messages: [{ role: 'assistant', content: '完成', module: 'database' }], sending: true }
    })
    expect(wrapper.get('[data-agent-icon="databases"] svg').classes()).not.toContain('animate-spin')
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(true)
    await wrapper.setProps({ sending: false })
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(false)
    // 待确认时由确认卡承担状态，不再显示三点。
    await wrapper.setProps({ sending: true, confirmation: { callId: 'c1', argv: [], message: '确认' } })
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(false)
    expect(wrapper.find('[data-agent-icon="databases"] svg').exists()).toBe(true)
  })

  it('renders assistant markdown safely while preserving user text', () => {
    const wrapper = mount(ConversationView, {
      props: { messages: [
        { role: 'user', content: '**输入**' },
        { role: 'assistant', content: '**结果**\n\n- 第一项\n\n<script>alert(1)</script>' }
      ] }
    })
    expect(wrapper.get('strong').text()).toBe('结果')
    expect(wrapper.get('li').text()).toBe('第一项')
    expect(wrapper.find('script').exists()).toBe(false)
    expect(wrapper.text()).toContain('**输入**')
  })

  it('shows error text with retry button when canRetry', async () => {
    const wrapper = mount(ConversationView, {
      props: {
        messages: [{ role: 'assistant', content: '', error: '超时' }],
        sending: false,
        canRetry: true
      }
    })
    expect(wrapper.text()).toContain('超时')
    const btn = wrapper.findAll('button').find((b) => b.text() === '重试')
    expect(btn).toBeTruthy()
    await btn!.trigger('click')
    expect(wrapper.emitted('retry')).toHaveLength(1)
  })
})

describe('AgentWorkspaceSidebar touch targets', () => {
  it('expands row action hit areas and keeps thread actions visible on touch screens', () => {
    const wrapper = mount(AgentWorkspaceSidebar, {
      props: {
        tags: [{
          id: 'general', builtinKey: 'general', name: '通用', agentIds: [], prompts: [],
          unavailableAgentIds: [], routingPrompt: '', threadKinds: ['chat'], version: 0
        }],
        groupPages: {
          general: {
            threads: [{ id: 'th-1', title: '会话一', agent_id: 'a1', created_at: 't', updated_at: 't' }],
            hasMore: false,
            loading: false
          }
        },
        section: 'general',
        threadId: ''
      },
      global: { stubs: uiStubs }
    })
    // 群行 + / ⋯：视觉尺寸不变，窄屏 padding + 负 margin 扩展命中区（高 44px；水平仅 2px 防相邻重叠）。
    // 不能用 ::after 伪元素：E2E 的点击可见性检查会把它判为遮挡物（03-edit-tag-members 回归）。
    for (const selector of ['[data-sidebar-group-add="general"]', '[data-sidebar-group-more="general"]']) {
      expect(wrapper.get(selector).classes()).toContain('max-md:py-2.5')
      expect(wrapper.get(selector).classes()).toContain('max-md:-my-2.5')
      expect(wrapper.get(selector).classes()).toContain('max-md:px-0.5')
    }
    // 会话行 ⋯：触屏没有 hover，窄屏必须常显，命中区同样扩展
    const more = wrapper.get('[data-sidebar-thread-more="th-1"]')
    expect(more.classes()).toContain('max-md:visible')
    expect(more.classes()).toContain('max-md:py-3')
    expect(more.classes()).toContain('max-md:-my-3')
    wrapper.unmount()
  })
})

// 等待回答时由提问卡承担状态：与确认卡同口径，不再叠加「正在生成」三点。
// （spec console-ui：等待回答期间 MUST 呈现独立的等待态，不显示为失败或忙碌生成。）
describe('ConversationView 提问等待态', () => {
  const question = {
    callId: 'q-1',
    title: '风格确认',
    body: '选哪种风格？',
    options: [{ id: 'jd', label: '京东风格' }],
    allowFreeText: false
  }

  it('显示提问卡时不渲染忙碌三点', async () => {
    const wrapper = mount(ConversationView, {
      props: {
        messages: [{ role: 'assistant', content: '', module: 'database' }],
        sending: true,
        question
      }
    })
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(false)
    expect(wrapper.find('[data-slot="agent-question-card"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('提问收口后恢复忙碌三点', async () => {
    const wrapper = mount(ConversationView, {
      props: {
        messages: [{ role: 'assistant', content: '', module: 'database' }],
        sending: true,
        question
      }
    })
    await wrapper.setProps({ question: null })
    expect(wrapper.find('[data-typing-dots]').exists()).toBe(true)
    wrapper.unmount()
  })
})
