import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'vue-sonner'
import { api, resetApiMocks } from '@/test/api-mock'
import { uiStubs, cancelModal, inDialog, installJsdomPolyfills, modalOkDisabled, mountDialog, okModal, realDialogStubs } from '@/test/helpers'
import { Select } from '@/components/ui/select'
import CreateProjectModal from '@/components/platform/CreateProjectModal.vue'
import { useAuthStore } from '@/stores/auth'
import { useProjectStore } from '@/stores/project'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

installJsdomPolyfills()

describe('CreateProjectModal', () => {
  beforeEach(() => resetApiMocks())

  it('validates name/id and creates a project', async () => {
    const w = await mountDialog(CreateProjectModal, {
      props: { open: true },
      global: { plugins: [createPinia()], stubs: { ...uiStubs, ...realDialogStubs } }
    })
    // 名称为空时「确定」是禁用的（真实用户点不了）；校验提示只能由回车触发。
    expect(modalOkDisabled()).toBe(true)
    await inDialog().get('#project-name').trigger('keydown.enter')
    expect(toast.warning).toHaveBeenCalledWith('请输入项目名称')

    await inDialog().get('#project-name').setValue('bad/name')
    expect(inDialog().text()).toContain('路径分隔符')
    await inDialog().get('#project-name').setValue('ok')
    await inDialog().get('#project-id').setValue('bad-id!')
    expect(inDialog().text()).toContain('8 位')
    // 非法名称 / ID 同样禁用「确定」
    expect(modalOkDisabled()).toBe(true)
    await inDialog().get('#project-id').setValue('proj-001')
    expect(modalOkDisabled()).toBe(false)
    await okModal()
    await flushPromises()
    expect(api.projects.create).toHaveBeenCalled()
    expect(w.emitted('created')).toBeTruthy()

    api.projects.create.mockRejectedValueOnce(new Error('dup'))
    await w.setProps({ open: false })
    await w.setProps({ open: true })
    await inDialog().get('#project-name').setValue('again')
    await okModal()
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('dup')
  })
  it('引擎下拉默认 DuckDB，选择 SQLite 后随创建请求提交；重新打开恢复默认', async () => {
    const w = await mountDialog(CreateProjectModal, { props: { open: true }, global: { plugins: [createPinia()], stubs: { ...uiStubs, ...realDialogStubs, Select: false, SelectTrigger: false, SelectValue: false, SelectContent: false, SelectItem: false } } })
    const engine = w.getComponent(Select)
    expect(engine.props('modelValue')).toBe('duckdb')
    expect(inDialog().find('[data-project-engine]').exists()).toBe(true)
    engine.vm.$emit('update:modelValue', 'sqlite')
    await inDialog().get('#project-name').setValue('p')
    await okModal()
    await flushPromises()
    expect(api.projects.create).toHaveBeenCalledWith({ name: 'p', id: undefined, engine: 'sqlite' })

    await w.setProps({ open: false })
    await w.setProps({ open: true })
    expect(w.getComponent(Select).props('modelValue')).toBe('duckdb')
    w.unmount()
  })

  it('closes on cancel', async () => {
    const w = await mountDialog(CreateProjectModal, { props: { open: true }, global: { plugins: [createPinia()], stubs: { ...uiStubs, ...realDialogStubs } } })
    await cancelModal()
    expect(w.emitted('update:open')).toBeTruthy()
    w.unmount()
  })

  it('blocks submission at the personal quota', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const auth = useAuthStore()
    auth.user = { id: 'u', username: 'user', role: 'user', displayName: 'User', email: '', status: 'active', mustChangePassword: false }
    auth.accessToken = 'token'
    useProjectStore().projects = [
      { id: 'my', name: 'myspace', personal: true, createdAt: 't' },
      { id: 'p1', name: 'One', createdAt: 't' },
      { id: 'p2', name: 'Two', createdAt: 't' }
    ]
    const w = await mountDialog(CreateProjectModal, { props: { open: true }, global: { plugins: [pinia], stubs: { ...uiStubs, ...realDialogStubs } } })
    await inDialog().get('#project-name').setValue('Three')
    expect(modalOkDisabled()).toBe(true)
    expect(inDialog().text()).toContain('2/2')
    await inDialog().get('#project-name').trigger('keydown.enter')
    expect(api.projects.create).not.toHaveBeenCalled()
    w.unmount()
  })

  it('refreshes projects after a server-side quota rejection', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const auth = useAuthStore()
    auth.user = { id: 'u', username: 'user', role: 'user', displayName: 'User', email: '', status: 'active', mustChangePassword: false }
    auth.accessToken = 'token'
    useProjectStore().projects = [
      { id: 'my', name: 'myspace', personal: true, createdAt: 't' },
      { id: 'p1', name: 'One', createdAt: 't' }
    ]
    api.projects.create.mockRejectedValueOnce(Object.assign(new Error('quota'), { status: 403, code: 'project_quota_exceeded' }))
    api.projects.list.mockResolvedValueOnce([
      { id: 'my', name: 'myspace', personal: true, createdAt: 't' },
      { id: 'p1', name: 'One', createdAt: 't' },
      { id: 'p2', name: 'Two', createdAt: 't' }
    ])
    const w = await mountDialog(CreateProjectModal, { props: { open: true }, global: { plugins: [pinia], stubs: { ...uiStubs, ...realDialogStubs } } })
    await inDialog().get('#project-name').setValue('Two')
    await okModal()
    await flushPromises()
    expect(api.projects.list).toHaveBeenCalled()
    expect(toast.error).toHaveBeenCalledWith('已达到非个人项目上限（2/2），请先减少现有项目')
    expect(w.emitted('created')).toBeFalsy()
    w.unmount()
  })

})
