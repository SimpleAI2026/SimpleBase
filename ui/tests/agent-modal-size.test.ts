import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

/**
 * 云助手弹窗尺寸约定（ui/AGENTS.md「云助手弹窗尺寸」）：
 * AgentTagModal / AgentGroupMembersModal / ThreadRenameModal / PlanConfirmDialog
 * 统一复用 SbModal 并继承默认 520px 最大宽度，不得传私有 maxWidth / minWidth、
 * 固定高度或另写 Dialog 外壳；长内容只经通用正文区滚动。按源码断言防回退。
 */
const AGENT_MODALS = [
  'agent/AgentTagModal.vue',
  'agent/AgentGroupMembersModal.vue',
  'agent/ThreadRenameModal.vue',
  'agent/PlanConfirmDialog.vue'
]

function read(rel: string): string {
  return readFileSync(resolve(__dirname, '../src/components', rel), 'utf-8')
}

describe('agent modal size contract', () => {
  it.each(AGENT_MODALS)('%s reuses SbModal with default width', (file) => {
    const src = read(file)
    expect(src).toContain('<SbModal')
    expect(src).toContain("modal/SbModal.vue'")
    // 不得传入私有宽度（模板 :max-width / :min-width 或 JS maxWidth / minWidth）。
    expect(src).not.toMatch(/max-?width|min-?width/i)
    // 不得出现固定像素高度类；长内容滚动交给 SbModal 正文区。
    expect(src).not.toMatch(/\bh-\[/)
    // 不得绕过 SbModal 另写 Dialog 外壳。
    expect(src).not.toContain("from '@/components/ui/dialog'")
  })
})
