import { describe, it, expect, vi } from 'vitest'
import { createClient } from '../index.js'
import { SimpleBaseError } from '../errors.js'

describe('createClient', () => {
  it('requires url/apiKey/projectId', () => {
    expect(() => createClient({ url: '', apiKey: 'k', projectId: 'p' } as any)).toThrow(/url/)
  })

  it('injects Authorization header', async () => {
    const fetchMock = vi.fn(async () => {
      return new Response(JSON.stringify({ databases: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      })
    })
    const sb = createClient({
      url: 'http://example.test',
      apiKey: 'sb_live_test_key_00000',
      projectId: 'testprj1',
      fetch: fetchMock as unknown as typeof fetch
    })
    await sb.databases.list()
    expect(fetchMock).toHaveBeenCalled()
    const call = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    const headers = call[1].headers as Record<string, string>
    expect(headers.Authorization).toBe('Bearer sb_live_test_key_00000')
  })

  it('maps error JSON to SimpleBaseError', async () => {
    const fetchMock = vi.fn(async () => {
      return new Response(JSON.stringify({ code: 'invalid_api_key', message: 'invalid api key' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' }
      })
    })
    const sb = createClient({
      url: 'http://example.test',
      apiKey: 'bad',
      projectId: 'p',
      fetch: fetchMock as unknown as typeof fetch
    })
    await expect(sb.databases.list()).rejects.toMatchObject({
      name: 'SimpleBaseError',
      code: 'invalid_api_key',
      status: 401
    } satisfies Partial<SimpleBaseError>)
  })

  it('requires databaseId for sql helpers', () => {
    const sb = createClient({
      url: 'http://example.test',
      apiKey: 'k',
      projectId: 'p'
    })
    expect(() => sb.sql.query('select 1')).toThrow(/databaseId/)
  })
})

describe('HTTP transport behavior', () => {
  it('drops undefined/null query values and keeps defined false/zero values', async () => {
    let actualUrl = ''
    const fetchMock: typeof fetch = async (input) => {
      actualUrl = String(input)
      return new Response('{}', { status: 200 })
    }
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', fetch: fetchMock })
    await client.raw.request('GET', '/query', {
      query: { omitted: undefined, nil: null, enabled: false, count: 0, text: 'value' }
    })
    const url = new URL(actualUrl)
    expect(url.searchParams.has('omitted')).toBe(false)
    expect(url.searchParams.has('nil')).toBe(false)
    expect(url.searchParams.get('enabled')).toBe('false')
    expect(url.searchParams.get('count')).toBe('0')
    expect(url.searchParams.get('text')).toBe('value')
  })

  it('does not overwrite the multipart Content-Type boundary', async () => {
    let contentType: string | null = 'unset'
    const fetchMock: typeof fetch = async (_input, init) => {
      contentType = new Headers(init?.headers).get('content-type')
      return new Response('{}', { status: 200 })
    }
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', fetch: fetchMock })
    const form = new FormData()
    form.set('key', 'value')
    await client.raw.request('POST', '/upload', { formData: form })
    expect(contentType).toBeNull()
  })

  it('maps network exceptions and returns undefined for 204', async () => {
    const networkClient = createClient({
      url: 'http://sdk.test', apiKey: 'k', projectId: 'p',
      fetch: (async () => { throw new Error('socket closed') }) as typeof fetch
    })
    await expect(networkClient.databases.list()).rejects.toMatchObject({
      status: 0, code: 'network_error', message: 'socket closed'
    })

    const noContentClient = createClient({
      url: 'http://sdk.test', apiKey: 'k', projectId: 'p',
      fetch: (async () => new Response(null, { status: 204 })) as typeof fetch
    })
    await expect(noContentClient.raw.request('DELETE', '/resource')).resolves.toBeUndefined()
  })
})
