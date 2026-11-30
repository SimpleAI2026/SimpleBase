import { describe, expect, it } from 'vitest'
import AgentTagOverview from '@/components/agent/AgentTagOverview.vue'
import { mountWithApp } from '@/test/helpers'
import type { AgentTagPrompt } from '@/services/types'

const prompts: AgentTagPrompt[] = [
  { id: 'p1', title: '最近 1 小时有哪些错误日志', content: '查询最近 1 小时的错误日志' },
  { id: 'p2', title: '找出最近最频繁的错误，并给出可能原因与排查建议（长标题换行场景）', content: '统计错误频次' }
]

function mountOverview() {
  return mountWithApp(AgentTagOverview, {
    props: { name: '告警', agents: [], prompts, recentThreads: [] }
  })
}

describe('AgentTagOverview 提示词卡片', () => {
  it('图标与文字垂直居中，图标无顶部偏移', async () => {
    const { wrapper } = await mountOverview()
    const button = wrapper.get('[data-tag-prompt-index="0"]')
    expect(button.classes()).toContain('items-center')
    expect(button.classes()).not.toContain('items-start')
    expect(button.get('svg').classes()).not.toContain('mt-0.5')
    // 文字容器保留 min-w-0，允许长标题换行而不横向溢出。
    expect(button.get('span').classes()).toContain('min-w-0')
    expect(button.classes()).not.toContain('whitespace-nowrap')
  })

  it('长标题完整渲染且点击填入草稿', async () => {
    const { wrapper } = await mountOverview()
    const button = wrapper.get('[data-tag-prompt-index="1"]')
    expect(button.text()).toContain('长标题换行场景')
    await button.trigger('click')
    expect(wrapper.emitted('pick-prompt')![0]).toEqual(['统计错误频次'])
  })
})
