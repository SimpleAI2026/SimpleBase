// 文件说明：http-api/data.ts — `httpApi` 的数据面（数据库、SQL、集合文档、KV）部分；只在这里出现对应的 URL 与 wire → UI 转换。
// 与 http-api.ts、其余域文件共同组成 `Api` 的唯一实现，不要在页面里直接 import 本文件。
import type { CreateDatabaseInput, DbRow, ViewDryRunResult, CollectionImportResult, ExternalDataSourceInput, S3Object } from '@/services/types'
import { toS3FolderMeta, toS3PublicResult, toS3SiteInfo } from '@/services/converters/platform'
import {
  toCollectionAccessRule,
  toCollectionInfo,
  toCollectionSchema,
  toDatabaseItem,
  toDatabaseSchema,
  toDocumentItem,
  toDocumentPage,
  toExternalDataSource,
  toExternalDataSourceTables,
  toAggregateParams,
  toAggregateResult,
  toExecuteResult,
  toQueryResult,
  toSchemaColumn,
  toSchemaDryRun,
  toSchemaTable,
  toSchemaTableRows,
  toBatchResult,
  toSqlPayload
} from '@/services/converters/data'
import { dataCollectionsPath, databaseResourcePath, kvPath, projectPath } from '@/services/paths'
import { isTrue, listOf, num, str, type WireRecord } from '@/services/wire'
import { del, done, get, patch, post, put } from '@/services/http-api/request'
import type { Api } from '@/services/types'


export const dataApi = {
  databases: {
    list: (projectId) =>
      get(projectPath(projectId, 'databases'), { params: { limit: 200 } })
        .then((d) => listOf(d?.databases, (raw: WireRecord) => toDatabaseItem(raw))),
    create: (projectId, input: CreateDatabaseInput) =>
      post(projectPath(projectId, 'databases'), {
        name: input.name,
        data_model: input.dataModel,
        init_sql: input.initSql
      }).then((d) => toDatabaseItem(d ?? {})),
    remove: (projectId, databaseId) =>
      done(del(projectPath(projectId, 'databases', databaseId))),
    schema: (projectId, databaseId) =>
      get(databaseResourcePath(projectId, databaseId, '/schema'))
        .then((d) => toDatabaseSchema(d)),
    tableRows: (projectId, databaseId, table, query) =>
      get(projectPath(projectId, 'databases', databaseId, 'schema', 'tables', table, 'rows'), {
        // filter 为空时不带该键，请求与改造前逐字一致。
        params: { limit: query.limit, offset: query.offset, ...(query.filter ? { filter: query.filter } : {}) }
      }).then((d) => toSchemaTableRows(d)),
    aggregateTable: (projectId, databaseId, table, query) =>
      get(projectPath(projectId, 'databases', databaseId, 'schema', 'tables', table, 'aggregate'), {
        params: toAggregateParams(query)
      }).then((d) => toAggregateResult(d)),
    createTable: (projectId, databaseId, table) =>
      post(databaseResourcePath(projectId, databaseId, '/schema/tables'), {
        name: table.name,
        columns: table.columns.map((column) => ({
          name: column.name,
          type: column.type,
          nullable: column.nullable
        }))
      }).then((d) => toSchemaTable(d)),
    addColumn: (projectId, databaseId, column) =>
      post(databaseResourcePath(projectId, databaseId, '/schema/columns'), {
        table: column.table,
        name: column.name,
        type: column.type,
        nullable: column.nullable
      }).then((d) => toSchemaColumn(d))
  },

  dataSources: {
    list: (projectId) => get(projectPath(projectId, 'data-sources'))
      .then((d) => listOf(d?.items, (raw: WireRecord) => toExternalDataSource(raw))),
    attach: (projectId, input: ExternalDataSourceInput) => post(projectPath(projectId, 'data-sources'), {
      kind: input.kind,
      host: input.host,
      port: input.port,
      database: input.database,
      username: input.username,
      password: input.password || undefined,
      credential_ref: input.credentialRef || undefined,
      read_only: input.readOnly
    }).then((d) => toExternalDataSource(d ?? {})),
    probe: (projectId, input: ExternalDataSourceInput) => post(projectPath(projectId, 'data-sources', 'probe'), {
      kind: input.kind,
      host: input.host,
      port: input.port,
      database: input.database || undefined,
      username: input.username,
      password: input.password || undefined,
      credential_ref: input.credentialRef || undefined,
      read_only: input.readOnly
    }).then((d) => listOf<unknown, string>(d?.databases, (name) => String(name ?? ''))),
    remove: (projectId, id) => done(del(projectPath(projectId, 'data-sources', id))),
    metadata: (projectId, id) => get(projectPath(projectId, 'data-sources', id, 'schema'))
      .then((d) => toExternalDataSourceTables(d))
  },

  sql: {
    query: (projectId, databaseId, req) =>
      post(projectPath(projectId, 'databases', databaseId, 'query'), toSqlPayload(req))
        .then((d) => toQueryResult(d ?? {})),
    execute: (projectId, databaseId, req) =>
      post(projectPath(projectId, 'databases', databaseId, 'execute'), toSqlPayload(req))
        .then((d) => toExecuteResult(d ?? {})),
    batch: (projectId, databaseId, req) =>
      post(projectPath(projectId, 'databases', databaseId, 'batch'), {
        statements: req.statements.map(toSqlPayload),
        transactional: req.transactional
      }).then((d) => toBatchResult(d ?? {}))
  },

  db: {
    collections: (projectId, databaseId) =>
      get(dataCollectionsPath(projectId, databaseId)).then((d) =>
        listOf(d?.collections)
      ),
    createCollection: (projectId, databaseId, name) =>
      done(post(dataCollectionsPath(projectId, databaseId), { name })),
    rows: (projectId, databaseId, collection, query) =>
      get(dataCollectionsPath(projectId, databaseId, collection), { params: query })
        .then((d) => listOf<DbRow>(d?.rows)),
    insert: (projectId, databaseId, collection, payload) =>
      post<DbRow>(dataCollectionsPath(projectId, databaseId, collection) + '/documents', payload),
    update: (projectId, databaseId, collection, id, payload) =>
      put<DbRow>(
        dataCollectionsPath(projectId, databaseId, collection) +
          '/documents/' +
          encodeURIComponent(id),
        payload
      ),
    remove: (projectId, databaseId, collection, id) =>
      done(del(
        dataCollectionsPath(projectId, databaseId, collection) +
          '/documents/' +
          encodeURIComponent(id)
      )),
    collectionItems: (projectId, databaseId) =>
      get(dataCollectionsPath(projectId, databaseId)).then((d) =>
        listOf(d?.items, (raw: WireRecord) => toCollectionInfo(raw))
      ),
    exportCollection: (projectId, databaseId, collection, format, query) =>
      get<Blob>(dataCollectionsPath(projectId, databaseId, collection) + '/export', {
        params: { ...query, format }, responseType: 'blob'
      }),
    importCollection: (projectId, databaseId, collection, file, format, dryRun = false) =>
      post(dataCollectionsPath(projectId, databaseId, collection) + '/import', file, {
        params: { dry_run: dryRun ? 1 : undefined },
        headers: { 'Content-Type': format === 'csv' ? 'text/csv' : 'application/x-ndjson' }
      }).then((d): CollectionImportResult => ({
        dryRun: isTrue(d, 'dry_run'),
        scanned: num(d, 'scanned'),
        imported: num(d, 'imported')
      })),
    dryRunView: (projectId, databaseId, name, query) =>
      post(dataCollectionsPath(projectId, databaseId) + '/meta/dry-run-view', { name, query })
        .then((d): ViewDryRunResult => ({
          columns: listOf(d?.columns, String),
          fields: Array.isArray(d?.fields) ? d.fields.map((field: unknown) => toCollectionSchema({ fields: [field] }).fields[0]) : [],
          items: listOf(d?.items, (raw: unknown) => toDocumentItem(raw)),
          scanned: num(d, 'scanned')
        })),
    documents: (projectId, databaseId, collection, query) =>
      get(dataCollectionsPath(projectId, databaseId, collection), { params: query })
        .then((d) => toDocumentPage(d)),
    vectorSearch: (projectId, databaseId, collection, input) =>
      post(dataCollectionsPath(projectId, databaseId, collection) + '/vector-search', {
        field: input.field,
        vector: input.vector,
        metric: input.metric || 'cosine',
        top_k: input.topK,
        include_vector: input.includeVector
      }).then((d) => ({ items: listOf(d?.items), metric: str(d, 'metric', 'cosine') })),
    document: (projectId, databaseId, collection, id) =>
      get(
        dataCollectionsPath(projectId, databaseId, collection) + '/documents/' + encodeURIComponent(id)
      ).then((d) => toDocumentItem(d)),
    aggregate: (projectId, databaseId, collection, query) =>
      get(dataCollectionsPath(projectId, databaseId, collection) + '/aggregate', {
        params: toAggregateParams(query)
      }).then((d) => toAggregateResult(d)),
    patch: (projectId, databaseId, collection, id, payload) =>
      patch<DbRow>(
        dataCollectionsPath(projectId, databaseId, collection) + '/documents/' + encodeURIComponent(id),
        payload
      ),
    batch: (projectId, databaseId, collection, documents) =>
      post(dataCollectionsPath(projectId, databaseId, collection) + '/documents/batch', { documents })
        .then((d) => listOf(d?.items, (raw: unknown) => toDocumentItem(raw))),
    truncate: (projectId, databaseId, collection) =>
      done(del(dataCollectionsPath(projectId, databaseId, collection))),
    getCollectionSchema: (projectId, databaseId, collection) =>
      get(dataCollectionsPath(projectId, databaseId, collection) + '/meta')
        .then((d) => toCollectionSchema(d)),
    putCollectionSchema: (projectId, databaseId, schema, dryRun = false) =>
      put(
        dataCollectionsPath(projectId, databaseId, schema.name) + '/meta',
        {
          name: schema.name,
          schema_mode: schema.schemaMode || 'json',
          view_query: schema.viewQuery,
          fields: schema.fields.map((field) => ({
            ...field,
            options: {
              min: field.options.min,
              max: field.options.max,
              pattern: field.options.pattern,
              values: field.options.values,
              max_select: field.options.maxSelect,
              max_size: field.options.maxSize,
              only_int: field.options.onlyInt,
              except_domains: field.options.exceptDomains,
              only_domains: field.options.onlyDomains,
              dimensions: field.options.dimensions
            }
          }))
        },
        { params: { dry_run: dryRun ? 1 : undefined } }
      ).then((d) => Array.isArray(d?.invalid) ? toSchemaDryRun(d) : toCollectionSchema(d)),
    deleteCollectionSchema: (projectId, databaseId, collection) =>
      done(del(dataCollectionsPath(projectId, databaseId, collection) + '/meta')),
    getCollectionAccess: (projectId, databaseId, collection) =>
      get(dataCollectionsPath(projectId, databaseId, collection) + '/access')
        .then((d) => toCollectionAccessRule(d)),
    putCollectionAccess: (projectId, databaseId, collection, rule) =>
      put(dataCollectionsPath(projectId, databaseId, collection) + '/access', {
        mode: rule.mode,
        owner_field: rule.ownerField,
        rules: rule.rules
      }).then((d) => toCollectionAccessRule(d)),
    deleteCollectionAccess: (projectId, databaseId, collection) =>
      del(dataCollectionsPath(projectId, databaseId, collection) + '/access')
        .then((d) => toCollectionAccessRule(d))
  },

  kv: {
    /** 项目级单端点：读/结构命令 type=cmd，按类型写入 type=String 等 */
    exec: (projectId, body) =>
      post(kvPath(projectId), body),
    /** 顺序执行多条命令（非事务）；任一失败即停止 */
    execBatch: (projectId, bodies) =>
      Promise.all(bodies.map((b) => post(kvPath(projectId), b)))
  },

  s3: {
    list: (projectId, prefix) =>
      get(projectPath(projectId, 's3', 'objects'), {
        params: { prefix }
      }).then((d) => listOf<S3Object>(d)),
    listDetailed: (projectId, prefix) =>
      get(projectPath(projectId, 's3', 'objects'), { params: { prefix, delimiter: '/' } })
        .then((d) => ({
          folders: listOf(d?.folders),
          objects: listOf(d?.objects),
          folderMeta: listOf(d?.folderMeta, (raw: WireRecord) => toS3FolderMeta(raw)),
          ...(d?.site ? { site: toS3SiteInfo(d.site) } : {})
        })),
    getSite: (projectId) =>
      get(projectPath(projectId, 's3', 'site')).then((d) => toS3SiteInfo(d)),
    setPublic: (projectId, key, kind, isPublic) =>
      put(projectPath(projectId, 's3', 'public'), { key, kind, public: isPublic })
        .then((d) => toS3PublicResult(d)),
    presign: (projectId, key) =>
      get<{ url: string }>(projectPath(projectId, 's3', 'presign'), { params: { key } }),
    download: (projectId, key) =>
      get<Blob>(projectPath(projectId, 's3', 'objects', 'content'), { params: { key }, responseType: 'blob' }),
    createLink: (projectId, key, ttlSeconds = 900) =>
      post(projectPath(projectId, 's3', 'link'), { key, ttl_seconds: ttlSeconds })
        .then((d) => ({ url: str(d, 'url'), expiresAt: str(d, 'expires_at') })),
    remove: (projectId, key) =>
      done(del(projectPath(projectId, 's3', 'objects'), { params: { key } })),
    upload: (projectId, key, file, onProgress, signal) => {
      const fd = new FormData()
      fd.append('key', key)
      fd.append('file', file)
      return post<S3Object>(projectPath(projectId, 's3', 'objects'), fd, {
        // 实例默认 15s，50MB 上传会先被掐断。
        timeout: 0,
        signal,
        onUploadProgress: (e) => {
          if (onProgress && e.total) onProgress(Math.round((e.loaded / e.total) * 100))
        }
      })
    }
  },
} satisfies Partial<Api>
