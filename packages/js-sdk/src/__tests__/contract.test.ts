import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { createClient, type SimpleBaseClient } from '../index.js'

interface ContractCase {
  id: string
  method: string
  path: string
  query: Record<string, string | null>
  body?: unknown
  call: { go: string; js: string }
  response: { status: number; body: unknown }
}

const contract = JSON.parse(
  readFileSync(new URL('../../../testdata/sdk-contract.json', import.meta.url), 'utf8')
) as { version: number; cases: ContractCase[] }

const jsInvocations: Record<string, (c: SimpleBaseClient) => Promise<unknown>> = {
  'databases.list': (c) => c.databases.list({ limit: 25, cursor: 'next cursor' }),
  'databases.get': (c) => c.databases.get('db/one'),
  'sql.query': (c) => c.database('db/one').sql.query('SELECT ?', [1], { maxRows: 10 }),
  'sql.execute': (c) => c.database('db/one').sql.execute('UPDATE t SET a = ?', [1]),
  'sql.batch': (c) => c.database('db/one').sql.batch([{ sql: 'SELECT 1' }], { transactional: false }),
  'documents.list': (c) => c.database('db/one').collection('tasks').list({ limit: 20, count: true }),
  'documents.get': (c) => c.database('db/one').collection('tasks').get('doc/one'),
  'documents.insert': (c) => c.database('db/one').collection('tasks').insert({ title: 'hello' }),
  'documents.delete': (c) => c.database('db/one').collection('tasks').remove('doc/one'),
  'storage.list': (c) => c.storage.list({ prefix: 'docs/', refresh: true }),
  'storage.presign': (c) => c.storage.presign('docs/a.txt'),
  'migrations.status': (c) => c.migrations.status(),
  'kv.exec': (c) => c.kv.exec(['GET', 'k']),
  'functions.list': (c) => c.functions.list(),
  'functions.get': (c) => c.functions.get('hello'),
  'functions.create': (c) => c.functions.create('hello', 'package main', 'demo', { activate: false }),
  'functions.update': (c) => c.functions.update('hello', 'updated'),
  'functions.remove': (c) => c.functions.remove('hello'),
  'functions.versions.list': (c) => c.functions.versions.list('hello'),
  'functions.versions.get': (c) => c.functions.versions.get('hello', 2),
  'functions.versions.create': (c) => c.functions.versions.create('hello', 'package main', 'next', { activate: false }),
  'functions.versions.activate': (c) => c.functions.versions.activate('hello', 2),
  'functions.test': (c) => c.functions.test('hello', 2, 'Handler', { x: 1 }),
  'functions.invoke': (c) => c.functions.invoke('hello', 'Handler', { x: 1 }),
  'cronJobs.list': (c) => c.cronJobs.list(),
  'cronJobs.get': (c) => c.cronJobs.get('job-1'),
  'cronJobs.create': (c) => c.cronJobs.create({ name: 'nightly', schedule_kind: 'interval', interval_seconds: 60 }),
  'cronJobs.update': (c) => c.cronJobs.update('job-1', { description: 'updated' }),
  'cronJobs.remove': (c) => c.cronJobs.remove('job-1'),
  'cronJobs.runs': (c) => c.cronJobs.runs('job-1'),
  'cronJobs.trigger': (c) => c.cronJobs.trigger('job-1'),
  'triggers.list': (c) => c.triggers.list(),
  'triggers.create': (c) => c.triggers.create({
    id: '', project_id: '', kind: 'http', target: 'hook', events: ['invoke'],
    func_file: 'hello', func_export: 'Handler', enabled: true,
    created_at: '0001-01-01T00:00:00Z', updated_at: '0001-01-01T00:00:00Z'
  }),
  'triggers.update': (c) => c.triggers.update('tr-1', { enabled: false }),
  'triggers.remove': (c) => c.triggers.remove('tr-1'),
  'triggers.invoke': (c) => c.triggers.invoke('tr-1', { source: 'test' }),
  'logs.search': (c) => c.logs.search({
    level: 'error', q: 'timeout', limit: 50,
    from: new Date('2026-12-04T01:02:03Z'), to: new Date('2026-12-04T02:02:03Z')
  }),
  'logs.stats': (c) => c.logs.stats({
    groupBy: 'level', from: new Date('2026-12-04T01:02:03Z'), to: new Date('2026-12-04T02:02:03Z')
  }),
  'logs.retention.get': (c) => c.logs.getRetention(),
  'logs.retention.set': (c) => c.logs.setRetention(30),
  'backups.list': (c) => c.backups.list(),
  'backups.create': (c) => c.backups.create(),
  'backups.remove': (c) => c.backups.remove('backup-1'),
  'backups.restore': (c) => c.backups.restore('backup-1'),
  'migrations.plan': (c) => c.migrations.plan(),
  'projects.list': (c) => c.projects.list(),
  'projects.create': (c) => c.projects.create({ name: 'demo', engine: 'sqlite', id: 'prj00001' }),
  'apiKeys.list': (c) => c.apiKeys.list(),
  'apiKeys.create': (c) => c.apiKeys.create(['database:read']),
  'apiKeys.revoke': (c) => c.apiKeys.revoke('key-1'),
  'users.list': (c) => c.users.list({ limit: 20, cursor: 'next' }),
  'users.get': (c) => c.users.get('user-1'),
  'users.create': (c) => c.users.create({ username: 'ada', password: 'secret', role: 'user' }),
  'users.update': (c) => c.users.update('user-1', { display_name: 'Ada' }),
  'users.remove': (c) => c.users.remove('user-1'),
  'settings.get': (c) => c.settings.getSettings(),
  'settings.put': (c) => c.settings.putSettings({ theme: 'dark' }),
  'settings.quota': (c) => c.settings.getQuota(),
  'settings.audit': (c) => c.settings.listAudit({ limit: 20 })
}

describe('shared SDK contract', () => {
  it('has exactly the same contract and JavaScript invocation ids', () => {
    expect(contract.version).toBe(1)
    expect(Object.keys(jsInvocations).sort()).toEqual(contract.cases.map((tc) => tc.id).sort())
  })

  for (const tc of contract.cases) {
    it(tc.id, async () => {
      const invoke = jsInvocations[tc.id]
      if (!invoke) throw new Error(`no JS invocation registered for ${tc.id}`)
      let actualUrl = ''
      let actualInit: RequestInit | undefined
      const fetchMock: typeof fetch = async (input, init) => {
        actualUrl = String(input)
        actualInit = init
        return new Response(tc.response.body === null ? null : JSON.stringify(tc.response.body), {
          status: tc.response.status,
          headers: { 'Content-Type': 'application/json' }
        })
      }
      const client = createClient({
        url: 'http://sdk.test', apiKey: 'secret', projectId: 'project/one', databaseId: 'db/one', fetch: fetchMock
      })
      await invoke(client)

      const url = new URL(actualUrl)
      const expectedPath = tc.path
        .replace('{project}', encodeURIComponent('project/one'))
        .replace('{database}', encodeURIComponent('db/one'))
      expect(actualInit?.method).toBe(tc.method)
      expect(url.pathname).toBe(expectedPath)
      expect([...url.searchParams.keys()].sort()).toEqual(Object.keys(tc.query).sort())
      for (const [key, value] of Object.entries(tc.query)) {
        if (value === null) expect(url.searchParams.has(key)).toBe(false)
        else expect(url.searchParams.get(key)).toBe(value)
      }
      const headers = new Headers(actualInit?.headers)
      expect(headers.get('authorization')).toBe('Bearer secret')
      expect(headers.get('accept')).toBe('application/json')
      if (tc.body === undefined) {
        expect(actualInit?.body).toBeUndefined()
      } else {
        expect(headers.get('content-type')).toBe('application/json')
        expect(JSON.parse(String(actualInit?.body))).toEqual(tc.body)
      }
    })
  }

  for (const tc of contract.cases) {
    it(`${tc.id} maps HTTP errors`, async () => {
      const invoke = jsInvocations[tc.id]
      const fetchMock: typeof fetch = async () => new Response(
        JSON.stringify({ error: { code: 'invalid_request', message: 'bad request', request_id: 'rid-contract' } }),
        { status: 400, headers: { 'Content-Type': 'application/json' } }
      )
      const client = createClient({
        url: 'http://sdk.test', apiKey: 'secret', projectId: 'project/one', databaseId: 'db/one', fetch: fetchMock
      })
      await expect(invoke(client)).rejects.toMatchObject({
        status: 400, code: 'invalid_request', requestId: 'rid-contract'
      })
    })
  }
})
