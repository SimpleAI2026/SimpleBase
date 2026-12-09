import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ExternalDataSourceCard from '@/components/databases/ExternalDataSourceCard.vue'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickAlertDialog, installJsdomPolyfills, mountWithApp, okModal, pickSelectOption, realAlertDialogStubs, realDialogStubs, realSelectStubs, waitDialog } from '@/test/helpers'

vi.mock('@/services/api', async () => {
  const module = await import('@/test/api-mock')
  return { api: module.api }
})

const item = { id: 'ds1', kind: 'postgres' as const, host: 'db.example.com', port: 5432, database: 'app', username: 'app', readOnly: true, status: 'ready' }

interface ExternalCardVm {
  open: boolean
  form: { kind: 'postgres'; host: string; port: string; database: string; username: string; password: string; credentialRef: string; readOnly: boolean }
  databases: string[]
  formError: string
  submit: (mode: 'probe' | 'attach') => Promise<void>
}

installJsdomPolyfills()

describe('ExternalDataSourceCard', () => {
  beforeEach(() => resetApiMocks())

  it('attaches a data source without echoing its password', async () => {
    api.dataSources.list.mockResolvedValue([])
    const { wrapper } = await mountWithApp(ExternalDataSourceCard, {
      props: { projectId: 'p1' }, stubs: { ...realDialogStubs, ...realSelectStubs }, attachTo: document.body
    })
    await flushPromises()
    expect(wrapper.text()).toContain('尚未挂接外部数据源')
    const vm = wrapper.vm as unknown as ExternalCardVm
    vm.open = true
    vm.form = { kind: 'postgres', host: 'db.example.com', port: '5432', database: '', username: 'app', password: 'secret', credentialRef: '', readOnly: true }
    await flushPromises()
    expect(document.body.querySelector('input[type="password"]')).toBeTruthy()
    await vm.submit('probe')
    await flushPromises()
    expect(api.dataSources.probe).toHaveBeenCalledWith('p1', {
      kind: 'postgres', host: 'db.example.com', port: 5432, database: '', username: 'app', password: 'secret', credentialRef: undefined, readOnly: true
    })
    expect(vm.form.database).toBe('app')
    await okModal()
    await flushPromises()
    expect(api.dataSources.attach).toHaveBeenCalledWith('p1', {
      kind: 'postgres', host: 'db.example.com', port: 5432, database: 'app', username: 'app', password: 'secret', credentialRef: undefined, readOnly: true
    })
    expect(wrapper.text()).not.toContain('secret')
  })

  it('orders User before Database and fills the database select after probing', async () => {
    api.dataSources.probe.mockResolvedValue(['app', 'analytics'])
    const { wrapper } = await mountWithApp(ExternalDataSourceCard, {
      props: { projectId: 'p1' }, stubs: { ...realDialogStubs, ...realSelectStubs, FieldLabel: false }, attachTo: document.body
    })
    const vm = wrapper.vm as unknown as ExternalCardVm
    await wrapper.findAll('button').find((button) => button.text() === '挂接数据源')!.trigger('click')
    vm.form = { kind: 'postgres', host: 'db.example.com', port: '5432', database: '', username: 'app', password: 'secret', credentialRef: '', readOnly: true }
    await waitDialog()
    const labels = Array.from(document.body.querySelectorAll('[data-slot="field-label"]')).map((label) => label.textContent?.trim())
    expect(labels.indexOf('User')).toBeLessThan(labels.indexOf('Database'))
    const footerButtons = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[data-slot="dialog-footer"] button'))
    expect(footerButtons.map((button) => button.textContent?.trim())).toEqual(['取消', '探测', '确定'])
    footerButtons[1].click()
    await flushPromises()
    expect(document.body.textContent).toContain('连接成功，发现 2 个可访问的数据库')
    const triggers = document.body.querySelectorAll<HTMLElement>('[data-slot="select-trigger"]')
    await pickSelectOption(triggers[1], 'analytics')
    expect(vm.form.database).toBe('analytics')
    expect(api.dataSources.attach).not.toHaveBeenCalled()
    footerButtons[0].click()
    await flushPromises()
    expect(vm.open).toBe(false)
  })

  it('keeps the modal uncommitted and shows an error when probing fails', async () => {
    api.dataSources.probe.mockRejectedValue(new Error('connection refused'))
    const { wrapper } = await mountWithApp(ExternalDataSourceCard, {
      props: { projectId: 'p1' }, stubs: realAlertDialogStubs, attachTo: document.body
    })
    const vm = wrapper.vm as unknown as ExternalCardVm
    vm.open = true
    vm.form = { kind: 'postgres', host: 'db.example.com', port: '5432', database: '', username: 'app', password: 'secret', credentialRef: '', readOnly: true }
    await flushPromises()
    await vm.submit('probe')
    expect(vm.formError).toBe('connection refused')
    expect(vm.databases).toEqual([])
    expect(vm.open).toBe(true)
    expect(api.dataSources.attach).not.toHaveBeenCalled()
  })

  it('shows public connection details and information_schema columns; detach needs confirmation', async () => {
    api.dataSources.list.mockResolvedValue([item])
    api.dataSources.metadata.mockResolvedValue([{ name: 'users', columns: [{ name: 'id', dataType: 'uuid' }] }])
    const { wrapper } = await mountWithApp(ExternalDataSourceCard, {
      props: { projectId: 'p1' }, stubs: { ...realAlertDialogStubs, CardContent: false }, attachTo: document.body
    })
    await flushPromises()
    const content = wrapper.get('[data-testid="external-data-source"]').element.closest('[data-slot="card-content"]')
    expect(content?.classList.contains('p-5')).toBe(true)
    expect(wrapper.text()).toContain('app @ db.example.com:5432 / app')
    await wrapper.findAll('button').find((button) => button.text() === '表 / 列')!.trigger('click')
    await flushPromises()
    expect(api.dataSources.metadata).toHaveBeenCalledWith('p1', 'ds1')
    expect(wrapper.text()).toContain('id: uuid')
    await wrapper.findAll('button').find((button) => button.text() === '删除')!.trigger('click')
    expect(api.dataSources.remove).not.toHaveBeenCalled()
    await clickAlertDialog('确定')
    await flushPromises()
    expect(api.dataSources.remove).toHaveBeenCalledWith('p1', 'ds1')
  })
})
