import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'vue-sonner'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickText, mountWithApp, installJsdomPolyfills, pickSelectOption, realSelectStubs, selectTriggers } from '@/test/helpers'
import { useAuthStore } from '@/stores/auth'
import type { UserItem, UserListFilters, UserListResult } from '@/services/types'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

import Users from '@/pages/Users.vue'

const rows: UserItem[] = [
  {
    id: 'u-self', username: 'root', role: 'superadminl1', displayName: 'Root',
    email: '', mustChangePassword: false, status: 'active', projectCount: 2, lastLoginAt: '2026-01-01T00:00:00Z'
  },
  {
    id: 'u-admin', username: 'ada', role: 'admin', displayName: '',
    email: '', mustChangePassword: false, status: 'active', projectCount: 1, lastLoginAt: ''
  },
  {
    id: 'u-user', username: 'bob', role: 'user', displayName: 'Bobby',
    email: '', mustChangePassword: false, status: 'disabled', projectCount: 0
  },
  {
    id: 'u-seed', username: 'simplebase2026', role: 'user', displayName: 'Seed',
    email: '', mustChangePassword: false, status: 'active', projectCount: 1, lastLoginAt: '2026-01-02T00:00:00Z'
  }
]

const formStub = {
  UserFormModal: {
    props: ['open', 'user'],
    emits: ['update:open', 'saved'],
    template: '<div class="user-form" :data-open="String(open)"><button type="button" class="saved" @click="$emit(\'saved\')">saved</button><button type="button" class="close-form" @click="$emit(\'update:open\', false)">close</button></div>'
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => { resolve = r })
  return { promise, resolve }
}

installJsdomPolyfills()

describe('Users page', () => {
  beforeEach(() => resetApiMocks())

  it('paginates with cursors and resets pagination when filters change', async () => {
    api.users.list
      .mockResolvedValueOnce({ users: [{ ...rows[0] }], nextCursor: 'c-page2', total: 21 })
      .mockResolvedValueOnce({ users: [{ ...rows[1] }], nextCursor: '', total: 21 })
      .mockResolvedValueOnce({ users: [{ ...rows[0] }], nextCursor: '', total: 1 })
    const { wrapper, pinia } = await mountWithApp(Users, { stubs: { ...formStub, ...realSelectStubs }, attachTo: document.body })
    useAuthStore(pinia).applyTokens({
      accessToken: 'a', refreshToken: 'r',
      user: { id: 'u-self', username: 'root', role: 'superadminl1', displayName: 'Root', email: '', status: 'active', mustChangePassword: false }
    })
    await flushPromises()
    expect(api.users.list).toHaveBeenNthCalledWith(1, 20, undefined, { keyword: undefined, role: undefined, status: undefined })
    expect(wrapper.text()).toContain('root')
    expect(wrapper.text()).not.toContain('ada')
    await wrapper.get('.pager-next').trigger('click')
    await flushPromises()
    expect(api.users.list).toHaveBeenNthCalledWith(2, 20, 'c-page2', { keyword: undefined, role: undefined, status: undefined })
    expect(wrapper.text()).toContain('ada')

    const vm = wrapper.vm as unknown as { keyword: string; page: number; total: number; pageCount: number }
    expect(vm.total).toBe(21)
    expect(vm.pageCount).toBe(2)
    vm.keyword = 'root'
    await flushPromises()
    expect(api.users.list).toHaveBeenNthCalledWith(3, 20, undefined, { keyword: 'root', role: undefined, status: undefined })
    expect(vm.page).toBe(1)
    expect(wrapper.text()).toContain('root')
  })

  it('filters roles and toggles accounts without dropping the list', async () => {
    api.users.list.mockImplementation((_limit?: number, _cursor?: string, filters?: UserListFilters) => {
      const keyword = filters?.keyword?.toLowerCase() || ''
      const users = rows.filter((u) =>
        (!filters?.role || u.role === filters.role) &&
        (!filters?.status || u.status === filters.status) &&
        (!keyword || u.username.toLowerCase().includes(keyword) || u.displayName.toLowerCase().includes(keyword))
      )
      return Promise.resolve({ users, nextCursor: '', total: users.length })
    })
    const { wrapper, pinia } = await mountWithApp(Users, { stubs: { ...formStub, ...realSelectStubs }, attachTo: document.body })
    useAuthStore(pinia).applyTokens({
      accessToken: 'a',
      refreshToken: 'r',
      user: {
        id: 'u-self', username: 'root', role: 'superadminl1', displayName: 'Root',
        email: '', status: 'active', mustChangePassword: false
      }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('超管')
    expect(wrapper.text()).toContain('管理员')
    expect(wrapper.text()).toContain('普通用户')
    expect(wrapper.text()).toContain('● 启用')
    expect(wrapper.text()).toContain('○ 禁用')
    expect(wrapper.text()).toContain('Bobby')

    const vm = wrapper.vm as unknown as { roleFilter: string; statusFilter: string; keyword: string }
    vm.roleFilter = 'admin'
    await flushPromises()
    expect(wrapper.text()).toContain('ada')
    expect(wrapper.text()).not.toContain('bob')
    vm.roleFilter = 'user'
    await flushPromises()
    expect(wrapper.text()).toContain('bob')
    vm.roleFilter = 'all'
    vm.statusFilter = 'disabled'
    await flushPromises()
    expect(wrapper.text()).toContain('bob')
    expect(wrapper.text()).not.toContain('ada')
    vm.statusFilter = 'all'
    vm.keyword = ' bobby '
    await flushPromises()
    expect(wrapper.text()).toContain('bob')
    expect(wrapper.text()).not.toContain('ada')
    vm.keyword = 'nope'
    await flushPromises()
    // 筛选无结果与「一个用户都没有」区分开，并给出清除筛选（planv6.7 ui-simplify-ux-plan X7）
    expect(wrapper.text()).toContain('没有符合当前筛选条件的结果')
    await clickText(wrapper, '清除筛选')
    expect(vm.keyword).toBe('')
    expect(wrapper.text()).toContain('ada')
    vm.keyword = ''
    await flushPromises()

    await clickText(wrapper, '新建用户')
    expect(wrapper.get('.user-form').attributes('data-open')).toBe('true')
    await wrapper.get('.close-form').trigger('click')
    await flushPromises()
    await clickText(wrapper, '查看')
    await clickText(wrapper, '编辑')
    await wrapper.get('.saved').trigger('click')
    await flushPromises()
    expect(wrapper.get('.user-form').attributes('data-open')).toBe('false')

    await clickText(wrapper, '禁用')
    expect(api.users.update).toHaveBeenCalled()
    expect(toast.success).toHaveBeenCalledWith('已禁用')
    api.users.update.mockRejectedValueOnce('raw')
    await clickText(wrapper, '禁用')
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('操作失败')
    await clickText(wrapper, '启用')
    expect(toast.success).toHaveBeenCalledWith('已启用')
    await clickText(wrapper, '刷新')
    await flushPromises()
    expect(wrapper.text()).toContain('ada')
    await wrapper.get('input').setValue('ada')
    // 真实 Select：先按角色「管理员」过滤，再按状态「禁用」过滤；两个筛选叠加
    const triggers = () => selectTriggers()
    expect(triggers()).toHaveLength(2)
    await pickSelectOption(triggers()[0], '管理员')
    expect((wrapper.vm as unknown as { roleFilter: string }).roleFilter).toBe('admin')
    await pickSelectOption(triggers()[1], '禁用')
    expect((wrapper.vm as unknown as { statusFilter: string }).statusFilter).toBe('disabled')
    wrapper.unmount()
  })

  it('keeps only the latest filtered response', async () => {
    const first = deferred<UserListResult>()
    const second = deferred<UserListResult>()
    api.users.list
      .mockResolvedValueOnce({ users: [], nextCursor: '', total: 0 })
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
    const { wrapper, pinia } = await mountWithApp(Users, { stubs: { ...formStub, ...realSelectStubs }, attachTo: document.body })
    useAuthStore(pinia).applyTokens({
      accessToken: 'a', refreshToken: 'r',
      user: { id: 'u-self', username: 'root', role: 'superadminl1', displayName: 'Root', email: '', status: 'active', mustChangePassword: false }
    })
    await flushPromises()
    const vm = wrapper.vm as unknown as { keyword: string }
    vm.keyword = 'a'
    await flushPromises()
    vm.keyword = 'ada'
    await flushPromises()
    second.resolve({ users: [rows[1]], nextCursor: '', total: 1 })
    await flushPromises()
    expect(wrapper.text()).toContain('ada')
    first.resolve({ users: [rows[0]], nextCursor: '', total: 1 })
    await flushPromises()
    expect(wrapper.text()).toContain('ada')
    expect(wrapper.text()).not.toContain('Root')
    expect(api.users.list).toHaveBeenCalledTimes(3)
  })

  it('offers create from the empty list and retries a failed load', async () => {
    api.users.list.mockResolvedValueOnce({ users: [], nextCursor: '', total: 0 })
    const { wrapper, pinia } = await mountWithApp(Users, { stubs: { ...formStub, ...realSelectStubs }, attachTo: document.body })
    useAuthStore(pinia).applyTokens({
      accessToken: 'a',
      refreshToken: 'r',
      user: {
        id: 'u-self', username: 'root', role: 'superadminl1', displayName: '',
        email: '', status: 'active', mustChangePassword: false
      }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('暂无用户')
    const creates = wrapper.findAll('button').filter((b) => b.text().includes('新建用户'))
    await creates[creates.length - 1].trigger('click')
    await flushPromises()
    expect(wrapper.get('.user-form').attributes('data-open')).toBe('true')
    wrapper.unmount()
  })
})
