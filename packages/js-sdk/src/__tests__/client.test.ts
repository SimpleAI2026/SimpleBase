import { describe, expect, it } from 'vitest'
import { createClient } from '../index.js'

describe('SimpleBaseClient database scoping', () => {
  it('uses explicit database(id) over the default databaseId', async () => {
    const paths: string[] = []
    const fetchMock: typeof fetch = async (input) => {
      paths.push(new URL(String(input)).pathname)
      return new Response(JSON.stringify({ columns: [], rows: [], row_count: 0 }), { status: 200 })
    }
    const client = createClient({
      url: 'http://sdk.test', apiKey: 'k', projectId: 'p', databaseId: 'db/default', fetch: fetchMock
    })
    await client.sql.query('SELECT 1')
    await client.database('db/override').sql.query('SELECT 1')
    expect(paths).toEqual([
      '/v1/projects/p/databases/db%2Fdefault/query',
      '/v1/projects/p/databases/db%2Foverride/query'
    ])
  })

  it('rejects invalid collection names locally', () => {
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', databaseId: 'db' })
    for (const name of ['_x', '1x', 'a'.repeat(64)]) {
      expect(() => client.collection(name)).toThrow(/invalid collection name/)
    }
  })

  it('fails closed when sql/collections have no databaseId', () => {
    const client = createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p' })
    const actions = [
      () => client.sql.query('SELECT 1'),
      () => client.collections.list(),
      () => client.collection('tasks')
    ]
    for (const action of actions) {
      expect(action).toThrowError(expect.objectContaining({ code: 'database_id_required', status: 0 }))
    }
  })
})
