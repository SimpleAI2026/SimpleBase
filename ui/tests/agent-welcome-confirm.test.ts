import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { i18n, setI18nLocale } from '@/locales'
import { uiStubs } from '@/test/helpers'
import AgentWelcome from '@/components/agent/AgentWelcome.vue'
import AgentConfirmCard from '@/components/agent/AgentConfirmCard.vue'
import { isEmptyResourceError, EMPTY_RESOURCE_CODES } from '@/utils/api-errors'
import { promptI18nKeys, promptKeysForModule, promptSetForModule } from '@/constants/agent-prompts'

/**
 * planv6.0 §2.2/§3.5/§3.6 新增的两个组件的自身契约，以及空资源错误判定。
 * 这些此前只被宿主测试间接覆盖，这里直接验证。
 */

beforeEach(() => {
  setActivePinia(createPinia())
  setI18nLocale('zh-CN')
})

describe('AgentWelcome', () => {
  const mountWelcome = (props: Record<string, unknown> = {}) =>
    mount(AgentWelcome, { props, global: { stubs: uiStubs, plugins: [i18n] } })

  it('按模块给出提示词，点一下抛 pick 且不自动发送', async () => {
    const w = mountWelcome({ agentName: 'Database', module: 'database' })
    expect(w.text()).toContain('你好，我是Database')
    // database 模块 4 条
    const buttons = w.findAll('button')
    expect(buttons).toHaveLength(4)
    expect(w.text()).toContain('列出每个库的表和字段')
    await buttons[0].trigger('click')
    expect(w.emitted('pick')).toEqual([['列出每个库的表和字段']])
    // 只抛事件，不产生发送
    expect(w.emitted('send')).toBeUndefined()
    w.unmount()
  })

  it('未登记的 module 回落通用助手（5 条）', () => {
    const w = mountWelcome({ agentName: 'X', module: 'nope' })
    expect(w.findAll('button')).toHaveLength(5)
    expect(w.text()).toContain('列出项目里所有数据库和集合')
    w.unmount()
  })

  it('没有 agentName / module 时用默认名与通用提示词', () => {
    const w = mountWelcome()
    expect(w.text()).toContain('你好，我是云助手')
    expect(w.findAll('button')).toHaveLength(5)
    w.unmount()
  })

  it('定时群展示创建、现有任务和运行记录，点击只填当前提示', async () => {
    const prompts = [
      { id: 'sched-p1', title: '创建定时任务', content: '创建一个每小时运行一次的定时任务，先列出可调用的云函数并让我选择。' },
      { id: 'sched-p2', title: '当前定时任务有哪些', content: '列出当前项目的定时任务、调度配置和下次执行时间。' },
      { id: 'sched-p3', title: '查看最近运行记录', content: '查看定时任务最近的运行记录，列出失败与异常。' }
    ]
    const w = mountWelcome({ collaborative: true, builtinKey: 'scheduled', tagName: '定时', tagPrompts: prompts, threadKind: 'scheduled' })
    expect(w.html()).toContain('data-welcome-scene="scheduled"')
    expect(w.text()).toContain('创建一个每小时运行一次的定时任务')
    expect(w.text()).toContain('列出当前项目的定时任务')
    expect(w.text()).toContain('查看定时任务最近的运行记录')
    expect(w.text()).not.toContain('写入 key demo')
    expect(w.findAll('button')).toHaveLength(3)
    await w.get('[data-prompt-index="0"]').trigger('click')
    expect(w.emitted('pick')).toEqual([[prompts[0].content]])
    w.unmount()
  })

  it('告警群使用日志提示，通用群空配置才回落通用五卡，自定义空群不回落', () => {
    const alerts = mountWelcome({
      collaborative: true,
      builtinKey: 'alerts',
      tagName: '告警',
      tagPrompts: [
        { id: 'alerts-p1', title: '最近错误', content: '最近 1 小时有哪些错误日志？' },
        { id: 'alerts-p2', title: '级别统计', content: '按级别统计今天的日志。' }
      ]
    })
    expect(alerts.html()).toContain('data-welcome-scene="alerts"')
    expect(alerts.text()).toContain('最近 1 小时有哪些错误日志')
    expect(alerts.text()).toContain('按级别统计今天的日志')
    expect(alerts.findAll('button')).toHaveLength(2)
    alerts.unmount()

    const general = mountWelcome({ collaborative: true, builtinKey: 'general', tagPrompts: [] })
    expect(general.findAll('button')).toHaveLength(5)
    general.unmount()

    const custom = mountWelcome({ collaborative: true, tagName: '我的群', tagPrompts: [] })
    expect(custom.text()).toContain('你好，我是我的群')
    expect(custom.findAll('button')).toHaveLength(0)
    custom.unmount()
  })

  it('统计群的图表动作独立抛出导航事件，不抛提示词选择', async () => {
    const w = mountWelcome({ collaborative: true, builtinKey: 'stats', tagName: '统计', tagPrompts: [] })
    const action = w.get('[data-open-data-browser]')
    expect(action.text()).toContain('生成统计图表')
    await action.trigger('click')
    expect(w.emitted('open-data-browser')).toHaveLength(1)
    expect(w.emitted('pick')).toBeUndefined()
    w.unmount()
  })

  it('预设的 i18n key 在两个语言树下都有文案', () => {
    for (const locale of ['zh-CN', 'en-US'] as const) {
      setI18nLocale(locale)
      for (const module of ['general', 'database', 'kv', 'gofunction', 'cron', 's3', 'logs', 'sandbox']) {
        for (const key of promptI18nKeys(module)) {
          expect(i18n.global.t(key)).not.toBe(key)
        }
      }
    }
  })
})

describe('agent-prompts 常量', () => {
  it('按 module 取 key，未知 module 回落 general', () => {
    expect(promptKeysForModule('DATABASE')).toEqual(['listTables', 'rowCounts', 'emptyTables', 'previewRows'])
    expect(promptKeysForModule('')).toEqual(promptKeysForModule('general'))
    expect(promptKeysForModule('unknown')).toEqual(promptKeysForModule('general'))
    expect(promptSetForModule('unknown')).toBe('general')
    expect(promptSetForModule('s3')).toBe('s3')
  })
})

describe('isEmptyResourceError', () => {
  it('只有登记过的 404 码算「空资源」', () => {
    expect(EMPTY_RESOURCE_CODES).toContain('kv_store_not_found')
    expect(isEmptyResourceError(Object.assign(new Error('x'), { status: 404, code: 'kv_store_not_found' }))).toBe(true)
  })

  it('其他 404 / 5xx / 无 code / 非对象一律不当作空', () => {
    expect(isEmptyResourceError(Object.assign(new Error('x'), { status: 404, code: 'kv_not_found' }))).toBe(false)
    expect(isEmptyResourceError(Object.assign(new Error('x'), { status: 404 }))).toBe(false)
    expect(isEmptyResourceError(Object.assign(new Error('x'), { status: 500, code: 'kv_store_not_found' }))).toBe(false)
    expect(isEmptyResourceError(new Error('boom'))).toBe(false)
    expect(isEmptyResourceError(null)).toBe(false)
    expect(isEmptyResourceError(undefined)).toBe(false)
    expect(isEmptyResourceError('404')).toBe(false)
  })
})

describe('AgentConfirmCard', () => {
  const mountCard = (props: Record<string, unknown> = {}) =>
    mount(AgentConfirmCard, {
      props: { message: '将执行', argv: ['database', 'delete', '--id', 'shop'], ...props },
      global: { stubs: uiStubs, plugins: [i18n] },
      attachTo: document.body
    })

  it('展示 argv 与说明，确认/取消各自抛事件', async () => {
    const w = mountCard()
    await flushPromises()
    expect(w.text()).toContain('将执行')
    expect(w.text()).toContain('database delete --id shop')
    const buttons = w.findAll('button')
    const confirm = buttons.find((b) => b.text() === '确认执行')!
    const cancel = buttons.find((b) => b.text() === '取消')!
    await confirm.trigger('click')
    await cancel.trigger('click')
    expect(w.emitted('confirm')).toHaveLength(1)
    expect(w.emitted('deny')).toHaveLength(1)
    w.unmount()
  })

  it('argv 为空时不渲染代码块', () => {
    const w = mountCard({ argv: [] })
    expect(w.find('pre').exists()).toBe(false)
    w.unmount()
  })

  it('Esc 等于取消', async () => {
    const w = mountCard()
    await w.get('[data-slot="agent-confirm-card"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('deny')).toHaveLength(1)
    w.unmount()
  })
})
