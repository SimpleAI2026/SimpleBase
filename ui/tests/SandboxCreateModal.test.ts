import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, resetApiMocks } from '@/test/api-mock'
import { uiStubs, cancelModal, closeSelect, inDialog, installJsdomPolyfills, mountDialog, okModal, openSelect, realDialogStubs, realSelectStubs, selectTriggers } from '@/test/helpers'
import type { SandboxCapabilities } from '@/services/types'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

import SandboxCreateModal from '@/components/sandbox/SandboxCreateModal.vue'
import { pickDefaultImage, templateLabel } from '@/components/sandbox/templates'

const capabilities: SandboxCapabilities = {
  available: true, backend: 'fake', images: ['python:3.12-slim'], defaultImage: 'python:3.12-slim',
  cpus: 1, memoryMiB: 512, timeoutDefaultS: 600, timeoutMaxS: 3600, maxFileBytes: 1048576, maxOutputBytes: 65536,
  maxPerProject: 5, terminal: true
}

interface ModalVm {
  name: string
  image: string
  timeoutS: number
  saving: boolean
  valid: boolean
  save: () => Promise<void>
}

installJsdomPolyfills()

describe('SandboxCreateModal', () => {
  beforeEach(() => resetApiMocks())

  it('validates name/timeout and creates with template and timeout', async () => {
    const w = await mountDialog(SandboxCreateModal, { props: { open: false, projectId: 'p', capabilities }, global: { stubs: { ...uiStubs, ...realDialogStubs } } })
    await w.setProps({ open: true })
    await flushPromises()
    const vm = w.vm as unknown as ModalVm
    vm.name = 'BAD'
    await flushPromises()
    expect(vm.valid).toBe(false)
    vm.name = 'ci-run'
    vm.timeoutS = 120
    await flushPromises()
    expect(vm.valid).toBe(true)
    await vm.save()
    expect(api.sandboxes.create).toHaveBeenCalledWith('p', { name: 'ci-run', templateId: 'python:3.12-slim', timeoutS: 120 })
    w.unmount()
  })
})

describe('SandboxCreateModal interactions', () => {
  beforeEach(() => resetApiMocks())

  it('submits through modal ok, closes and emits saved', async () => {
    const w = await mountDialog(SandboxCreateModal, { props: { open: false, projectId: 'p', capabilities }, global: { stubs: { ...uiStubs, ...realDialogStubs } } })
    await w.setProps({ open: true })
    await flushPromises()
    await inDialog().get('[aria-label="沙盒名称"]').setValue('etl')
    await inDialog().get('[aria-label="沙盒存活时间（秒）"]').setValue('900')
    await flushPromises()
    await okModal()
    await flushPromises()
    expect(api.sandboxes.create).toHaveBeenCalledWith('p', { name: 'etl', templateId: 'python:3.12-slim', timeoutS: 900 })
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
    expect(w.emitted('saved')).toHaveLength(1)
    await cancelModal()
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
    w.unmount()
  })

  it('shows name hint, guards invalid/duplicate submits and reports failures', async () => {
    const w = await mountDialog(SandboxCreateModal, { props: { open: true, projectId: 'p', capabilities: null }, global: { stubs: { ...uiStubs, ...realDialogStubs } } })
    const vm = w.vm as unknown as ModalVm
    vm.name = '-bad'
    await flushPromises()
    expect(inDialog().text()).toContain('仅限小写字母')
    await vm.save()
    expect(api.sandboxes.create).not.toHaveBeenCalled()
    vm.name = ''
    vm.timeoutS = 0
    await flushPromises()
    expect(vm.valid).toBe(false)
    vm.timeoutS = 99999
    await flushPromises()
    expect(vm.valid).toBe(false)
    vm.timeoutS = 300
    vm.saving = true
    await vm.save()
    expect(api.sandboxes.create).not.toHaveBeenCalled()
    vm.saving = false
    api.sandboxes.create.mockRejectedValueOnce(new Error('上限'))
    await vm.save()
    expect(api.sandboxes.create).toHaveBeenCalledWith('p', expect.objectContaining({ name: undefined, timeoutS: 300 }))
    api.sandboxes.create.mockRejectedValueOnce('boom')
    await vm.save()
    expect(vm.saving).toBe(false)
    expect(w.emitted('saved')).toBeUndefined()
    // 重新打开时用 capabilities 缺省值重置表单；关闭不重置。
    vm.timeoutS = 120
    await w.setProps({ open: false })
    expect(vm.timeoutS).toBe(120)
    await w.setProps({ open: true })
    expect(vm.timeoutS).toBe(300)
    expect(vm.image).toBe('')
    w.unmount()
  })

  it('uses capability defaults when reopened', async () => {
    const w = await mountDialog(SandboxCreateModal, { props: { open: false, projectId: 'p', capabilities }, global: { stubs: { ...uiStubs, ...realDialogStubs } } })
    const vm = w.vm as unknown as ModalVm
    await w.setProps({ open: true })
    await flushPromises()
    expect(vm.timeoutS).toBe(600)
    expect(vm.image).toBe('python:3.12-slim')
    w.unmount()
  })
})

/** SB-02：默认模板别名（base）不在可选镜像（host）里时，下拉不能初始为空。 */
describe('沙盒默认模板与展示名', () => {
  const caps = (over: Partial<SandboxCapabilities>): SandboxCapabilities => ({ ...capabilities, ...over })
  const aliasCaps = caps({ images: ['host'], defaultImage: 'host', defaultTemplate: 'base' })

  beforeEach(() => resetApiMocks())

  it('pickDefaultImage：default_template 在列表内 → 它；否则 default_image；都不在 → 第一项', () => {
    // 默认模板本身是可选项
    expect(pickDefaultImage(caps({ images: ['a', 'b', 'c'], defaultImage: 'a', defaultTemplate: 'b' }))).toBe('b')
    // 别名不在列表：回退 default_image
    expect(pickDefaultImage(aliasCaps)).toBe('host')
    expect(pickDefaultImage(caps({ images: ['x', 'y'], defaultImage: 'y', defaultTemplate: 'base' }))).toBe('y')
    // 两者都不在列表：取第一项，而不是留空
    expect(pickDefaultImage(caps({ images: ['x', 'y'], defaultImage: 'gone', defaultTemplate: 'base' }))).toBe('x')
    // 没有 default_template 字段（旧后端）
    expect(pickDefaultImage(caps({ images: ['x', 'y'], defaultImage: 'y', defaultTemplate: undefined }))).toBe('y')
    // 没有能力信息 / 没有可选项：空串，提交时省略交给后端
    expect(pickDefaultImage(null)).toBe('')
    expect(pickDefaultImage(caps({ images: [], defaultImage: 'base', defaultTemplate: 'base' }))).toBe('')
  })

  it('templateLabel：默认镜像带别名，其余与没有别名时原样', () => {
    expect(templateLabel(aliasCaps, 'host')).toBe('host (base)')
    // 列表行的 templateId 来自后端 alias 字段：默认镜像的实例返回别名 base，展示名必须与弹窗一致
    expect(templateLabel(aliasCaps, 'base')).toBe('host (base)')
    expect(templateLabel(aliasCaps, 'other')).toBe('other')
    // 别名本身是可选镜像时它指向另一个镜像，不改写
    expect(templateLabel(caps({ images: ['host', 'base'], defaultImage: 'host', defaultTemplate: 'base' }), 'base')).toBe('base')
    // 别名与镜像同名、没有别名、没有能力信息：不加后缀
    expect(templateLabel(caps({ images: ['base'], defaultImage: 'base', defaultTemplate: 'base' }), 'base')).toBe('base')
    expect(templateLabel(caps({ defaultTemplate: undefined }), 'python:3.12-slim')).toBe('python:3.12-slim')
    expect(templateLabel(null, 'host')).toBe('host')
  })

  it('弹窗：default_template=base 且 images=[host] → 初始选中 host，下拉非空，直接提交成功', async () => {
    const w = await mountDialog(SandboxCreateModal, {
      props: { open: false, projectId: 'p', capabilities: aliasCaps },
      global: { stubs: { ...uiStubs, ...realDialogStubs, ...realSelectStubs } }
    })
    await w.setProps({ open: true })
    await flushPromises()
    const vm = w.vm as unknown as ModalVm
    expect(vm.image).toBe('host')
    // 下拉触发器不是空白，选项展示名与列表「模板」列一致
    expect(selectTriggers()[0].textContent).toContain('host (base)')
    const options = await openSelect(selectTriggers()[0])
    expect(options.map((o) => o.textContent?.trim())).toEqual(['host (base)'])
    await closeSelect()

    await vm.save()
    expect(api.sandboxes.create).toHaveBeenCalledWith('p', { name: undefined, templateId: 'host', timeoutS: 600 })
    w.unmount()
  })

  it('弹窗：default_template 本身是可选项 → 初始选中它；两者都不在 → 选中第一项', async () => {
    const w = await mountDialog(SandboxCreateModal, {
      props: { open: false, projectId: 'p', capabilities: caps({ images: ['a', 'b'], defaultImage: 'a', defaultTemplate: 'b' }) },
      global: { stubs: { ...uiStubs, ...realDialogStubs } }
    })
    const vm = w.vm as unknown as ModalVm
    await w.setProps({ open: true })
    await flushPromises()
    expect(vm.image).toBe('b')

    await w.setProps({ open: false })
    await w.setProps({ capabilities: caps({ images: ['x', 'y'], defaultImage: 'gone', defaultTemplate: 'base' }) })
    await w.setProps({ open: true })
    await flushPromises()
    expect(vm.image).toBe('x')
    w.unmount()
  })
})
