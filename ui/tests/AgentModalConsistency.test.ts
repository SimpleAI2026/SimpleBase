import { describe, expect, it } from 'vitest'
import AgentGroupMembersModal from '@/components/agent/AgentGroupMembersModal.vue'
import AgentTagModal from '@/components/agent/AgentTagModal.vue'
import PlanConfirmDialog from '@/components/agent/PlanConfirmDialog.vue'
import ThreadRenameModal from '@/components/agent/ThreadRenameModal.vue'
import { dialogEl, installJsdomPolyfills, mountDialog, okModal, realDialogStubs, uiStubs } from '@/test/helpers'
import type { AgentPlanDecision } from '@/services/types'

installJsdomPolyfills()

const plan: AgentPlanDecision = {
  action: 'create',
  goal: '核对订单',
  complexity: 'simple',
  steps: [],
  dispatches: [],
  confirm: { required: true, reason: '', reasons: [], question: '', options: [], editable: true },
  progress: { percent: 0, note: '' },
  findings: [],
  unknowns: [],
  shouldSummarize: false
}

const cases = [
  {
    name: '标签编辑',
    component: AgentTagModal,
    props: { open: true, tag: null, agents: [] }
  },
  {
    name: '群成员',
    component: AgentGroupMembersModal,
    props: { open: true, groupName: '通用', agents: [], memberIds: [], modules: [] }
  },
  {
    name: '会话重命名',
    component: ThreadRenameModal,
    props: { open: true, modelValue: '订单会话' }
  },
  {
    name: '计划确认',
    component: PlanConfirmDialog,
    props: { open: true, plan }
  }
]

describe('云助手弹窗一致性', () => {
  it.each(cases)('$name 使用通用弹窗默认 520px 最大宽度', async ({ component, props }) => {
    const wrapper = await mountDialog(component, {
      props,
      global: { stubs: { ...uiStubs, ...realDialogStubs } }
    })
    const dialog = dialogEl()
    expect(dialog).not.toBeNull()
    expect(dialog!.getAttribute('style')).toContain('--sb-modal-max-w: 520px')
    expect(dialog!.getAttribute('class')).toContain('sm:max-w-[var(--sb-modal-max-w)]')
    wrapper.unmount()
  })

  it('会话重命名保留提交行为', async () => {
    const wrapper = await mountDialog(ThreadRenameModal, {
      props: { open: true, modelValue: '订单会话' },
      global: { stubs: { ...uiStubs, ...realDialogStubs } }
    })
    await okModal()
    expect(wrapper.emitted('submit')).toHaveLength(1)
    wrapper.unmount()
  })
})
