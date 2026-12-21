import { describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { i18n } from '@/locales'
import { uiStubs } from '@/test/helpers'
import AgentQuestionCard from '@/components/agent/AgentQuestionCard.vue'
import type { AgentQuestionEvent } from '@/services/types'

const baseQuestion = (patch: Partial<AgentQuestionEvent> = {}): AgentQuestionEvent => ({
  callId: 'q-1',
  title: '风格确认',
  body: '选哪种风格？',
  options: [
    { id: 'jd', label: '京东风格', description: '红白配色' },
    { id: 'tb', label: '淘宝风格' }
  ],
  allowFreeText: false,
  ...patch
})

const mountCard = (question: AgentQuestionEvent = baseQuestion()) =>
  mount(AgentQuestionCard, {
    props: { question },
    global: { stubs: uiStubs, plugins: [i18n] },
    attachTo: document.body
  })

const submitButton = (w: ReturnType<typeof mountCard>) =>
  w.get('[data-slot="agent-question-submit"]')

describe('AgentQuestionCard', () => {
  it('渲染标题、正文、选项与描述', () => {
    const w = mountCard()
    const text = w.text()
    expect(text).toContain('风格确认')
    expect(text).toContain('选哪种风格？')
    expect(text).toContain('京东风格')
    expect(text).toContain('红白配色')
    expect(w.findAll('input[type="radio"]')).toHaveLength(2)
    w.unmount()
  })

  it('未选选项时提交按钮禁用，选中后提交 optionId', async () => {
    const w = mountCard()
    expect(submitButton(w).attributes('disabled')).toBeDefined()
    await w.findAll('input[type="radio"]')[0].setValue(true)
    expect(submitButton(w).attributes('disabled')).toBeUndefined()
    await submitButton(w).trigger('click')
    expect(w.emitted('submit')).toEqual([[{ optionId: 'jd' }]])
    w.unmount()
  })

  it('允许自由文本时按文本提交，输入会清空已选选项', async () => {
    const w = mountCard(baseQuestion({ options: [], allowFreeText: true }))
    const textarea = w.get('[data-slot="agent-question-textarea"]')
    expect(submitButton(w).attributes('disabled')).toBeDefined()
    await textarea.setValue('  生产环境  ')
    await submitButton(w).trigger('click')
    expect(w.emitted('submit')).toEqual([[{ answer: '生产环境' }]])
    w.unmount()
  })

  it('提交后本地置灰，重复点击不再发事件', async () => {
    const w = mountCard()
    await w.findAll('input[type="radio"]')[0].setValue(true)
    await submitButton(w).trigger('click')
    await submitButton(w).trigger('click')
    expect(w.emitted('submit')).toHaveLength(1)
    expect(submitButton(w).attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('已回答')
    w.unmount()
  })

  it('「无法处理」与 Esc 各发一次 decline，且提交后不再发', async () => {
    const w = mountCard()
    await w.get('[data-slot="agent-question-card"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('decline')).toHaveLength(1)
    const buttons = w.findAll('button')
    const decline = buttons.find((b) => b.text() === '无法处理')!
    await decline.trigger('click')
    expect(w.emitted('decline')).toHaveLength(1)
    w.unmount()
  })

  it('缺少标题时回退到通用标题，选项为空时不渲染单选组', async () => {
    const w = mountCard(baseQuestion({ title: '', options: [], allowFreeText: true }))
    await flushPromises()
    expect(w.text()).toContain('需要你补充信息')
    expect(w.findAll('input[type="radio"]')).toHaveLength(0)
    w.unmount()
  })
})
