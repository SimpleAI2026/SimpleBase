// api-mock/data.ts — 数据域 mock（databases / sql / db / s3 / kv），命名空间与 http-api/data.ts 对应。
// 从 api-mock.ts 拆出（T-01）。kv.exec / execBatch 以 Api 的真实签名定型，调用无需 as any。
import { vi } from 'vitest'
import type { Api, KvExecBody } from '@/services/types'

/** kv 默认实现：空库语义（SCAN 返回空页；读命令返回空回复）；测试按需 mockResolvedValueOnce 覆盖。 */
/** 命令体的 argvs（类型写入体没有 argvs，返回空数组）。供测试回调按真实类型读取参数。 */
export function cmdArgs(body: KvExecBody): string[] {
  return body.type === 'cmd' ? body.argvs : []
}

/** 命令体的第 i 个参数。 */
export function cmdArg(body: KvExecBody, i: number): string | undefined {
  return cmdArgs(body)[i]
}

async function emptyKvExec(_pid: string, body: KvExecBody): Promise<unknown> {
  // 类型化 String 写入：后端成功返回 "OK"（仅 nx / xx 条件不满足时才是 null）
  if (body.type === 'String') return 'OK'
  const argvs = cmdArgs(body)
    switch (argvs[0]?.toUpperCase()) {
      case 'SCAN':
        return ['0', []]
      case 'TYPE':
        return 'none'
      case 'PTTL':
      case 'TTL':
        return -2
      case 'DBSIZE':
      case 'EXISTS':
        return 0
      case 'HLEN':
      case 'LLEN':
      case 'SCARD':
      case 'ZCARD':
        return 0
      default:
        return null
    }
}

export const dataApi = {
  databases: {
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    remove: vi.fn(),
    schema: vi.fn(),
    tableRows: vi.fn(),
    aggregateTable: vi.fn(),
    createTable: vi.fn(),
    addColumn: vi.fn()
  },
  dataSources: {
    list: vi.fn(),
    attach: vi.fn(),
    probe: vi.fn(),
    remove: vi.fn(),
    metadata: vi.fn()
  },
  sql: {
    query: vi.fn(),
    execute: vi.fn(),
    batch: vi.fn()
  },
  db: {
    collections: vi.fn(),
    createCollection: vi.fn(),
    rows: vi.fn(),
    insert: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    collectionItems: vi.fn(),
    exportCollection: vi.fn(),
    importCollection: vi.fn(),
    dryRunView: vi.fn(),
    documents: vi.fn(),
    vectorSearch: vi.fn(),
    aggregate: vi.fn(),
    document: vi.fn(),
    patch: vi.fn(),
    batch: vi.fn(),
    truncate: vi.fn(),
    getCollectionSchema: vi.fn(),
    putCollectionSchema: vi.fn(),
    deleteCollectionSchema: vi.fn(),
    getCollectionAccess: vi.fn(),
    putCollectionAccess: vi.fn(),
    deleteCollectionAccess: vi.fn()
  },
  s3: {
    list: vi.fn(),
    listDetailed: vi.fn(),
    presign: vi.fn(),
    download: vi.fn(),
    createLink: vi.fn(),
    remove: vi.fn(),
    upload: vi.fn(),
    getSite: vi.fn(),
    setPublic: vi.fn()
  },
  kv: {
    /** 项目级单端点：测试里默认模拟「库为空」的语义回复 */
    exec: vi.fn<Api['kv']['exec']>(),
    execBatch: vi.fn<Api['kv']['execBatch']>()
  }
}

/** 数据域默认值（与拆分前逐字一致）。 */
export function applyDataDefaults() {
  dataApi.databases.list.mockResolvedValue([])
  dataApi.databases.create.mockResolvedValue({
    id: 'db-1',
    name: 'demo',
    status: 'ready',
    createdAt: '2024-01-01T00:00:00Z',
    updatedAt: '2024-01-01T00:00:00Z'
  })
  dataApi.databases.remove.mockResolvedValue(undefined)
  dataApi.databases.schema.mockResolvedValue({ tables: [] })
  dataApi.databases.tableRows.mockResolvedValue({
    table: '',
    columns: [],
    rows: [],
    limit: 50,
    offset: 0,
    total: 0
  })
  dataApi.databases.createTable.mockResolvedValue({ name: 't', columns: [] })
  dataApi.databases.addColumn.mockResolvedValue({ name: 'c', type: 'VARCHAR', nullable: true })
  dataApi.dataSources.list.mockResolvedValue([])
  dataApi.dataSources.attach.mockResolvedValue({ id: 'ds1', kind: 'postgres', host: 'db.example.com', port: 5432, database: 'app', username: 'app', readOnly: true, status: 'ready' })
  dataApi.dataSources.probe.mockResolvedValue(['app'])
  dataApi.dataSources.remove.mockResolvedValue(undefined)
  dataApi.dataSources.metadata.mockResolvedValue([])
  dataApi.sql.query.mockResolvedValue({
    columns: ['id'],
    rows: [['1']],
    rowCount: 1,
    durationMs: 2,
    requestId: 'r1'
  })
  dataApi.sql.execute.mockResolvedValue({
    rowsAffected: 1,
    durability: 'ok',
    durationMs: 3,
    requestId: 'r2'
  })
  dataApi.sql.batch.mockResolvedValue({
    results: [{ rowsAffected: 1, durationMs: 1 }],
    durability: 'ok',
    durationMs: 4,
    requestId: 'r3'
  })
  dataApi.db.collections.mockResolvedValue(['users'])
  dataApi.db.createCollection.mockResolvedValue(undefined)
  dataApi.db.rows.mockResolvedValue([{ id: 'row-1', name: 'Ada' }])
  dataApi.db.insert.mockResolvedValue({ id: 'row-2' })
  dataApi.db.update.mockResolvedValue({ id: 'row-1' })
  dataApi.db.remove.mockResolvedValue(undefined)
  dataApi.db.collectionItems.mockResolvedValue([])
  dataApi.db.documents.mockResolvedValue({ rows: [], items: [] })
  dataApi.db.vectorSearch.mockResolvedValue({ items: [], metric: 'cosine' })
  dataApi.db.aggregate.mockResolvedValue({ columns: ['count'], rows: [[0]], truncated: false, scanned: 0, durationMs: 0, requestId: '' })
  dataApi.databases.aggregateTable.mockResolvedValue({ columns: ['count'], rows: [[0]], truncated: false, scanned: 0, durationMs: 0, requestId: '' })
  dataApi.db.document.mockResolvedValue({ id: 'row-1', createdAt: '', updatedAt: '', data: {} })
  dataApi.db.patch.mockResolvedValue({ id: 'row-1' })
  dataApi.db.batch.mockResolvedValue([])
  dataApi.db.truncate.mockResolvedValue(undefined)
  dataApi.db.getCollectionSchema.mockResolvedValue({ name: 'users', fields: [] })
  dataApi.db.putCollectionSchema.mockResolvedValue({ name: 'users', fields: [] })
  dataApi.db.deleteCollectionSchema.mockResolvedValue(undefined)
  dataApi.db.getCollectionAccess.mockResolvedValue({ mode: 'off', ownerField: 'owner_id', enforced: false })
  dataApi.db.putCollectionAccess.mockResolvedValue({ mode: 'off', ownerField: 'owner_id', enforced: false })
  dataApi.db.deleteCollectionAccess.mockResolvedValue({ mode: 'off', ownerField: 'owner_id', enforced: false })
  dataApi.s3.list.mockResolvedValue([])
  dataApi.s3.listDetailed.mockResolvedValue({ folders: [], objects: [], folderMeta: [] })
  dataApi.s3.presign.mockResolvedValue({ url: 'https://example.test/obj' })
  dataApi.s3.download.mockResolvedValue(new Blob(['x']))
  dataApi.s3.createLink.mockResolvedValue({ url: '/files/token', expiresAt: '2026-01-01T00:00:00Z' })
  dataApi.s3.remove.mockResolvedValue(undefined)
  dataApi.s3.upload.mockResolvedValue({ key: 'a.txt', size: 1 })
  dataApi.s3.getSite.mockResolvedValue({ publishable: false, reason: 'site_domain_unconfigured' })
  dataApi.s3.setPublic.mockResolvedValue({ public: true, publicUrl: 'https://proj0001.simplebase.top/a.html' })
  dataApi.kv.exec.mockImplementation(emptyKvExec)
  dataApi.kv.execBatch.mockImplementation(async (_pid: string, bodies: KvExecBody[]) =>
    Promise.all(
      bodies.map(async (b) => {
        try {
          return await dataApi.kv.exec(_pid, b)
        } catch {
          return null
        }
      })
    )
  )
}
