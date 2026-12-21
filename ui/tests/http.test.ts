import { beforeEach, describe, expect, it, vi } from 'vitest'

const { requestUse, responseUse, axiosPost, instanceRequest } = vi.hoisted(() => ({
  requestUse: vi.fn(),
  responseUse: vi.fn(),
  axiosPost: vi.fn(),
  instanceRequest: vi.fn()
}))

vi.mock('axios', () => ({
  default: {
    post: axiosPost,
    create: () => ({
      request: instanceRequest,
      interceptors: {
        request: { use: requestUse },
        response: { use: responseUse }
      }
    })
  }
}))

describe('http helpers and interceptors', () => {
  beforeEach(() => {
    requestUse.mockReset()
    responseUse.mockReset()
    axiosPost.mockReset()
    instanceRequest.mockReset()
    vi.resetModules()
    localStorage.clear()
  })

  it('reads and writes the API key', async () => {
    const httpMod = await import('@/services/http')
    expect(httpMod.getApiKey()).toBe('') // 无本地 Key 时为空
    httpMod.setApiKey('k2')
    expect(httpMod.getApiKey()).toBe('k2')
    expect(httpMod.baseURL).toBeDefined()
  })

  it('injects Authorization and rejects HTML success bodies', async () => {
    await import('@/services/http')
    const reqFn = requestUse.mock.calls[0][0]
    const cfg = await reqFn({ headers: {} })
    expect(cfg.headers.Authorization).toMatch(/^Bearer /)

    const okFn = responseUse.mock.calls[0][0]
    await expect(okFn({ headers: { 'content-type': 'text/html' }, data: '<html/>' })).rejects.toThrow(
      /HTML/
    )
    expect(await okFn({ headers: { 'content-type': 'application/json' }, data: { ok: 1 } })).toEqual({
      headers: { 'content-type': 'application/json' },
      data: { ok: 1 }
    })
    expect(await okFn({ headers: {}, data: { ok: 1 } })).toEqual({ headers: {}, data: { ok: 1 } })

    const reqNoHeaders = requestUse.mock.calls[0][0]
    const cfg2 = await reqNoHeaders({})
    expect(cfg2.headers.Authorization).toMatch(/^Bearer /)

    const passthrough = responseUse.mock.calls[1][0]
    const r = { data: { ok: true } }
    expect(await passthrough(r)).toBe(r)
  })

  it('injects the UI language as Accept-Language and follows locale switches', async () => {
    const { i18n } = await import('@/locales')
    await import('@/services/http')
    const reqFn = requestUse.mock.calls[0][0]

    i18n.global.locale.value = 'zh-CN'
    expect((await reqFn({ headers: {} })).headers['Accept-Language']).toBe('zh-CN')

    i18n.global.locale.value = 'en-US'
    expect((await reqFn({ headers: {} })).headers['Accept-Language']).toBe('en-US')
    expect((await reqFn({})).headers['Accept-Language']).toBe('en-US')

    // 非白名单值不外发：服务端只认 zh-CN / en-US。
    ;(i18n.global.locale as { value: string }).value = 'fr-FR'
    expect((await reqFn({ headers: {} })).headers['Accept-Language']).toBeUndefined()
    i18n.global.locale.value = 'zh-CN'
  })

  it('normalizes API errors and notifies 401 handlers', async () => {
    const mark = vi.fn()
    vi.doMock('@/stores/auth', () => ({
      useAuthStore: () => ({ markUnauthorized: mark })
    }))
    await import('@/services/http')
    const errFn = responseUse.mock.calls[1][1]
    await expect(
      errFn({
        response: { status: 401, data: { error: { message: 'bad key' } } },
        message: 'x'
      })
    ).rejects.toThrow('bad key')
    await vi.waitFor(() => expect(mark).toHaveBeenCalled())
    await expect(errFn({ message: 'network down' })).rejects.toThrow('network down')
    await expect(errFn({ response: { status: 500, data: { message: 'oops' } } })).rejects.toThrow(
      'oops'
    )
    await expect(errFn({})).rejects.toThrow('网络请求失败')

    // planv6.0 §2.2：错误对象必须带上 HTTP status 与业务 code，
    // 否则调用方无法把「资源未建立」和「真正的失败」区分开。
    const err = await errFn({
      response: {
        status: 404,
        data: { error: { code: 'kv_store_not_found', message: 'project has no key-value store' } }
      }
    }).catch((e: unknown) => e as { status?: number; code?: string })
    expect(err.status).toBe(404)
    expect(err.code).toBe('kv_store_not_found')
    // 没有 JSON 信封时不必伪造 code
    const plain = await errFn({ response: { status: 500 } }).catch((e: unknown) => e as { status?: number; code?: string })
    expect(plain.status).toBe(500)
    expect(plain.code).toBeUndefined()
  })

  it('refreshes the access token once and retries the request on 401', async () => {
    const httpMod = await import('@/services/http')
    httpMod.setTokens('old-access', 'old-refresh')
    axiosPost.mockResolvedValueOnce({ data: { access_token: 'new-access' } })
    instanceRequest.mockResolvedValueOnce({ data: { ok: true } })
    const errFn = responseUse.mock.calls[1][1]
    const res = await errFn({ response: { status: 401 }, config: {} })
    expect(res).toEqual({ data: { ok: true } })
    expect(axiosPost.mock.calls[0][1]).toEqual({ refresh_token: 'old-refresh' })
    expect(instanceRequest.mock.calls[0][0].headers.Authorization).toBe('Bearer new-access')
    // refresh 响应未返回新 refresh_token 时沿用旧值
    expect(httpMod.getRefreshToken()).toBe('old-refresh')
    expect(httpMod.getAccessToken()).toBe('new-access')
  })

  it('marks unauthorized when refresh fails or is unavailable', async () => {
    const mark = vi.fn()
    vi.doMock('@/stores/auth', () => ({
      useAuthStore: () => ({ markUnauthorized: mark })
    }))
    const httpMod = await import('@/services/http')
    const errFn = responseUse.mock.calls[1][1]

    httpMod.setTokens('a1', 'r1')
    axiosPost.mockRejectedValueOnce(new Error('refresh down'))
    await expect(errFn({ response: { status: 401, data: { message: 'expired' } } })).rejects.toThrow('expired')
    expect(httpMod.getAccessToken()).toBe('')
    await vi.waitFor(() => expect(mark).toHaveBeenCalledTimes(1))

    httpMod.setTokens('a2', 'r2')
    axiosPost.mockResolvedValueOnce({ data: {} })
    await expect(errFn({ response: { status: 401 }, config: {} })).rejects.toThrow('网络请求失败')
    await vi.waitFor(() => expect(mark).toHaveBeenCalledTimes(2))

    localStorage.setItem('sb_access_token', 'only-access')
    localStorage.removeItem('sb_refresh_token')
    await expect(errFn({ response: { status: 401 }, config: { __retried: false } })).rejects.toThrow()
    expect(axiosPost).toHaveBeenCalledTimes(2)
    await vi.waitFor(() => expect(mark).toHaveBeenCalled())
  })

  it('treats 401 invalid_credentials as a wrong password, not an expired session (G-20)', async () => {
    // 回归：已登录改密提交错误的当前密码，后端回 401 + invalid_credentials；
    // 旧实现把它当会话失效，refresh + 重放后再次 401 → 清登录态并弹出登录框。
    const mark = vi.fn()
    vi.doMock('@/stores/auth', () => ({
      useAuthStore: () => ({ markUnauthorized: mark })
    }))
    const httpMod = await import('@/services/http')
    httpMod.setTokens('a1', 'r1')
    const errFn = responseUse.mock.calls[1][1]

    const err = await errFn({
      response: { status: 401, data: { error: { code: 'invalid_credentials', message: 'old password incorrect' } } },
      config: { url: '/v1/auth/password', method: 'put' }
    }).catch((e: unknown) => e as { message: string; status?: number; code?: string })

    expect(err.message).toBe('old password incorrect')
    expect(err.status).toBe(401)
    expect(err.code).toBe('invalid_credentials')
    // 不 refresh、不重放、不清登录态、不通知登录框。
    expect(axiosPost).not.toHaveBeenCalled()
    expect(instanceRequest).not.toHaveBeenCalled()
    expect(httpMod.getAccessToken()).toBe('a1')
    expect(httpMod.getRefreshToken()).toBe('r1')
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(mark).not.toHaveBeenCalled()
  })

  it('still refreshes and replays a change-password request when only the access token expired', async () => {
    // 与上一条对照：令牌类 401（无 invalid_credentials）仍走静默刷新，所以不能整条路径豁免。
    const httpMod = await import('@/services/http')
    httpMod.setTokens('old', 'r1')
    axiosPost.mockResolvedValueOnce({ data: { access_token: 'fresh' } })
    instanceRequest.mockResolvedValueOnce({ status: 204 })
    const errFn = responseUse.mock.calls[1][1]

    const res = await errFn({
      response: { status: 401, data: { error: { code: 'invalid_or_expired_token', message: 'invalid or expired token' } } },
      config: { url: '/v1/auth/password', method: 'put' }
    })

    expect(res).toEqual({ status: 204 })
    expect(axiosPost).toHaveBeenCalledTimes(1)
    expect(instanceRequest.mock.calls[0][0].headers.Authorization).toBe('Bearer fresh')
  })

  it('shares one in-flight refresh between concurrent 401s', async () => {
    const httpMod = await import('@/services/http')
    httpMod.setTokens('a', 'r')
    let resolve!: (v: unknown) => void
    axiosPost.mockReturnValueOnce(new Promise((r) => { resolve = r }))
    instanceRequest.mockResolvedValue({ data: 1 })
    const errFn = responseUse.mock.calls[1][1]
    const p1 = errFn({ response: { status: 401 }, config: {} })
    const p2 = errFn({ response: { status: 401 }, config: { headers: { X: '1' } } })
    resolve({ data: { access_token: 'n', refresh_token: 'nr' } })
    await Promise.all([p1, p2])
    expect(axiosPost).toHaveBeenCalledTimes(1)
    expect(instanceRequest).toHaveBeenCalledTimes(2)
    expect(httpMod.getRefreshToken()).toBe('nr')
  })
})
