import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FunctionTriggerModal from '@/components/gofunction/FunctionTriggerModal.vue'
import { api, resetApiMocks } from '@/test/api-mock'
import { uiStubs, installJsdomPolyfills, pickSelectOption, realSelectStubs, selectTriggers, closeDialog, mountDialog, okModal, realDialogStubs, inDialog } from '@/test/helpers'
import type { FunctionTrigger, FunctionTriggerInput, GoFunctionItem } from '@/services/types'
import { toast } from 'vue-sonner'

vi.mock('@/services/api', async () => {
  const module = await import('@/test/api-mock')
  return { api: module.api }
})

interface ModalVm {
  form: FunctionTriggerInput
  eventsText: string
  canSave: boolean
  selectKind: (kind: FunctionTriggerInput['kind']) => void
  selectFunction: (name: string) => void
  loadFunctions: () => Promise<void>
  save: () => Promise<void>
}

function fn(name: string): GoFunctionItem {
  return {
    id: name,
    name,
    file: `${name}.go`,
    description: '',
    activeVersion: 1,
    latestVersion: 1,
    published: true,
    exports: ['Handle'],
    createdAt: '',
    updatedAt: ''
  }
}

async function setup() {
  api.gofunctions.list.mockResolvedValue([fn('handler')])
  return await mountDialog(FunctionTriggerModal, {
    attachTo: document.body,
    props: { open: true, projectId: 'p1' },
    global: { stubs: { ...uiStubs, ...realDialogStubs, ...realSelectStubs } }
  })
}

installJsdomPolyfills()

describe('FunctionTriggerModal', () => {
  beforeEach(() => resetApiMocks())

  it('creates a trigger and applies HTTP target semantics', async () => {
    const wrapper = await setup()
    await flushPromises()
    const vm = wrapper.vm as unknown as ModalVm
    expect(vm.form.funcFile).toBe('handler')
    expect(vm.form.funcExport).toBe('Handle')

    await inDialog().get('#trigger-events').setValue('create, update, ,')
    await inDialog().get('#trigger-filter').setValue('status="open"')
    await okModal()
    await flushPromises()
    expect(api.triggers.create).toHaveBeenCalledWith('p1', expect.objectContaining({
      kind: 'record_change',
      target: '*',
      events: ['create', 'update'],
      funcFile: 'handler',
      funcExport: 'Handle',
      filter: 'status="open"',
      enabled: true
    }))
    expect(wrapper.emitted('saved')).toHaveLength(1)
    expect(wrapper.emitted('update:open')?.at(-1)).toEqual([false])

    vm.selectKind('http')
    await flushPromises()
    expect(vm.form.target).toBe('')
    expect(inDialog().find('#trigger-target').exists()).toBe(false)
    await okModal()
    await flushPromises()
    expect(api.triggers.create).toHaveBeenLastCalledWith('p1', expect.objectContaining({ kind: 'http', target: '' }))
  })

  it('keeps the form and error after a failed save and resets on reopen', async () => {
    api.triggers.create.mockRejectedValueOnce(new Error('invalid trigger'))
    const wrapper = await setup()
    await flushPromises()
    await okModal()
    await flushPromises()
    expect(inDialog().text()).toContain('invalid trigger')
    expect(wrapper.emitted('saved')).toBeUndefined()

    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(inDialog().text()).not.toContain('invalid trigger')
    expect((wrapper.vm as unknown as ModalVm).form.kind).toBe('record_change')
  })

  it('loads functions with retry and ignores a previous project response', async () => {
    api.gofunctions.list.mockRejectedValueOnce(new Error('functions offline'))
    const wrapper = await setup()
    await flushPromises()
    expect(inDialog().text()).toContain('functions offline')
    expect((wrapper.vm as unknown as ModalVm).canSave).toBe(false)

    let resolveFirst!: (value: GoFunctionItem[]) => void
    api.gofunctions.list.mockImplementation((projectId) => {
      if (projectId === 'p1') return new Promise((resolve) => { resolveFirst = resolve })
      return Promise.resolve([fn('second')])
    })
    const loading = (wrapper.vm as unknown as ModalVm).loadFunctions()
    await wrapper.setProps({ projectId: 'p2' })
    await flushPromises()
    expect((wrapper.vm as unknown as ModalVm).form.funcFile).toBe('second')
    resolveFirst([fn('first')])
    await loading
    await flushPromises()
    expect((wrapper.vm as unknown as ModalVm).form.funcFile).toBe('second')

    await okModal()
    await flushPromises()
    expect(api.triggers.create).toHaveBeenCalledWith('p2', expect.objectContaining({ funcFile: 'second' }))
  })

  it('disables saving when no published function is available', async () => {
    const wrapper = await setup()
    await flushPromises()
    api.gofunctions.list.mockResolvedValue([{ ...fn('draft'), published: false, activeVersion: 0 }])
    await (wrapper.vm as unknown as ModalVm).loadFunctions()
    expect(inDialog().text()).toContain('没有已发布的云函数')
    expect((wrapper.vm as unknown as ModalVm).canSave).toBe(false)
  })

  it('covers function selection, validation and empty-project branches', async () => {
    const wrapper = await setup()
    await flushPromises()
    const vm = wrapper.vm as unknown as ModalVm

    vm.selectFunction('missing')
    expect(vm.form.funcExport).toBe('')
    vm.selectFunction('handler')
    vm.form.funcExport = 'Stale'
    await vm.loadFunctions()
    expect(vm.form.funcExport).toBe('Handle')
    await vm.loadFunctions()
    expect(vm.form.funcExport).toBe('Handle')
    api.gofunctions.list.mockResolvedValue([{ ...fn('handler'), exports: [] }])
    vm.form.funcExport = 'Stale'
    await vm.loadFunctions()
    expect(vm.form.funcExport).toBe('')

    vm.selectKind('http')
    vm.selectKind('record_change')
    expect(vm.form.target).toBe('*')
    vm.form.target = ''
    expect(vm.canSave).toBe(false)
    vm.form.target = '*'
    vm.eventsText = ' , '
    expect(vm.canSave).toBe(false)
    vm.eventsText = '*'

    await wrapper.setProps({ projectId: '' })
    await vm.loadFunctions()
    expect(vm.canSave).toBe(false)
    await vm.save()
    expect(api.triggers.create).not.toHaveBeenCalled()
  })

  it('does not emit saved into a different project after creation finishes', async () => {
    let resolveCreate!: () => void
    api.triggers.create.mockReturnValue(new Promise<void>((resolve) => { resolveCreate = resolve }))
    const wrapper = await setup()
    await flushPromises()
    await okModal()
    await wrapper.setProps({ projectId: 'p2' })
    resolveCreate()
    await flushPromises()
    expect(wrapper.emitted('saved')).toBeUndefined()
  })

  it('wires select, switch and close events through the modal template', async () => {
    const wrapper = await setup()
    await flushPromises()
    // 真实 Select：触发器类型选 http，随后函数下拉可选 handler
    await pickSelectOption(selectTriggers()[0], 'http')
    expect((wrapper.vm as unknown as { form: { kind: string } }).form.kind).toBe('http')
    await pickSelectOption(selectTriggers()[1], 'handler.go')
    await inDialog().get('[data-slot="switch"]').trigger('click')
    await closeDialog()
    expect(wrapper.emitted('update:open')?.at(-1)).toEqual([false])
  })

  it('ignores a rejected function request from the previous project', async () => {
    const wrapper = await setup()
    await flushPromises()
    const vm = wrapper.vm as unknown as ModalVm
    let rejectFirst!: (reason: Error) => void
    api.gofunctions.list.mockImplementation((projectId) => {
      if (projectId === 'p1') return new Promise((_, reject) => { rejectFirst = reject })
      return Promise.resolve([fn('second')])
    })
    const loading = vm.loadFunctions()
    await wrapper.setProps({ projectId: 'p2' })
    rejectFirst(new Error('outdated failure'))
    await loading
    await flushPromises()
    expect(vm.form.funcFile).toBe('second')
    expect(inDialog().text()).not.toContain('outdated failure')
  })
})

describe('FunctionTriggerModal 编辑模式', () => {
  beforeEach(() => {
    resetApiMocks()
    vi.mocked(toast.success).mockClear()
    vi.mocked(toast.error).mockClear()
  })

  const existing: FunctionTrigger = {
    id: 't1',
    projectId: 'p1',
    kind: 'object_event',
    target: 'images/',
    events: ['create', 'delete'],
    funcFile: 'handler',
    funcExport: 'Handle',
    filter: 'size>1',
    enabled: false,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z'
  }

  async function setupEdit(trigger: FunctionTrigger | null, functions: GoFunctionItem[] = [fn('alpha'), fn('handler')]) {
    api.gofunctions.list.mockResolvedValue(functions)
    const wrapper = await mountDialog(FunctionTriggerModal, {
      attachTo: document.body,
      props: { open: true, projectId: 'p1', trigger },
      global: { stubs: { ...uiStubs, ...realDialogStubs, ...realSelectStubs } }
    })
    await flushPromises()
    return wrapper
  }

  it('打开即预填当前配置，不被「第一个可用函数」覆盖；类型选择器禁用且保留标签', async () => {
    const wrapper = await setupEdit(existing)
    const vm = wrapper.vm as unknown as ModalVm
    expect(inDialog().text()).toContain('编辑触发器')
    expect(inDialog().text()).not.toContain('新建触发器')
    expect(inDialog().text()).toContain('事件类型')
    expect((inDialog().get('#trigger-target').element as HTMLInputElement).value).toBe('images/')
    expect((inDialog().get('#trigger-events').element as HTMLInputElement).value).toBe('create,delete')
    expect((inDialog().get('#trigger-filter').element as HTMLInputElement).value).toBe('size>1')
    expect(vm.form).toMatchObject({ kind: 'object_event', funcFile: 'handler', funcExport: 'Handle', enabled: false })
    expect(inDialog().get('[data-slot="switch"]').attributes('data-state')).toBe('unchecked')
    expect((selectTriggers()[0] as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('保存走 PATCH（不是 POST），载荷含全部字段，成功后提示「触发器已更新」并关闭', async () => {
    const wrapper = await setupEdit(existing)
    await inDialog().get('#trigger-filter').setValue('  size>100  ')
    await inDialog().get('#trigger-events').setValue('create, update')
    await okModal()
    await flushPromises()
    expect(api.triggers.create).not.toHaveBeenCalled()
    expect(api.triggers.patch).toHaveBeenCalledTimes(1)
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 't1', {
      kind: 'object_event',
      target: 'images/',
      events: ['create', 'update'],
      funcFile: 'handler',
      funcExport: 'Handle',
      filter: 'size>100',
      enabled: false
    })
    expect(toast.success).toHaveBeenCalledWith('触发器已更新')
    expect(wrapper.emitted('saved')).toHaveLength(1)
    expect(wrapper.emitted('update:open')?.at(-1)).toEqual([false])
    wrapper.unmount()
  })

  it('HTTP 类型触发器编辑：不显示目标，PATCH 的 target 为空', async () => {
    const wrapper = await setupEdit({ ...existing, kind: 'http', target: '', events: ['*'], filter: '' })
    expect(inDialog().find('#trigger-target').exists()).toBe(false)
    await okModal()
    await flushPromises()
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 't1', expect.objectContaining({ kind: 'http', target: '' }))
    wrapper.unmount()
  })

  it('保存失败：展示错误、保持打开、不触发 saved', async () => {
    api.triggers.patch.mockRejectedValueOnce(new Error('filter invalid'))
    const wrapper = await setupEdit(existing)
    await okModal()
    await flushPromises()
    expect(inDialog().text()).toContain('filter invalid')
    expect(toast.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(wrapper.emitted('update:open')).toBeUndefined()
    wrapper.unmount()
  })

  it.each([
    ['已删除', [fn('alpha')]],
    ['未发布', [fn('alpha'), { ...fn('handler'), published: false, activeVersion: 0 }]]
  ])('原云函数%s：不静默换成别的函数，提示重选，选择有效函数前不可保存', async (_label, functions) => {
    const wrapper = await setupEdit(existing, functions)
    const vm = wrapper.vm as unknown as ModalVm
    expect(vm.form.funcFile).toBe('')
    expect(vm.form.funcExport).toBe('')
    expect(vm.canSave).toBe(false)
    expect(inDialog().text()).toContain('请重新选择')
    expect(api.triggers.patch).not.toHaveBeenCalled()

    vm.selectFunction('alpha')
    await flushPromises()
    expect(vm.canSave).toBe(true)
    await okModal()
    await flushPromises()
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 't1', expect.objectContaining({ funcFile: 'alpha', funcExport: 'Handle' }))
    wrapper.unmount()
  })

  it('原导出已不存在：清空导出并要求重选，不悄悄换成其它导出', async () => {
    const wrapper = await setupEdit(existing, [{ ...fn('handler'), exports: ['Other', 'More'] }])
    const vm = wrapper.vm as unknown as ModalVm
    expect(vm.form.funcFile).toBe('handler')
    expect(vm.form.funcExport).toBe('')
    expect(vm.canSave).toBe(false)
    vm.form.funcExport = 'More'
    expect(vm.canSave).toBe(true)
    wrapper.unmount()
  })

  it('云函数列表加载失败不清空原绑定；重试成功后保持原函数', async () => {
    api.gofunctions.list.mockRejectedValueOnce(new Error('functions offline'))
    const wrapper = await mountDialog(FunctionTriggerModal, {
      attachTo: document.body,
      props: { open: true, projectId: 'p1', trigger: existing },
      global: { stubs: { ...uiStubs, ...realDialogStubs, ...realSelectStubs } }
    })
    await flushPromises()
    const vm = wrapper.vm as unknown as ModalVm
    expect(inDialog().text()).toContain('functions offline')
    expect(vm.form.funcFile).toBe('handler')
    expect(vm.canSave).toBe(false)

    api.gofunctions.list.mockResolvedValue([fn('alpha'), fn('handler')])
    await vm.loadFunctions()
    expect(vm.form.funcFile).toBe('handler')
    expect(vm.form.funcExport).toBe('Handle')
    expect(vm.canSave).toBe(true)
    wrapper.unmount()
  })

  it('编辑后再以创建模式打开：表单回到默认值，保存走 POST', async () => {
    const wrapper = await setupEdit(existing)
    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true, trigger: null })
    await flushPromises()
    const vm = wrapper.vm as unknown as ModalVm
    expect(inDialog().text()).toContain('新建触发器')
    expect(vm.form).toMatchObject({ kind: 'record_change', target: '*', filter: '', enabled: true })
    expect(vm.eventsText).toBe('*')
    expect((selectTriggers()[0] as HTMLButtonElement).disabled).toBe(false)
    await okModal()
    await flushPromises()
    expect(api.triggers.create).toHaveBeenCalledTimes(1)
    expect(api.triggers.patch).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('切换编辑对象：表单按新触发器重新预填', async () => {
    const wrapper = await setupEdit(existing)
    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true, trigger: { ...existing, id: 't2', target: 'docs/', filter: 'x' } })
    await flushPromises()
    expect((inDialog().get('#trigger-target').element as HTMLInputElement).value).toBe('docs/')
    expect((inDialog().get('#trigger-filter').element as HTMLInputElement).value).toBe('x')
    await okModal()
    await flushPromises()
    expect(api.triggers.patch).toHaveBeenCalledWith('p1', 't2', expect.objectContaining({ target: 'docs/' }))
    wrapper.unmount()
  })

  it('创建模式不受影响：标题为「新建触发器」，保存成功提示「触发器已创建」', async () => {
    const wrapper = await setup()
    await flushPromises()
    expect(inDialog().text()).toContain('新建触发器')
    expect((selectTriggers()[0] as HTMLButtonElement).disabled).toBe(false)
    await okModal()
    await flushPromises()
    expect(toast.success).toHaveBeenCalledWith('触发器已创建')
    expect(api.triggers.patch).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
