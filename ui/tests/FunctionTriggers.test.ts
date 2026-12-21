import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FunctionTriggers from '@/pages/FunctionTriggers.vue'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickText, installJsdomPolyfills, mountWithApp, pickSelectOption, realDialogStubs, confirmAction, realAlertDialogStubs, realSelectStubs, selectTriggers } from '@/test/helpers'
import { ADMIN_PROJECT_ID, useProjectStore } from '@/stores/project'
import { useAuthStore } from '@/stores/auth'

vi.mock('@/services/api', async () => {
  const module = await import('@/test/api-mock')
  return { api: module.api }
})

const trigger = {
  id: 't1',
  projectId: 'p1',
  kind: 'http' as const,
  target: '',
  events: ['http'],
  funcFile: 'handler',
  funcExport: 'Handle',
  filter: 'status="open"',
  enabled: true,
  createdAt: '',
  updatedAt: ''
}
const extraStubs = {
  ...realDialogStubs,
  ...realAlertDialogStubs,
  FunctionTriggerModal: {
    props: ['open', 'projectId'],
    emits: ['saved', 'update:open'],
    template: '<div v-if="open" class="trigger-modal"><button class="modal-save" @click="$emit(\'saved\')">save</button><button class="modal-close" @click="$emit(\'update:open\', false)">close</button></div>'
  }
}

describe('FunctionTriggers', () => {
  beforeEach(() => {
    resetApiMocks()
    api.triggers.list.mockResolvedValue([trigger])
    api.triggers.patch.mockResolvedValue({ ...trigger, enabled: false })
  })

  it('uses the cron-style card and supports create, toggle, invoke and delete', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: extraStubs })
    expect(wrapper.text()).toContain('触发器列表')
    expect(wrapper.text()).toContain('共 1 个触发器')
    expect(wrapper.text()).toContain('handler.Handle')

    const header = wrapper.get('.card-header')
    const actions = header.findAll('button').map((button) => button.text())
    expect(actions).toEqual(['刷新', '新建触发器'])
    await clickText(wrapper, '新建触发器')
    expect(wrapper.find('.trigger-modal').exists()).toBe(true)
    await wrapper.get('.modal-close').trigger('click')
    expect(wrapper.find('.trigger-modal').exists()).toBe(false)

    await confirmAction(wrapper, '调用')
    expect(api.triggers.invoke).toHaveBeenCalledWith('p1', 't1', {})

    await wrapper.get('[data-slot="switch"]').trigger('click')
    await flushPromises()
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 't1', { enabled: false })

    await confirmAction(wrapper, '删除')
    expect(api.triggers.remove).toHaveBeenCalledWith('p1', 't1')

    await clickText(wrapper, '刷新')
    await flushPromises()
    expect(api.triggers.list.mock.calls.length).toBeGreaterThan(2)
    await wrapper.get('.pager-next').trigger('click')
  })

  it('opens create from empty state and surfaces operation failures', async () => {
    api.triggers.list.mockResolvedValueOnce([])
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: extraStubs })
    await wrapper.get('.empty-action').trigger('click')
    expect(wrapper.find('.trigger-modal').exists()).toBe(true)

    api.triggers.patch.mockRejectedValueOnce(new Error('toggle failed'))
    api.triggers.invoke.mockRejectedValueOnce(new Error('invoke failed'))
    api.triggers.remove.mockRejectedValueOnce(new Error('delete failed'))
    const vm = wrapper.vm as unknown as {
      toggle: (item: typeof trigger, enabled: boolean) => Promise<void>
      invoke: (item: typeof trigger) => Promise<void>
      remove: (item: typeof trigger) => Promise<void>
    }
    await vm.toggle(trigger, false)
    await vm.invoke(trigger)
    await vm.remove(trigger)

    api.triggers.list.mockRejectedValueOnce(new Error('offline'))
    await clickText(wrapper, '刷新')
    await flushPromises()
    expect(wrapper.text()).toContain('offline')
  })

  it('shows an admin empty state without requesting triggers and reloads on project change', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, {
      projectId: ADMIN_PROJECT_ID,
      stubs: extraStubs
    })
    expect(api.triggers.list).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('系统项目不支持事件触发器')
    expect(wrapper.text()).not.toContain('新建触发器')
    ;(wrapper.vm as unknown as { openCreate: () => void }).openCreate()
    expect(wrapper.find('.trigger-modal').exists()).toBe(false)

    const { useProjectStore } = await import('@/stores/project')
    useProjectStore(pinia).setProject('p2', 'Second')
    await flushPromises()
    expect(api.triggers.list).toHaveBeenCalledWith('p2')
  })

  it('handles empty responses, stale lists and an enabled update', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: extraStubs })
    const vm = wrapper.vm as unknown as {
      load: () => Promise<void>
      toggle: (item: typeof trigger, enabled: boolean) => Promise<void>
    }
    api.triggers.list.mockResolvedValueOnce(undefined)
    await vm.load()
    expect(wrapper.text()).toContain('暂无触发器')

    api.triggers.patch.mockResolvedValueOnce({ ...trigger, enabled: true })
    await vm.toggle(trigger, true)

    let resolveOld!: (items: typeof trigger[]) => void
    api.triggers.list.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve }))
    const staleLoad = vm.load()
    const { useProjectStore } = await import('@/stores/project')
    useProjectStore(pinia).setProject('p2', 'Second')
    await flushPromises()
    resolveOld([])
    await staleLoad
    expect(wrapper.text()).toContain('handler.Handle')
  })
})

describe('FunctionTriggers 编辑入口', () => {
  // 桩出弹窗并暴露收到的 trigger，便于断言页面传了什么
  const editStubs = {
    ...realDialogStubs,
    ...realAlertDialogStubs,
    FunctionTriggerModal: {
      props: ['open', 'projectId', 'trigger'],
      emits: ['saved', 'update:open'],
      template:
        '<div v-if="open" class="trigger-modal" :data-trigger-id="trigger ? trigger.id : \'\'" :data-project="projectId"><button class="modal-save" @click="$emit(\'saved\')">save</button><button class="modal-close" @click="$emit(\'update:open\', false)">close</button></div>'
    }
  }
  const second = { ...trigger, id: 't2', kind: 'record_change' as const, target: 'tasks', funcFile: 'other', filter: '' }

  beforeEach(() => {
    resetApiMocks()
    api.triggers.list.mockResolvedValue([trigger, second])
  })

  function editButtons(wrapper: Awaited<ReturnType<typeof mountWithApp>>['wrapper']) {
    return wrapper.findAll('tbody button').filter((button) => button.text() === '编辑')
  }

  it('有写权限时每行都有「编辑」入口；点击带着该行触发器打开弹窗', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    const buttons = editButtons(wrapper)
    expect(buttons).toHaveLength(2)

    await buttons[1].trigger('click')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('t2')
    await wrapper.get('.modal-close').trigger('click')
    expect(wrapper.find('.trigger-modal').exists()).toBe(false)

    await buttons[0].trigger('click')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('t1')
  })

  it('编辑后再点「新建触发器」：不带被编辑对象，按创建模式打开', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    await editButtons(wrapper)[0].trigger('click')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('t1')
    await wrapper.get('.modal-close').trigger('click')

    await clickText(wrapper, '新建触发器')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('')
  })

  it('保存后列表重新加载并显示新值', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    expect(wrapper.text()).not.toContain('status="closed"')
    await editButtons(wrapper)[0].trigger('click')

    const calls = api.triggers.list.mock.calls.length
    api.triggers.list.mockResolvedValue([{ ...trigger, filter: 'status="closed"' }, second])
    await wrapper.get('.modal-save').trigger('click')
    await flushPromises()
    expect(api.triggers.list.mock.calls.length).toBe(calls + 1)
    expect(wrapper.text()).toContain('status="closed"')
  })

  it('只读角色看不到「编辑」', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    expect(editButtons(wrapper)).toHaveLength(2)
    useAuthStore(pinia).applyTokens({
      accessToken: 'a',
      refreshToken: 'r',
      user: { id: 'u-ro', username: 'ro', role: 'admin', displayName: '', email: '', status: 'active', mustChangePassword: false }
    })
    await flushPromises()
    expect(editButtons(wrapper)).toHaveLength(0)
    expect(wrapper.text()).toContain('handler.Handle')
  })

  it('只读时即使直接调用 openEdit 也不会打开弹窗', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    useAuthStore(pinia).applyTokens({
      accessToken: 'a',
      refreshToken: 'r',
      user: { id: 'u-ro', username: 'ro', role: 'admin', displayName: '', email: '', status: 'active', mustChangePassword: false }
    })
    ;(wrapper.vm as unknown as { openEdit: (item: typeof trigger) => void }).openEdit(trigger)
    await flushPromises()
    expect(wrapper.find('.trigger-modal').exists()).toBe(false)
  })

  it('切换项目：关闭编辑弹窗并清掉被编辑对象，重新打开创建不带旧触发器', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs: editStubs })
    await flushPromises()
    await editButtons(wrapper)[0].trigger('click')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('t1')

    api.triggers.list.mockResolvedValue([])
    useProjectStore(pinia).setProject('p2', 'Second')
    await flushPromises()
    expect(wrapper.find('.trigger-modal').exists()).toBe(false)

    await clickText(wrapper, '新建触发器')
    expect(wrapper.get('.trigger-modal').attributes('data-trigger-id')).toBe('')
    expect(wrapper.get('.trigger-modal').attributes('data-project')).toBe('p2')
  })
})

describe('FunctionTriggers 类型与启停筛选（TR-01）', () => {
  installJsdomPolyfills()

  const stubs = { ...extraStubs, ...realSelectStubs }
  /** funcFile 即行标识：`<funcFile>.Run`。 */
  const mk = (id: string, kind: 'record_change' | 'object_event' | 'http', enabled: boolean) => ({
    ...trigger,
    id,
    kind,
    enabled,
    funcFile: id,
    funcExport: 'Run',
    filter: ''
  })
  const fourTriggers = [
    mk('h-on', 'http', true),
    mk('h-off', 'http', false),
    mk('rec-on', 'record_change', true),
    mk('obj-off', 'object_event', false)
  ]
  const KIND = 0
  const ENABLED = 1

  function rows(wrapper: Awaited<ReturnType<typeof mountWithApp>>['wrapper']): string[] {
    return wrapper
      .findAll('tbody tr')
      .map((tr) => /([\w-]+)\.Run/.exec(tr.text())?.[1])
      .filter((name): name is string => Boolean(name))
  }

  beforeEach(() => {
    resetApiMocks()
    api.triggers.list.mockResolvedValue(fourTriggers)
  })

  it('按事件类型筛选：只剩该类型的行，计数随之变化，且不重新请求接口', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    expect(rows(wrapper)).toEqual(['h-on', 'h-off', 'rec-on', 'obj-off'])
    expect(wrapper.text()).toContain('共 4 个触发器')
    const calls = api.triggers.list.mock.calls.length

    await pickSelectOption(selectTriggers(wrapper)[KIND], 'http')
    expect(rows(wrapper)).toEqual(['h-on', 'h-off'])
    expect(wrapper.text()).toContain('共 2 个触发器')

    await pickSelectOption(selectTriggers(wrapper)[KIND], 'object_event')
    expect(rows(wrapper)).toEqual(['obj-off'])
    expect(api.triggers.list.mock.calls.length).toBe(calls)
  })

  it('按启停筛选：已启用 / 已停用 / 回到全部', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    await pickSelectOption(selectTriggers(wrapper)[ENABLED], '已启用')
    expect(rows(wrapper)).toEqual(['h-on', 'rec-on'])

    await pickSelectOption(selectTriggers(wrapper)[ENABLED], '已停用')
    expect(rows(wrapper)).toEqual(['h-off', 'obj-off'])

    await pickSelectOption(selectTriggers(wrapper)[ENABLED], '全部')
    expect(rows(wrapper)).toEqual(['h-on', 'h-off', 'rec-on', 'obj-off'])
  })

  it('类型与启停组合取交集', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    await pickSelectOption(selectTriggers(wrapper)[KIND], 'http')
    await pickSelectOption(selectTriggers(wrapper)[ENABLED], '已停用')
    expect(rows(wrapper)).toEqual(['h-off'])
    expect(wrapper.text()).toContain('共 1 个触发器')
  })

  it('筛选后无匹配：显示空态而不是空白表格，「清除筛选」恢复全部并复位两个下拉', async () => {
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    await pickSelectOption(selectTriggers(wrapper)[KIND], 'object_event')
    await pickSelectOption(selectTriggers(wrapper)[ENABLED], '已启用')
    expect(rows(wrapper)).toEqual([])
    expect(wrapper.text()).toContain('没有符合当前筛选条件的结果')
    // 这是筛选造成的空，不是「还没有触发器」：不出现新建引导
    expect(wrapper.text()).not.toContain('暂无触发器')

    await clickText(wrapper, '清除筛选')
    await flushPromises()
    expect(rows(wrapper)).toEqual(['h-on', 'h-off', 'rec-on', 'obj-off'])
    expect(wrapper.text()).not.toContain('没有符合当前筛选条件的结果')
    expect(selectTriggers(wrapper)[KIND].textContent).toContain('全部')
    expect(selectTriggers(wrapper)[ENABLED].textContent).toContain('全部')
  })

  it('先筛选再分页：翻到第 2 页后改筛选回到第 1 页，翻页器按筛选后的总数计算', async () => {
    const many = [
      ...Array.from({ length: 11 }, (_, i) => mk(`h-${i}`, 'http', true)),
      mk('rec-only', 'record_change', true)
    ]
    api.triggers.list.mockResolvedValue(many)
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    expect(rows(wrapper)).toHaveLength(10)
    expect(wrapper.text()).toContain('共 12 个触发器')
    await wrapper.get('.pager-next').trigger('click')
    expect(rows(wrapper)).toHaveLength(2)

    await pickSelectOption(selectTriggers(wrapper)[KIND], 'record_change')
    expect(rows(wrapper)).toEqual(['rec-only'])
    expect(wrapper.text()).toContain('共 1 个触发器')

    await pickSelectOption(selectTriggers(wrapper)[KIND], 'http')
    expect(rows(wrapper)).toHaveLength(10)
    expect(wrapper.text()).toContain('共 11 个触发器')
  })

  it('筛选状态下启停开关仍可用，且已有的写操作不受影响', async () => {
    api.triggers.patch.mockResolvedValue({ ...fourTriggers[0], enabled: false })
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    await pickSelectOption(selectTriggers(wrapper)[KIND], 'http')
    await wrapper.get('[data-slot="switch"]').trigger('click')
    await flushPromises()
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 'h-on', { enabled: false })
  })

  it('没有任何触发器时不显示筛选栏', async () => {
    api.triggers.list.mockResolvedValue([])
    const { wrapper } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    expect(selectTriggers(wrapper)).toHaveLength(0)
    expect(wrapper.text()).toContain('暂无触发器')
  })

  it('切换项目：筛选复位，新项目的触发器不会被上一个项目的筛选藏起来', async () => {
    const { wrapper, pinia } = await mountWithApp(FunctionTriggers, { projectId: 'p1', stubs })
    await pickSelectOption(selectTriggers(wrapper)[KIND], 'object_event')
    expect(rows(wrapper)).toEqual(['obj-off'])

    api.triggers.list.mockResolvedValue([mk('other-http', 'http', true)])
    useProjectStore(pinia).setProject('p2', 'Second')
    await flushPromises()
    expect(rows(wrapper)).toEqual(['other-http'])
    expect(selectTriggers(wrapper)[KIND].textContent).toContain('全部')
  })
})
