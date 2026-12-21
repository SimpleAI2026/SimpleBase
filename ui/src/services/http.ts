import axios from 'axios'
import { i18n, isLocaleCode, t } from '@/locales'
import type { ApiError } from '@/services/types'

/**
 * 构造带 status 与业务 code 的错误。
 *
 * 之前统一 reject `new Error(message)`，调用方拿不到 status/code，
 * 只能把「资源未建立」和「真正的失败」同样当成加载失败展示。
 */
function apiError(message: string, status?: number, code?: string): ApiError {
  const err = new Error(message) as ApiError
  if (status !== undefined) err.status = status
  if (code) err.code = code
  return err
}

const baseURL = import.meta.env.VITE_API_BASE_URL || ''

export { baseURL }

export const http = axios.create({ baseURL, timeout: 15000 })

/* ---------- 登录态 token（login-auth-plan）：access JWT + refresh ---------- */

const ACCESS_KEY = 'sb_access_token'
const REFRESH_KEY = 'sb_refresh_token'
// 兼容旧 API Key 通道（SDK / 程序化调用）；登录态优先。
const API_KEY = 'sb_api_key'

export function getAccessToken(): string {
  return localStorage.getItem(ACCESS_KEY) || ''
}
export function getRefreshToken(): string {
  return localStorage.getItem(REFRESH_KEY) || ''
}
export function setTokens(access: string, refresh: string) {
  localStorage.setItem(ACCESS_KEY, access)
  localStorage.setItem(REFRESH_KEY, refresh)
}
export function clearTokens() {
  localStorage.removeItem(ACCESS_KEY)
  localStorage.removeItem(REFRESH_KEY)
}

/**
 * 当前界面语言（zh-CN / en-US）。作为 Accept-Language 随请求发出，服务端据此决定 Agent 的回复语言。
 * 只发白名单值：i18n 里出现任何其它值都不外发，避免服务端把它当成未知语言处理。
 */
export function getAcceptLanguage(): string {
  const locale = i18n.global.locale.value
  return isLocaleCode(locale) ? locale : ''
}

export function getApiKey(): string {
  return localStorage.getItem(API_KEY) || ''
}
export function setApiKey(key: string) {
  localStorage.setItem(API_KEY, key)
}

// 自动注入 Authorization: Bearer <access_token | api-key>
http.interceptors.request.use((config) => {
  config.headers = config.headers || {}
  const token = getAccessToken() || getApiKey()
  config.headers.Authorization = `Bearer ${token}`
  const language = getAcceptLanguage()
  if (language) config.headers['Accept-Language'] = language
  return config
})

// SPA fallback 防御：后端对不存在的路由返回 HTML，axios 按 text/html 解析后 r.data 为字符串
// 此类响应一律转为错误，避免调用方拿到非预期类型导致 .map() 崩溃
http.interceptors.response.use((r) => {
  // axios 1.x 类型下 content-type 是 string | number | boolean | string[] | AxiosHeaders 联合
  const ct = String(r.headers?.['content-type'] || '')
  if (ct.includes('text/html')) {
    return Promise.reject(apiError(t('error.htmlResponse'), r.status))
  }
  return r
})

// 统一错误信息 + 401 自动 refresh 一次
let refreshing: Promise<string | null> | null = null

async function tryRefresh(): Promise<string | null> {
  const rt = getRefreshToken()
  if (!rt) return null
  if (refreshing) return refreshing
  refreshing = axios
    .post(`${baseURL}/v1/auth/refresh`, { refresh_token: rt }, { timeout: 10000 })
    .then((r) => {
      const access = r.data?.access_token || ''
      const refresh = r.data?.refresh_token || rt
      if (access) setTokens(access, refresh)
      return access || null
    })
    .catch(() => {
      clearTokens()
      return null
    })
    .finally(() => {
      refreshing = null
    })
  return refreshing
}

// 匿名认证端点：这些请求自己携带凭据（用户名密码 / refresh token），
// 收到 401 说明「本次凭据不对」，而不是「已登录会话失效」。
// 若走 markUnauthorized 会清空 token 并弹出登录框+设置框，用户输错一次密码
// 就会被告知去配 API Key。
const ANONYMOUS_AUTH_PATHS = [
  '/v1/auth/login',
  '/v1/auth/refresh',
  // 免认证强制改密：401 表示旧口令错误，不是会话失效。
  '/v1/auth/password/initial'
]

function isAnonymousAuthRequest(url: string | undefined): boolean {
  const path = (url || '').split('?')[0]
  return ANONYMOUS_AUTH_PATHS.some((p) => path.endsWith(p))
}

/**
 * 「提交的口令不对」：后端只在登录 / 初始改密 / 已登录改密这类提交口令的接口上用 401 + invalid_credentials。
 * 它说明本次提交的口令错误，会话本身仍有效，所以不能 refresh 重放、清登录态或弹登录框。
 * 令牌类 401 的码是 unauthenticated / invalid_or_expired_token 等，不受影响，仍走静默刷新；
 * 因此按错误码区分，而不是把 /v1/auth/password 整条路径加进匿名表（那会让过期令牌下改密失去刷新）。
 */
const CREDENTIAL_ERROR_CODE = 'invalid_credentials'

http.interceptors.response.use(
  (r) => r,
  async (e) => {
    const status = e?.response?.status
    const data = e?.response?.data
    const msg = data?.error?.message || data?.message || e?.message || t('error.networkFailed')
    const code = typeof data?.error?.code === 'string' ? data.error.code : undefined
    const cfg = e?.config || {}
    if (isAnonymousAuthRequest(cfg.url) || (status === 401 && code === CREDENTIAL_ERROR_CODE)) {
      return Promise.reject(apiError(msg, status, code))
    }
    if (status === 401 && !cfg.__retried && getAccessToken()) {
      cfg.__retried = true
      const access = await tryRefresh()
      if (access) {
        cfg.headers = cfg.headers || {}
        cfg.headers.Authorization = `Bearer ${access}`
        return http.request(cfg)
      }
      notifyUnauthorized()
      return Promise.reject(apiError(msg, status, code))
    }
    if (status === 401) {
      notifyUnauthorized()
    }
    return Promise.reject(apiError(msg, status, code))
  }
)

/** 统一处理「会话失效」：清登录态并打开登录框（不打开设置框）。 */
function notifyUnauthorized() {
  import('@/stores/auth').then(({ useAuthStore }) => {
    useAuthStore().markUnauthorized()
  })
}
