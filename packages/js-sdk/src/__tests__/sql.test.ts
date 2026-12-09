import { describe, expect, it } from 'vitest'
import { createClient, type SimpleBaseClient } from '../index.js'

const sqlCalls = [
  (c: SimpleBaseClient) => c.sql.query('SELECT ?', [1], { maxRows: 5 }),
  (c: SimpleBaseClient) => c.sql.execute('UPDATE t SET a=?', [1]),
  (c: SimpleBaseClient) => c.sql.batch([{ sql: 'SELECT 1' }], { transactional: false })
]

function sqlClient(fetchMock: typeof fetch): SimpleBaseClient {
  return createClient({ url: 'http://sdk.test', apiKey: 'k', projectId: 'p', databaseId: 'db', fetch: fetchMock })
}

describe('SQL API behavior', () => {
  it('executes every method successfully with normalized JSON bodies', async () => {
    const bodies: Record<string, unknown>[] = []
    const fetchMock: typeof fetch = async (_input, init) => {
      bodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>)
      return new Response('{}', { status: 200 })
    }
    const client = sqlClient(fetchMock)
    for (const call of sqlCalls) await call(client)
    expect(bodies).toEqual([
      { sql: 'SELECT ?', args: [1], max_rows: 5 },
      { sql: 'UPDATE t SET a=?', args: [1] },
      { statements: [{ sql: 'SELECT 1', args: [] }], transactional: false }
    ])
    expect(() => client.sql.query(' ')).toThrow(/sql is required/)
    expect(() => client.sql.execute('')).toThrow(/sql is required/)
  })

  it('maps an error for every method', async () => {
    const fetchMock: typeof fetch = async () => new Response(
      JSON.stringify({ code: 'invalid_sql', message: 'bad sql' }), { status: 400 }
    )
    const client = sqlClient(fetchMock)
    for (const call of sqlCalls) {
      await expect(call(client)).rejects.toMatchObject({ status: 400, code: 'invalid_sql' })
    }
  })
})
