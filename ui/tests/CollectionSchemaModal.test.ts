import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'vue-sonner'
import { api, resetApiMocks } from '@/test/api-mock'
import { alertDialogEl, clickAlertDialog, installJsdomPolyfills, realAlertDialogStubs, uiStubs, mountDialog, okModal, realDialogStubs, inDialog } from '@/test/helpers'
import CollectionSchemaModal from '@/components/databases/CollectionSchemaModal.vue'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

async function mountSchema() {
  // 真实 ConfirmAction + AlertDialog：「保存前确认变更」与「注销 Schema」都是真实确认框
  return await mountDialog(CollectionSchemaModal, {
    attachTo: document.body,
    props: { open: true, projectId: 'p', databaseId: 'd', collection: 'users' },
    global: { stubs: { ...uiStubs, ...realDialogStubs, ...realAlertDialogStubs } }
  })
}

installJsdomPolyfills()

describe('CollectionSchemaModal', () => {
  beforeEach(() => resetApiMocks())

  it('loads, edits, dry-runs and saves a schema', async () => {
    api.db.getCollectionSchema.mockResolvedValue({
      name: 'users',
      fields: [{ name: 'email', type: 'email', required: true, unique: true, hidden: false, readonly: false, options: { min: 3, max: 100 } }]
    })
    api.db.putCollectionSchema
      .mockResolvedValueOnce({ invalid: [], scanned: 1, truncated: false })
      .mockResolvedValueOnce({ name: 'users', fields: [] })
    const w = await mountSchema()
    await flushPromises()
    expect(inDialog().find('input').element.value).toBe('email')
    await inDialog().findAll('button').find((b) => b.text().includes('添加字段'))!.trigger('click')
    const inputs = inDialog().findAll('input')
    await inputs[6].setValue('age')
    await okModal()
    await flushPromises()
    expect(alertDialogEl()!.textContent).toContain('新增 age')
    await clickAlertDialog('确定')
    expect(api.db.putCollectionSchema).toHaveBeenCalledTimes(2)
    expect(w.emitted('saved')).toBeTruthy()
    expect(toast.success).toHaveBeenCalledWith('Schema 已保存')
  })

  it('blocks incompatible dry runs and reports JSON errors', async () => {
    api.db.putCollectionSchema.mockResolvedValue({ invalid: [{ id: 'r1', field: 'age', reason: 'field_type_mismatch' }], scanned: 1, truncated: false })
    const w = await mountSchema()
    await flushPromises()
    await inDialog().findAll('button').find((b) => b.text().includes('添加字段'))!.trigger('click')
    await okModal()
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('现有数据有 1 条不兼容记录，未保存')
    expect(api.db.putCollectionSchema).toHaveBeenCalledTimes(1)
    const inputs = inDialog().findAll('input')
    await inputs[2].setValue('{bad')
    await okModal()
    await flushPromises()
    expect(toast.error).toHaveBeenCalled()
  })

  it('handles unregistered schemas, load failures and unregister', async () => {
    api.db.getCollectionSchema.mockRejectedValue(Object.assign(new Error('not found'), { status: 404 }))
    const w = await mountSchema()
    await flushPromises()
    expect(inDialog().text()).toContain('暂无字段')
    api.db.getCollectionSchema.mockRejectedValueOnce(new Error('load'))
    await w.setProps({ collection: 'other' })
    await flushPromises()
    expect(inDialog().text()).toContain('load')
    api.db.getCollectionSchema.mockResolvedValue({ name: 'users', fields: [] })
    await w.setProps({ collection: 'users' })
    await flushPromises()
    await inDialog().findAll('button').find((b) => b.text() === '注销 Schema')!.trigger('click')
    await flushPromises()
    await clickAlertDialog('确定')
    expect(api.db.deleteCollectionSchema).toHaveBeenCalled()
    api.db.deleteCollectionSchema.mockRejectedValueOnce(new Error('delete'))
    await inDialog().findAll('button').find((b) => b.text() === '注销 Schema')!.trigger('click')
    await flushPromises()
    await clickAlertDialog('确定')
    expect(toast.error).toHaveBeenCalledWith('delete')
  })

  it('normalizes date/select/default options and covers truncated or failed saves', async () => {
    api.db.getCollectionSchema.mockResolvedValue({
      name: 'users',
      fields: [
        { name: 'due', type: 'date', required: false, unique: false, hidden: false, readonly: false, options: {} },
        { name: 'state', type: 'select', required: false, unique: false, hidden: false, readonly: false, options: { values: ['open'] } }
      ]
    })
    api.db.putCollectionSchema.mockResolvedValue({ invalid: [], scanned: 0, truncated: false })
    const w = await mountSchema()
    await flushPromises()
    const inputs = inDialog().findAll('input')
    await inputs[1].setValue('"2026-01-01T00:00:00Z"')
    await inputs[2].setValue('2026-01-01T00:00:00Z')
    await inputs[3].setValue('2027-01-01T00:00:00Z')
    await inputs[7].setValue('"open"')
    await inputs[11].setValue('open,closed')
    await okModal()
    await flushPromises()
    const payload = api.db.putCollectionSchema.mock.calls.at(-1)?.[2]
    expect(payload?.fields[0].options.min).toBe('2026-01-01T00:00:00Z')
    expect(payload?.fields[1].options.values).toEqual(['open', 'closed'])

    api.db.putCollectionSchema.mockResolvedValueOnce({ invalid: [], scanned: 1, truncated: true })
    await okModal()
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('现有数据有 0 条不兼容记录，未保存')
    api.db.putCollectionSchema.mockRejectedValueOnce('bad')
    await okModal()
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('Schema 保存失败')
  })

  it('loads and saves the collection access rule', async () => {
    api.db.getCollectionAccess.mockResolvedValue({ mode: 'owner_write', ownerField: 'user_id', enforced: true })
    api.db.putCollectionAccess.mockResolvedValue({ mode: 'owner_write', ownerField: 'user_id', enforced: true })
    await mountSchema()
    await flushPromises()
    const owner = inDialog().find('[data-testid="collection-access-owner"]').element as HTMLInputElement
    expect(owner.value).toBe('user_id')
    await inDialog().find('[data-testid="save-collection-access"]').trigger('click')
    await flushPromises()
    expect(api.db.putCollectionAccess).toHaveBeenCalledWith('p', 'd', 'users', { mode: 'owner_write', ownerField: 'user_id' })
    expect(toast.success).toHaveBeenCalledWith('行级访问规则已保存')

    api.db.putCollectionAccess.mockRejectedValueOnce(new Error('rule failed'))
    await inDialog().find('[data-testid="save-collection-access"]').trigger('click')
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('rule failed')
  })

  it('edits operation expressions and previews owner mode without writing it back', async () => {
    const rule = {
      mode: 'owner_write', ownerField: 'user_id', enforced: true,
      rules: { list: 'status = "published"' }
    }
    api.db.getCollectionAccess.mockResolvedValue(rule)
    api.db.putCollectionAccess.mockResolvedValue(rule)
    const w = await mountSchema()
    await flushPromises()
    const list = inDialog().get('[data-testid="collection-access-rule-list"]')
    expect((list.element as HTMLTextAreaElement).value).toBe('status = "published"')
    expect(inDialog().text()).toContain('SQL / KV / 对象存储 / 实时订阅与触发器事件')
    expect(inDialog().text()).toContain('表达式覆盖了 owner 回退')

    await inDialog().get('[data-testid="preview-owner-rules"]').trigger('click')
    const preview = inDialog().get('[data-testid="owner-rule-preview"]')
    expect(preview.text()).toContain('user_id = @request.auth.id')
    expect(preview.findAll('textarea, input')).toHaveLength(0)
    expect(api.db.putCollectionAccess).not.toHaveBeenCalled()
    expect((w.vm as unknown as { accessMode: string }).accessMode).toBe('owner_write')

    await inDialog().get('[data-testid="collection-access-rule-view"]').setValue('user_id = @request.auth.id')
    await inDialog().get('[data-testid="save-collection-access"]').trigger('click')
    await flushPromises()
    expect(api.db.putCollectionAccess).toHaveBeenCalledWith('p', 'd', 'users', {
      mode: 'owner_write', ownerField: 'user_id',
      rules: { list: 'status = "published"', view: 'user_id = @request.auth.id' }
    })

    api.db.putCollectionAccess.mockRejectedValueOnce(new Error('invalid rule'))
    await inDialog().get('[data-testid="save-collection-access"]').trigger('click')
    await flushPromises()
    expect(inDialog().text()).toContain('invalid rule')
  })

  it('edits vector dimensions in the schema payload', async () => {
    api.db.getCollectionSchema.mockResolvedValue({
      name: 'users',
      fields: [{ name: 'embedding', type: 'vector', required: false, unique: false, hidden: false, readonly: false, options: { dimensions: 2 } }]
    })
    api.db.putCollectionSchema.mockResolvedValue({ invalid: [], scanned: 0, truncated: false })
    await mountSchema()
    await flushPromises()
    const dimensions = inDialog().get('input[type="number"]')
    expect((dimensions.element as HTMLInputElement).value).toBe('2')
    await dimensions.setValue('3')
    await okModal()
    await flushPromises()
    await clickAlertDialog('确定')
    const payload = api.db.putCollectionSchema.mock.calls.at(-1)?.[2]
    expect(payload?.fields[0].options.dimensions).toBe(3)
  })
})
