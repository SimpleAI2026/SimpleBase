import { describe, expect, it } from 'vitest'
import { createClient, type CollectionSchema, type SimpleBaseClient } from '../index.js'

const schema: CollectionSchema = { name: 'tasks', fields: [] }
const collectionCalls = [
  (c: SimpleBaseClient) => c.collections.list(),
  (c: SimpleBaseClient) => c.collections.create('tasks'),
  (c: SimpleBaseClient) => c.collection('tasks').list({ limit: 10 }),
  (c: SimpleBaseClient) => c.collection('tasks').import({ body: 'id\n1\n', format: 'csv' }),
  (c: SimpleBaseClient) => c.collection('tasks').export({ format: 'csv' }),
  (c: SimpleBaseClient) => c.collection('tasks').get('doc-1'),
  (c: SimpleBaseClient) => c.collection('tasks').insert({ title: 'one' }),
  (c: SimpleBaseClient) => c.collection('tasks').update('doc-1', { title: 'updated' }),
  (c: SimpleBaseClient) => c.collection('tasks').patch('doc-1', { title: 'patched' }),
  (c: SimpleBaseClient) => c.collection('tasks').batch([{ title: 'one' }]),
  (c: SimpleBaseClient) => c.collection('tasks').remove('doc-1'),
  (c: SimpleBaseClient) => c.collection('tasks').truncate(),
  (c: SimpleBaseClient) => c.collection('tasks').getSchema(),
  (c: SimpleBaseClient) => c.collection('tasks').putSchema(schema),
  (c: SimpleBaseClient) => c.collection('tasks').dryRunSchema(schema),
  (c: SimpleBaseClient) => c.collection('tasks').dryRunView('SELECT 1'),
  (c: SimpleBaseClient) => c.collection('tasks').deleteSchema()
]

function collectionClient(fetchMock: typeof fetch): SimpleBaseClient {
  return createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', databaseId: 'db', fetch: fetchMock })
}

describe('collection API behavior', () => {
  it('supports every method and leaves export responses unconsumed', async () => {
    const fetchMock: typeof fetch = async (input) => {
      const path = new URL(String(input)).pathname
      if (path.endsWith('/export')) return new Response('id,title\n1,one\n', { status: 200 })
      return new Response('{}', { status: 200 })
    }
    const client = collectionClient(fetchMock)
    for (const call of collectionCalls) await call(client)
    const response = await client.collection('tasks').export({ format: 'csv' })
    expect(await response.text()).toBe('id,title\n1,one\n')
  })

  it('maps an error for every method', async () => {
    const fetchMock: typeof fetch = async () => new Response(
      JSON.stringify({ error: { code: 'invalid_request', message: 'bad collection' } }), { status: 400 }
    )
    const client = collectionClient(fetchMock)
    for (const call of collectionCalls) {
      await expect(call(client)).rejects.toMatchObject({ status: 400, code: 'invalid_request' })
    }
  })
})
