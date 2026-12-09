import { describe, expect, it, vi } from 'vitest'
import { createClient, type SimpleBaseClient } from '../index.js'

describe('storage site API', () => {
  it('reads site mode and toggles public paths', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url)
      if (path.endsWith('/s3/site')) {
        return new Response(
          JSON.stringify({ baseUrl: 'http://example.test/sites/p', publishable: true, mode: 'path' }),
          { status: 200 }
        )
      }
      if (path.endsWith('/s3/public') && (init?.method || 'GET') === 'GET') {
        return new Response(
          JSON.stringify({
            site: { publishable: true, mode: 'path' },
            paths: [{ path: 'web/', kind: 'folder', publicUrl: 'http://example.test/sites/p/web/' }]
          }),
          { status: 200 }
        )
      }
      if (path.endsWith('/s3/public') && init?.method === 'PUT') {
        return new Response(JSON.stringify({ public: true, publicUrl: 'http://example.test/sites/p/web/' }), {
          status: 200
        })
      }
      return new Response('{}', { status: 200 })
    })
    const sb = createClient({
      url: 'http://example.test',
      apiKey: 'k',
      projectId: 'p',
      fetch: fetchMock as unknown as typeof fetch
    })

    const site = await sb.storage.getSite()
    expect(site.mode).toBe('path')
    expect(site.publishable).toBe(true)

    const publicState = await sb.storage.listPublic()
    expect(publicState.paths[0].kind).toBe('folder')

    const updated = await sb.storage.setPublic({ key: 'web/', kind: 'folder', public: true })
    expect(updated.public).toBe(true)

    const putCall = fetchMock.mock.calls[2] as unknown as [string, RequestInit]
    expect(String(putCall[0])).toContain('/s3/public')
    expect(putCall[1].method).toBe('PUT')
    expect(JSON.parse(String(putCall[1].body))).toEqual({ key: 'web/', kind: 'folder', public: true })
  })
})

const storageCalls = [
  (c: SimpleBaseClient) => c.storage.list({ prefix: 'docs/', refresh: true }),
  (c: SimpleBaseClient) => c.storage.upload('docs/a.txt', 'hello', { contentType: 'text/plain' }),
  (c: SimpleBaseClient) => c.storage.remove('docs/a.txt'),
  (c: SimpleBaseClient) => c.storage.presign('docs/a.txt'),
  (c: SimpleBaseClient) => c.storage.getSite(),
  (c: SimpleBaseClient) => c.storage.listPublic(),
  (c: SimpleBaseClient) => c.storage.setPublic({ key: 'web/', kind: 'folder', public: true })
]

describe('storage method matrix', () => {
  it('supports every method', async () => {
    const fetchMock: typeof fetch = async () => new Response('{}', { status: 200 })
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', fetch: fetchMock })
    for (const call of storageCalls) await call(client)
  })

  it('maps an error for every method', async () => {
    const fetchMock: typeof fetch = async () => new Response(
      JSON.stringify({ code: 'storage_unavailable', message: 'unavailable' }), { status: 503 }
    )
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', fetch: fetchMock })
    for (const call of storageCalls) {
      await expect(call(client)).rejects.toMatchObject({ status: 503, code: 'storage_unavailable' })
    }
  })
})
