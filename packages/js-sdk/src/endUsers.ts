import type { HttpClient } from './http.js'
import { projectPath } from './http.js'
import { SimpleBaseError } from './errors.js'

export interface EndUserAuthProvider {
  name: string
  display_name: string
}

export interface EndUserAuthMethods {
  password: { enabled: boolean }
  oauth2: { enabled: boolean; providers: EndUserAuthProvider[] }
}

export interface EndUser {
  id: string
  project_id?: string
  sub?: string
  display_name?: string
  email?: string
}

export interface EndUserSession {
  token: string
  expires_in: number
  provider: string
  is_new: boolean
  user: EndUser
}

export interface OAuth2StartResult {
  provider: string
  auth_url: string
  state: string
  expires_in: number
}

export interface OAuth2ExchangeInput {
  loginCode: string
  state: string
}

export interface OAuth2Options {
  returnUrl: string
}

export interface EndUserSessionStore {
  save(session: EndUserSession): void
  get(): EndUserSession | null
  clear(): void
  isExpired(session?: EndUserSession | null): boolean
}

export interface EndUsersOAuth2Api {
  start(provider: string, options: OAuth2Options): Promise<OAuth2StartResult>
  exchange(input: OAuth2ExchangeInput): Promise<EndUserSession>
  signInWithPopup(provider: string, options: OAuth2Options): Promise<EndUserSession>
  completeRedirect(): Promise<EndUserSession | null>
}

export interface EndUsersApi {
  authMethods(): Promise<EndUserAuthMethods>
  me(): Promise<EndUser>
  oauth2: EndUsersOAuth2Api
  session: EndUserSessionStore
}

interface StoredEndUserSession extends EndUserSession {
  expires_at: number
}

interface OAuth2Message {
  type: string
  state?: string
  login_code?: string
  error?: string
}

function oauthError(code: string, message: string): SimpleBaseError {
  return new SimpleBaseError({ code, message, status: 400 })
}

function storage(kind: 'localStorage' | 'sessionStorage'): Storage | undefined {
  try {
    return globalThis[kind]
  } catch {
    return undefined
  }
}

function requireSessionStorage(): Storage {
  const value = storage('sessionStorage')
  if (!value) throw oauthError('oauth2_state_storage_unavailable', 'sessionStorage is required for OAuth2 login')
  return value
}

function sessionExpired(session: EndUserSession | null, now: number): boolean {
  if (!session) return true
  const stored = session as StoredEndUserSession
  if (typeof stored.expires_at === 'number') return stored.expires_at <= now
  return false
}

function parseOAuthMessage(value: unknown): OAuth2Message | null {
  if (!value || typeof value !== 'object') return null
  const message = value as Record<string, unknown>
  if (message.type !== 'simplebase.oauth2') return null
  return {
    type: 'simplebase.oauth2',
    state: typeof message.state === 'string' ? message.state : undefined,
    login_code: typeof message.login_code === 'string' ? message.login_code : undefined,
    error: typeof message.error === 'string' ? message.error : undefined
  }
}

export function createEndUsersApi(http: HttpClient): EndUsersApi {
  const sessionKey = `simplebase:end-user-session:v1:${http.baseUrl}:${http.projectId}`
  const stateKey = `simplebase:oauth2-state:v1:${http.baseUrl}:${http.projectId}`
  const channelName = `simplebase:oauth2:v1:${http.baseUrl}:${http.projectId}`

  const session: EndUserSessionStore = {
    save(value) {
      const stored: StoredEndUserSession = { ...value, expires_at: Date.now() + value.expires_in * 1000 }
      storage('localStorage')?.setItem(sessionKey, JSON.stringify(stored))
    },
    get() {
      const raw = storage('localStorage')?.getItem(sessionKey)
      if (!raw) return null
      try {
        const value = JSON.parse(raw) as StoredEndUserSession
        if (sessionExpired(value, Date.now())) {
          storage('localStorage')?.removeItem(sessionKey)
          return null
        }
        return value
      } catch {
        storage('localStorage')?.removeItem(sessionKey)
        return null
      }
    },
    clear() {
      storage('localStorage')?.removeItem(sessionKey)
    },
    isExpired(value) {
      return sessionExpired(value === undefined ? session.get() : value, Date.now())
    }
  }

  function rememberState(state: string): void {
    requireSessionStorage().setItem(stateKey, state)
  }

  function assertState(state: string): void {
    const expected = requireSessionStorage().getItem(stateKey)
    if (!expected || expected !== state) {
      throw oauthError('oauth2_state_mismatch', 'OAuth2 state does not match the login started by this browser')
    }
  }

  async function exchange(input: OAuth2ExchangeInput): Promise<EndUserSession> {
    assertState(input.state)
    const result = await http.request<EndUserSession>('POST', projectPath(http.projectId, '/end-users/oauth2/exchange'), {
      body: { login_code: input.loginCode, state: input.state }
    })
    requireSessionStorage().removeItem(stateKey)
    session.save(result)
    return result
  }

  async function start(provider: string, options: OAuth2Options): Promise<OAuth2StartResult> {
    const result = await http.request<OAuth2StartResult>('POST', projectPath(http.projectId, '/end-users/oauth2/start'), {
      body: { provider, return_url: options.returnUrl }
    })
    rememberState(result.state)
    return result
  }

  function broadcastResult(message: OAuth2Message): void {
    if (typeof BroadcastChannel === 'undefined') return
    const channel = new BroadcastChannel(channelName)
    channel.postMessage(message)
    channel.close()
  }

  async function completeRedirect(): Promise<EndUserSession | null> {
    if (typeof window === 'undefined') return null
    const params = new URLSearchParams(window.location.hash.replace(/^#/, ''))
    const state = params.get('state')
    const loginCode = params.get('login_code')
    const providerError = params.get('error')
    if (!state && !loginCode && !providerError) return null
    if (providerError) {
      broadcastResult({ type: 'simplebase.oauth2', state: state || undefined, error: providerError })
      throw oauthError(providerError, 'OAuth2 provider rejected the login')
    }
    if (!state || !loginCode) throw oauthError('oauth2_callback_invalid', 'OAuth2 callback fragment is incomplete')
    assertState(state)
    const result = await exchange({ loginCode, state })
    window.history.replaceState(null, '', `${window.location.pathname}${window.location.search}`)
    broadcastResult({ type: 'simplebase.oauth2', state, login_code: loginCode })
    return result
  }

  async function signInWithPopup(provider: string, options: OAuth2Options): Promise<EndUserSession> {
    if (typeof window === 'undefined') throw oauthError('oauth2_browser_required', 'Popup login requires a browser')
    const started = await start(provider, options)
    const popup = window.open(started.auth_url, 'simplebase-oauth2', 'popup,width=600,height=700')
    if (!popup) {
      requireSessionStorage().removeItem(stateKey)
      throw oauthError('oauth2_popup_blocked', 'The browser blocked the OAuth2 popup')
    }
    const expectedOrigin = new URL(http.baseUrl).origin

    return await new Promise<EndUserSession>((resolve, reject) => {
      let channel: BroadcastChannel | undefined
      let settled = false
      const cleanup = () => {
        window.removeEventListener('message', onMessage)
        channel?.removeEventListener('message', onChannelMessage)
        channel?.close()
      }
      const finish = (action: () => void) => {
        if (settled) return
        settled = true
        cleanup()
        popup.close()
        action()
      }
      const accept = (message: OAuth2Message | null, origin?: string) => {
        if (!message || (origin !== undefined && origin !== expectedOrigin) || message.state !== started.state) return
        if (message.error) {
          finish(() => reject(oauthError(message.error || 'oauth2_failed', 'OAuth2 login failed')))
          return
        }
        if (!message.login_code) return
        const loginCode = message.login_code
        finish(() => {
          exchange({ loginCode, state: started.state }).then(resolve).catch(reject)
        })
      }
      function onMessage(this: unknown, event: MessageEvent) {
        accept(parseOAuthMessage(event.data), event.origin)
      }
      function onChannelMessage(this: unknown, event: MessageEvent) {
        accept(parseOAuthMessage(event.data))
      }
      window.addEventListener('message', onMessage)
      if (typeof BroadcastChannel !== 'undefined') {
        channel = new BroadcastChannel(channelName)
        channel.addEventListener('message', onChannelMessage)
      }
    })
  }

  return {
    authMethods() {
      return http.request('GET', projectPath(http.projectId, '/end-users/auth-methods'))
    },
    me() {
      return http.request('GET', projectPath(http.projectId, '/end-users/me'))
    },
    oauth2: { start, exchange, signInWithPopup, completeRedirect },
    session
  }
}
