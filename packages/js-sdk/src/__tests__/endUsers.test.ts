import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createClient } from '../index.js'
import type { EndUserSession } from '../endUsers.js'

class MemoryStorage implements Storage {
  private values = new Map<string, string>()
  get length(): number { return this.values.size }
  clear(): void { this.values.clear() }
  getItem(key: string): string | null { return this.values.get(key) ?? null }
  key(index: number): string | null { return [...this.values.keys()][index] ?? null }
  removeItem(key: string): void { this.values.delete(key) }
  setItem(key: string, value: string): void { this.values.set(key, value) }
}

const sessionFixture: EndUserSession = {
  token: 'end-user-token', expires_in: 3600, provider: 'google', is_new: false,
  user: { id: 'eu1', display_name: 'Alice' }
}

function fetchFixture(): typeof fetch {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = new URL(String(input)).pathname
    if (path.endsWith('/auth-methods')) {
      return new Response(JSON.stringify({ password: { enabled: true }, oauth2: { enabled: true, providers: [{ name: 'google', display_name: 'Google' }] } }))
    }
    if (path.endsWith('/oauth2/start')) {
      expect(JSON.parse(String(init?.body))).toEqual({ provider: 'google', return_url: 'https://app.example.com/login' })
      return new Response(JSON.stringify({ provider: 'google', auth_url: 'https://accounts.google.com/auth', state: 'server-state', expires_in: 600 }))
    }
    if (path.endsWith('/oauth2/exchange')) {
      expect(JSON.parse(String(init?.body))).toEqual({ login_code: 'login-code', state: 'server-state' })
      return new Response(JSON.stringify(sessionFixture))
    }
    if (path.endsWith('/end-users/me')) {
      expect(new Headers(init?.headers).get('authorization')).toBe('Bearer end-user-token')
      return new Response(JSON.stringify({ id: 'eu1', project_id: 'p1', sub: 'alice' }))
    }
    throw new Error(`unexpected ${path}`)
  }) as typeof fetch
}

describe('end-user OAuth2 SDK', () => {
  let local: MemoryStorage
  let session: MemoryStorage

  beforeEach(() => {
    local = new MemoryStorage()
    session = new MemoryStorage()
    vi.stubGlobal('localStorage', local)
    vi.stubGlobal('sessionStorage', session)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists methods, starts and exchanges with a state check, and reads me', async () => {
    const client = createClient({ url: 'https://api.example.com', endUserToken: 'initial-token', projectId: 'p1', fetch: fetchFixture() })
    expect((await client.endUsers.authMethods()).oauth2.providers[0].name).toBe('google')
    const started = await client.endUsers.oauth2.start('google', { returnUrl: 'https://app.example.com/login' })
    expect(started.state).toBe('server-state')
    expect(session.length).toBe(1)
    await expect(client.endUsers.oauth2.exchange({ loginCode: 'login-code', state: 'attacker-state' })).rejects.toMatchObject({ code: 'oauth2_state_mismatch' })
    expect((await client.endUsers.oauth2.exchange({ loginCode: 'login-code', state: 'server-state' })).token).toBe('end-user-token')
    expect(session.length).toBe(0)
    expect(client.endUsers.session.get()?.token).toBe('end-user-token')
    expect((await client.asEndUser(sessionFixture).endUsers.me()).id).toBe('eu1')
  })

  it('accepts a popup postMessage only from the SimpleBase origin and saves the session', async () => {
    let messageListener: ((event: MessageEvent) => void) | undefined
    const popup = { close: vi.fn() }
    const windowFixture = {
      open: vi.fn(() => popup),
      addEventListener: (type: string, listener: (event: MessageEvent) => void) => {
        if (type === 'message') messageListener = listener
      },
      removeEventListener: vi.fn()
    }
    vi.stubGlobal('window', windowFixture)
    vi.stubGlobal('BroadcastChannel', undefined)
    const client = createClient({ url: 'https://api.example.com', endUserToken: 'initial-token', projectId: 'p1', fetch: fetchFixture() })
    const pending = client.endUsers.oauth2.signInWithPopup('google', { returnUrl: 'https://app.example.com/login' })
    await vi.waitFor(() => expect(messageListener).toBeDefined())
    messageListener?.(new MessageEvent('message', {
      origin: 'https://attacker.example.com',
      data: { type: 'simplebase.oauth2', state: 'server-state', login_code: 'login-code' }
    }))
    expect(popup.close).not.toHaveBeenCalled()
    messageListener?.(new MessageEvent('message', {
      origin: 'https://api.example.com',
      data: { type: 'simplebase.oauth2', state: 'server-state', login_code: 'login-code' }
    }))
    await expect(pending).resolves.toMatchObject({ token: 'end-user-token' })
    expect(popup.close).toHaveBeenCalledOnce()
    expect(client.endUsers.session.get()?.user.id).toBe('eu1')
  })

  it('completes a fragment redirect, clears the fragment and broadcasts for COOP popups', async () => {
    const replaceState = vi.fn()
    const postMessage = vi.fn()
    const close = vi.fn()
    class Channel {
      constructor(_name: string) {}
      postMessage = postMessage
      close = close
    }
    vi.stubGlobal('BroadcastChannel', Channel)
    vi.stubGlobal('window', {
      location: { hash: '#login_code=login-code&state=server-state', pathname: '/login', search: '' },
      history: { replaceState }
    })
    const client = createClient({ url: 'https://api.example.com', endUserToken: 'initial-token', projectId: 'p1', fetch: fetchFixture() })
    await client.endUsers.oauth2.start('google', { returnUrl: 'https://app.example.com/login' })
    await expect(client.endUsers.oauth2.completeRedirect()).resolves.toMatchObject({ token: 'end-user-token' })
    expect(replaceState).toHaveBeenCalledWith(null, '', '/login')
    expect(postMessage).toHaveBeenCalledWith({ type: 'simplebase.oauth2', state: 'server-state', login_code: 'login-code' })
    expect(close).toHaveBeenCalledOnce()
  })

  it('derives an end-user-only client and expires stored sessions without refresh', async () => {
    const client = createClient({ url: 'https://api.example.com', apiKey: 'server-key', projectId: 'p1', databaseId: 'db1', fetch: fetchFixture() })
    const derived = client.asEndUser(sessionFixture)
    await derived.endUsers.me()
    expect(() => createClient({ url: 'https://api.example.com', projectId: 'p1' })).toThrow(/apiKey or endUserToken/)
    client.endUsers.session.save({ ...sessionFixture, expires_in: -1 })
    expect(client.endUsers.session.get()).toBeNull()
    expect(client.endUsers.session.isExpired(sessionFixture)).toBe(false)
    client.endUsers.session.clear()
  })
})
