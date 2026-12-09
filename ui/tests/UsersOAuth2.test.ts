import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import Users from '@/pages/Users.vue'
import EndUsersPanel from '@/components/platform/EndUsersPanel.vue'
import OAuth2ProvidersPanel from '@/components/platform/OAuth2ProvidersPanel.vue'
import { useAuthStore } from '@/stores/auth'
import { useProjectStore } from '@/stores/project'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickAlertDialog, clickTab, installJsdomPolyfills, mountWithApp, realAlertDialogStubs } from '@/test/helpers'

vi.mock('@/services/api', async () => {
  const module = await import('@/test/api-mock')
  return { api: module.api }
})

const providerConfig = {
  providers: [{ name: 'google', displayName: 'Google', enabled: false, configured: true, clientId: 'client-id', secretConfigured: true }],
  callbackUrl: 'https://api.example.com/v1/projects/p1/end-users/oauth2/callback',
  returnOrigins: ['https://app.example.com'],
  autoSignup: true
}

installJsdomPolyfills()

describe('OAuth2 provider management', () => {
  beforeEach(() => {
    resetApiMocks()
    api.oauth2.list.mockResolvedValue(providerConfig)
  })

  it('loads callback/settings and writes secret only through the password input', async () => {
    const { wrapper } = await mountWithApp(OAuth2ProvidersPanel, {
      props: { projectId: 'p1' }, stubs: { CardContent: false }
    })
    await flushPromises()
    const contents = wrapper.findAll('[data-slot="card-content"]')
    expect(contents).toHaveLength(3)
    for (const content of contents) expect(content.classes()).toContain('p-5')
    expect(wrapper.get<HTMLInputElement>('input[readonly]').element.value).toBe(providerConfig.callbackUrl)
    expect(wrapper.text()).toContain('已配置 secret')
    const secret = wrapper.get<HTMLInputElement>('input[type="password"]')
    expect(secret.element.value).toBe('')
    await secret.setValue('new-secret')
    await wrapper.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(api.oauth2.updateProvider).toHaveBeenCalledWith('p1', 'google', {
      enabled: false, clientId: 'client-id', clientSecret: 'new-secret'
    })
    expect(api.oauth2.list).toHaveBeenCalledTimes(2)

    const origins = wrapper.get('textarea')
    await origins.setValue('https://one.example.com\nhttps://two.example.com')
    await wrapper.findAll('button').filter((button) => button.text() === '保存')[1].trigger('click')
    await flushPromises()
    expect(api.oauth2.updateSettings).toHaveBeenCalled()
  })

  it('shows load errors and reloads when the project changes', async () => {
    api.oauth2.list.mockRejectedValueOnce(new Error('offline'))
    const { wrapper } = await mountWithApp(OAuth2ProvidersPanel, { props: { projectId: 'p1' } })
    await flushPromises()
    expect(wrapper.text()).toContain('offline')
    await wrapper.setProps({ projectId: 'p2' })
    await flushPromises()
    expect(api.oauth2.list).toHaveBeenLastCalledWith('p2')
  })
})

describe('end-user management', () => {
  beforeEach(() => {
    resetApiMocks()
    api.endUsers.list.mockResolvedValue({
      items: [{
        id: 'eu1', externalId: 'alice', displayName: 'Alice', email: 'alice@example.com', status: 'active', createdAt: '2026-01-01T00:00:00Z',
        identities: [{ provider: 'google', providerUserId: 'google-user-1', createdAt: '2026-01-01T00:00:00Z' }]
      }],
      page: 1, pageSize: 20, total: 1
    })
  })

  it('lists identities and requires confirmation before unlinking', async () => {
    const { wrapper } = await mountWithApp(EndUsersPanel, {
      props: { projectId: 'p1' }, stubs: realAlertDialogStubs, attachTo: document.body
    })
    await flushPromises()
    expect(wrapper.text()).toContain('Alice')
    expect(wrapper.text()).toContain('google-user-1')
    await wrapper.findAll('button').find((button) => button.text() === '解除关联')!.trigger('click')
    expect(api.endUsers.unlinkIdentity).not.toHaveBeenCalled()
    await clickAlertDialog('确定')
    await flushPromises()
    expect(api.endUsers.unlinkIdentity).toHaveBeenCalledWith('p1', 'eu1', 'google')
    expect(api.endUsers.list).toHaveBeenCalledTimes(2)
  })
})

describe('user page tab visibility', () => {
  beforeEach(() => resetApiMocks())

  it('keeps platform accounts super-only and selects project tabs for the project owner', async () => {
    const { wrapper, pinia } = await mountWithApp(Users, { stubs: realAlertDialogStubs })
    const project = useProjectStore(pinia)
    project.setProject('p1', 'Project')
    useAuthStore(pinia).applyTokens({
      accessToken: 'a', refreshToken: 'r',
      user: {
        id: 'u1', username: 'owner', role: 'user', displayName: '', email: '', status: 'active', mustChangePassword: false,
        projects: [{ id: 'p1', owner: true }]
      }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('终端用户')
    expect(wrapper.text()).toContain('OAuth2 登录')
    expect(wrapper.text()).not.toContain('平台账号')
    expect(api.users.list).not.toHaveBeenCalled()
    await clickTab(wrapper, 'oauth2')
    await flushPromises()
    expect(api.oauth2.list).toHaveBeenCalledWith('p1')

    project.setProject('p2', 'Other')
    await flushPromises()
    expect(wrapper.text()).toContain('当前身份没有平台账号或当前项目的管理权限')
  })
})
