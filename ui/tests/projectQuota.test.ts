import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import { USER_PROJECT_LIMIT, useProjectQuota } from '@/composables/useProjectQuota'
import { toProjectItem } from '@/services/converters/platform'
import type { UserRole } from '@/services/types'
import { useAuthStore } from '@/stores/auth'
import { ADMIN_PROJECT_ID, useProjectStore } from '@/stores/project'

function setRole(role?: UserRole) {
  const auth = useAuthStore()
  auth.user = role
    ? { id: 'u1', username: 'user', role, displayName: 'User', email: '', status: 'active', mustChangePassword: false }
    : null
}

describe('useProjectQuota', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    const project = useProjectStore()
    project.projects = [
      { id: 'personal', name: 'myspace', personal: true, createdAt: 't' },
      { id: 'same-name', name: 'myspace', personal: false, createdAt: 't' },
      { id: 'ordinary', name: 'Shop', createdAt: 't' },
      { id: ADMIN_PROJECT_ID, name: 'admin', createdAt: 't' }
    ]
  })

  it('counts only non-personal projects for a regular user', () => {
    setRole('user')
    const quota = useProjectQuota()
    expect(quota.applies.value).toBe(true)
    expect(quota.used.value).toBe(2)
    expect(quota.remaining.value).toBe(0)
    expect(quota.quotaExceeded.value).toBe(true)
    expect(quota.canCreateProject.value).toBe(false)
    expect(USER_PROJECT_LIMIT).toBe(2)

    useProjectStore().projects = [{ id: 'personal', name: 'myspace', personal: true, createdAt: 't' }]
    expect(quota.used.value).toBe(0)
    expect(quota.remaining.value).toBe(2)
    expect(quota.canCreateProject.value).toBe(true)
  })

  it('does not expose a personal quota to admins, super admins, or API Key mode', () => {
    setRole('superadminl1')
    let quota = useProjectQuota()
    expect(quota.applies.value).toBe(false)
    expect(quota.quotaExceeded.value).toBe(false)
    expect(quota.canCreateProject.value).toBe(true)

    setRole('admin')
    quota = useProjectQuota()
    expect(quota.applies.value).toBe(false)
    expect(quota.canCreateProject.value).toBe(false)

    setRole(undefined)
    quota = useProjectQuota()
    expect(quota.applies.value).toBe(false)
    expect(quota.used.value).toBe(0)
    expect(quota.canCreateProject.value).toBe(true)
  })

  it('uses the personal flag rather than the project name', () => {
    const list = [
      toProjectItem({ id: 'one', name: 'myspace', personal: true }),
      toProjectItem({ id: 'two', name: 'myspace', personal: false })
    ]
    expect(list.map((p) => p.personal)).toEqual([true, false])
  })
})
