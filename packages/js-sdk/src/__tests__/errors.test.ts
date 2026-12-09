import { describe, expect, it } from 'vitest'
import { createClient } from '../index.js'
import { errorFromResponse } from '../errors.js'

describe('errorFromResponse', () => {
  it('reads nested error envelopes', () => {
    const error = errorFromResponse(403, {
      error: { code: 'forbidden', message: 'denied' }, request_id: 'body-rid'
    })
    expect(error).toMatchObject({ status: 403, code: 'forbidden', message: 'denied', requestId: 'body-rid' })
    expect(error.details).toEqual({ error: { code: 'forbidden', message: 'denied' }, request_id: 'body-rid' })
  })

  it('reads flat error bodies and defaults missing codes', () => {
    expect(errorFromResponse(400, { code: 'invalid_request', message: 'bad' })).toMatchObject({
      status: 400, code: 'invalid_request', message: 'bad'
    })
    expect(errorFromResponse(500, {})).toMatchObject({ status: 500, code: 'http_error', message: 'HTTP 500' })
  })

  it('uses the response header request id and preserves non-JSON text', async () => {
    const fetchMock: typeof fetch = async () => new Response('upstream unavailable', {
      status: 502,
      headers: { 'X-Request-Id': 'header-rid', 'Content-Type': 'text/plain' }
    })
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', fetch: fetchMock })
    const promise = client.databases.list()
    await expect(promise).rejects.toMatchObject({
      status: 502, code: 'http_error', message: 'upstream unavailable', requestId: 'header-rid',
      details: { message: 'upstream unavailable' }
    })
  })
})
