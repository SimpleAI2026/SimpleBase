import { defineStore } from 'pinia'
import { api } from '../services/api'
import { t } from '../locales'
import {
  clearTokens,
  getAccessToken,
  getApiKey,
  getRefreshToken,
  setApiKey,
  setTokens
} from '../services/http'
import type { ApiError, AuthUser, UserRole } from '../services/types'
import { useProjectStore } from './project'

/** 「模型」已合并进云助手页签（/console/agents?tab=models）。 */
export type SettingsTab = 'connection' | 'storage' | 'backups'

/** 引导账号（后端 bootstrap 创建，受保护：不可在用户页禁用 / 改角色）。 */
export const BOOTSTRAP_USERNAME = 'simplebase2026'

/** 登录态 + 角色（login-auth-plan）。API Key 设置仍保留在 SettingsModal。 */
export const useAuthStore = defineStore('auth', {
  state: () => ({
    accessToken: getAccessToken(),
    refreshToken: getRefreshToken(),
    apiKey: getApiKey(),
    user: null as AuthUser | null,
    /** 最近一次 401 时间戳；Header 提示 / 打开登录 */
    lastUnauthorizedAt: 0,
    /** 登录弹窗开关 */
    loginOpen: false,
    loginReason: '' as string,
    /** 强制改密（must_change_password） */
    mustChangePassword: false,
    /**
     * 用户主动打开的「修改密码」弹窗（UserMenu）。与强制改密分开：
     * 此前借用 mustChangePassword 打开，靠 LoginModal 关闭时还原（planv6.7 ui-simplify-ux-plan B16）。
     */
    passwordDialogOpen: false,
    /**
     * 登录返回 423 时的用户名：此时还没有 token，改密要走免认证的
     * `/v1/auth/password/initial`（§8.2.2），需要把账号带到改密表单。
     */
    pendingUsername: '',
    /** 全局设置 SbModal 开关 */
    settingsOpen: false,
    settingsTab: 'connection' as SettingsTab
  }),
  getters: {
    isAuthenticated: (s) => Boolean(s.accessToken && s.user),
    role: (s): UserRole | '' => (s.user?.role as UserRole) || '',
    isSuper(): boolean {
      return this.role === 'superadminl1'
    },
    /** 角色 admin（只读管理员）。与 project.isAdmin（admin 项目）语义不同。 */
    isAdminRole(): boolean {
      return this.role === 'admin'
    },
    isUser(): boolean {
      return this.role === 'user'
    },
    canManageUsers(): boolean {
      return this.isSuper
    },
    canViewUsers(): boolean {
      return this.isSuper || this.isAdminRole
    },
    canWrite(): boolean {
      // 未登录（API Key 通道）沿旧行为可写；登录态下 admin 只读。
      if (!this.user) return true
      return this.isSuper || this.isUser
    },
    canCreateProject(): boolean {
      if (!this.user) return true
      return this.isSuper || this.isUser
    },
    canManageProject(): boolean {
      if (!this.user) return true
      if (this.isSuper) return true
      const projectId = useProjectStore().id
      return Boolean(projectId && this.user.projects?.some((project) => project.id === projectId && project.owner))
    },
    displayName(): string {
      if (!this.user) return ''
      return this.user.displayName || this.user.username
    }
  },
  actions: {
    openLogin(reason?: string) {
      this.loginReason = reason || ''
      this.loginOpen = true
    },
    closeLogin() {
      this.loginOpen = false
      this.loginReason = ''
    },
    /** 已登录用户主动修改密码（可取消，不影响强制改密状态）。 */
    openPasswordChange() {
      this.passwordDialogOpen = true
    },
    closePasswordChange() {
      this.passwordDialogOpen = false
    },
    markUnauthorized() {
      this.lastUnauthorizedAt = Date.now()
      this.passwordDialogOpen = false
      this.user = null
      clearTokens()
      this.accessToken = ''
      this.refreshToken = ''
      this.pendingUsername = ''
      // 会话失效只弹登录框；设置弹窗由用户从顶栏齿轮自行打开
      // （planv5.0 §2.2：此前同时开两个弹窗，输错密码就会被告知去配 API Key）。
      // 文案走 i18n：这里没有组件上下文，用 i18n.global.t。
      this.openLogin(t('error.codes.unauthorized'))
    },
    /** API Key 通道（Settings 连接页 / SDK 程序化调用） */
    updateKey(key: string) {
      const v = key.trim()
      if (!v) return
      setApiKey(v)
      this.apiKey = v
      this.lastUnauthorizedAt = 0
    },
    applyTokens(pair: {
      accessToken: string
      refreshToken: string
      user: AuthUser
    }) {
      setTokens(pair.accessToken, pair.refreshToken)
      this.accessToken = pair.accessToken
      this.refreshToken = pair.refreshToken
      this.user = pair.user
      this.mustChangePassword = Boolean(pair.user?.mustChangePassword)
      this.pendingUsername = ''
      this.lastUnauthorizedAt = 0
      this.closeLogin()
    },
    /**
     * 登录。423 = 账号处于 must_change_password（后端不发 token），
     * 此时记住用户名并切到改密视图，不算登录失败（§8.2.2）。
     */
    async login(username: string, password: string): Promise<AuthUser | null> {
      try {
        const pair = await api.auth.login({ username, password })
        this.applyTokens(pair)
        return pair.user
      } catch (e) {
        if ((e as ApiError).status === 423) {
          this.pendingUsername = username
          this.mustChangePassword = true
          this.loginReason = ''
          return null
        }
        throw e
      }
    },
    async logout() {
      try {
        await api.auth.logout(this.refreshToken || undefined)
      } catch {
        // 忽略登出网络错误
      }
      this.user = null
      this.accessToken = ''
      this.refreshToken = ''
      clearTokens()
      this.mustChangePassword = false
      this.passwordDialogOpen = false
      this.pendingUsername = ''
      this.openLogin()
    },
    async bootstrap() {
      if (!this.accessToken) {
        this.openLogin()
        return false
      }
      try {
        const me = await api.auth.me()
        this.user = { ...me }
        this.mustChangePassword = Boolean(me.mustChangePassword)
        this.closeLogin()
        return true
      } catch {
        this.user = null
        clearTokens()
        this.accessToken = ''
        this.refreshToken = ''
        this.openLogin()
        return false
      }
    },
    /**
     * 公开页面用的静默会话恢复：只尝试读取当前用户，不主动打开登录框、不清空本地令牌。
     * 401 仍由 http 拦截器统一处理；网络抖动时保留用户后续重试的机会。
     */
    async restore(): Promise<boolean> {
      if (!this.accessToken || this.user) return this.isAuthenticated
      try {
        const me = await api.auth.me()
        this.user = { ...me }
        this.mustChangePassword = Boolean(me.mustChangePassword)
        this.closeLogin()
        return true
      } catch {
        this.user = null
        return false
      }
    },
    async changePassword(oldPassword: string, newPassword: string) {
      await api.auth.changePassword(oldPassword, newPassword)
      this.mustChangePassword = false
      this.passwordDialogOpen = false
    },
    /**
     * 未登录的强制改密（登录返回 423 后）：走免认证端点，
     * 成功后服务端直接返回正式 TokenPair，无需再登录一次。
     */
    async initialPassword(oldPassword: string, newPassword: string) {
      const username = this.pendingUsername || this.user?.username || ''
      if (!username) throw new Error(t('components.login.changeFailed'))
      const pair = await api.auth.initialPassword({ username, oldPassword, newPassword })
      this.applyTokens(pair)
      this.mustChangePassword = false
      return pair.user
    },
    openSettings(opts?: { tab?: SettingsTab }) {
      if (opts?.tab) this.settingsTab = opts.tab
      this.settingsOpen = true
    },
    closeSettings() {
      this.settingsOpen = false
    }
  }
})
