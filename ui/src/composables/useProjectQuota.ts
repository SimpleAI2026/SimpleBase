import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { ADMIN_PROJECT_ID, useProjectStore } from '@/stores/project'

export const USER_PROJECT_LIMIT = 2

/** 普通用户的非个人项目配额；其他角色和 API Key 通道不应用。 */
export function useProjectQuota() {
  const auth = useAuthStore()
  const project = useProjectStore()
  const applies = computed(() => auth.isUser)
  const used = computed(() => {
    if (!applies.value) return 0
    return project.projects.filter((p) => p.id && p.id !== ADMIN_PROJECT_ID && p.personal !== true).length
  })
  const remaining = computed(() => (applies.value ? Math.max(USER_PROJECT_LIMIT - used.value, 0) : 0))
  const quotaExceeded = computed(() => applies.value && used.value >= USER_PROJECT_LIMIT)
  const canCreateProject = computed(() => auth.canCreateProject && !quotaExceeded.value)

  return {
    applies,
    used,
    remaining,
    quotaExceeded,
    canCreateProject,
    refresh: () => project.loadProjects()
  }
}
