// 数据域转换：数据库 / SQL / Schema / 集合 / 文档 / 聚合。

import type {
  AggregateQuery,
  AggregateResult,
  CollectionAccessRule,
  CollectionInfo,
  CollectionSchema,
  DatabaseItem,
  DatabaseSchema,
  DocumentItem,
  DocumentPage,
  ExternalDataSource,
  ExternalDataSourceTable,
  DbRow,
  SchemaColumn,
  SchemaDryRunResult,
  SchemaTable,
  SchemaTableRows,
  SqlBatchResult,
  SqlExecuteResult,
  SqlQueryResult,
  SqlRequest
} from '@/services/types'
import {
  isTrue,
  listOf,
  num,
  objectOf,
  optNumTruthy,
  optStr,
  orDefault,
  pick,
  str,
  type WireRecord
} from '@/services/wire'

/** DatabaseItem：后端 snake_case → UI camelCase */
export function toDatabaseItem(d: WireRecord): DatabaseItem {
  const snapshot = d.snapshot ? objectOf(d.snapshot) : undefined
  return {
    id: pick(d, 'id'),
    name: pick(d, 'name'),
    status: pick(d, 'status'),
    createdAt: pick(d, 'created_at'),
    updatedAt: pick(d, 'updated_at'),
    snapshot: d.snapshot
      ? { lastSyncedSnapshot: pick(snapshot, 'last_synced_snapshot'), syncLag: pick(snapshot, 'sync_lag') }
      : undefined,
    documentCount: typeof d.document_count === 'number' ? d.document_count : undefined,
    dataModel: d.data_model === 'sql' ? 'sql' : 'collection'
  }
}

function schemaText(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

export function toSchemaColumn(raw: unknown): SchemaColumn {
  const column = objectOf(raw)
  const mapped: SchemaColumn = {
    name: schemaText(column?.name),
    type: schemaText(column?.type),
    nullable: column?.nullable !== false
  }
  if (column?.sensitive === true) mapped.sensitive = true
  return mapped
}

export function toSchemaTableRows(raw: unknown): SchemaTableRows {
  const body = objectOf(raw)
  const columns = listOf(body?.columns, toSchemaColumn)
  const rows: unknown[][] = []
  const rawRows = body?.rows
  if (Array.isArray(rawRows)) {
    for (const row of rawRows) {
      rows.push(Array.isArray(row) ? Array.from(row) : [])
    }
  }
  const limit = body?.limit
  const offset = body?.offset
  const total = body?.total
  return {
    table: schemaText(body?.table),
    columns,
    rows,
    limit: typeof limit === 'number' ? limit : 0,
    offset: typeof offset === 'number' ? offset : 0,
    total: typeof total === 'number' ? total : 0
  }
}

export function toSchemaTable(raw: unknown): SchemaTable {
  const table = objectOf(raw)
  const columns = listOf(table?.columns, toSchemaColumn)
  return { name: schemaText(table?.name), columns }
}

export function toDatabaseSchema(raw: unknown): DatabaseSchema {
  const body = objectOf(raw)
  const tables = listOf(body?.tables, toSchemaTable)
  return { tables }
}

/** SQL 请求：UI camelCase → 后端 snake_case */
export function toSqlPayload(req: SqlRequest) {
  return { sql: req.sql, args: req.args, max_rows: req.maxRows }
}

/** SQL query 响应：后端 → UI（rows 保持二维数组，由页面按 columns zip） */
export function toQueryResult(r: WireRecord): SqlQueryResult {
  return {
    columns: orDefault(r, 'columns', []),
    rows: orDefault(r, 'rows', []),
    rowCount: orDefault(r, 'row_count', 0),
    durationMs: orDefault(r, 'duration_ms', 0),
    requestId: orDefault(r, 'request_id', '')
  }
}

export function toExecuteResult(r: WireRecord): SqlExecuteResult {
  return {
    rowsAffected: orDefault(r, 'rows_affected', 0),
    durability: orDefault(r, 'durability', ''),
    durationMs: orDefault(r, 'duration_ms', 0),
    requestId: orDefault(r, 'request_id', '')
  }
}

export function toBatchResult(r: WireRecord): SqlBatchResult {
  const items = orDefault<WireRecord[]>(r, 'results', []).map((it) => ({
    index: num(it, 'index'),
    rowsAffected: pick<number>(it, 'rows_affected'),
    durationMs: pick<number>(it, 'duration_ms'),
    errorCode: pick<string>(it, 'error_code'),
    errorMessage: pick<string>(it, 'error_message')
  }))
  const error = r.error ? objectOf(r.error) : undefined
  const err = r.error
    ? { failedIndex: pick<number>(error, 'failed_index'), code: pick<string>(error, 'code'), message: pick<string>(error, 'message') }
    : undefined
  return {
    results: items,
    durability: str(r, 'durability'),
    durationMs: num(r, 'duration_ms'),
    requestId: str(r, 'request_id'),
    error: err
  }
}

export function collectionWire(value: unknown): Record<string, unknown> {
  return objectOf(value) ?? {}
}

export function toCollectionInfo(value: unknown): CollectionInfo {
  const raw = collectionWire(value)
  return {
    name: str(raw, 'name'),
    schemaMode: raw.schema_mode === 'view' ? 'view' : 'json',
    fieldCount: num(raw, 'field_count'),
    documentCount: num(raw, 'document_count'),
    registered: isTrue(raw, 'registered')
  }
}

/** CollectionAccessRule：后端 `owner_field` → UI `ownerField`。 */
export function toCollectionAccessRule(value: unknown): CollectionAccessRule {
  const raw = objectOf(value) ?? {}
  const mode = raw.mode === 'owner_read' || raw.mode === 'owner_write' ? raw.mode : 'off'
  const rules: CollectionAccessRule['rules'] = {}
  const rawRules = objectOf(raw.rules) ?? {}
  for (const op of ['list', 'view', 'create', 'update', 'delete'] as const) {
    if (typeof rawRules[op] === 'string' && rawRules[op]) rules[op] = rawRules[op]
  }
  return {
    mode,
    ownerField: str(raw, 'owner_field', 'owner_id'),
    rules: Object.keys(rules).length ? rules : undefined,
    enforced: isTrue(raw, 'enforced')
  }
}

export function toCollectionSchema(value: unknown): CollectionSchema {
  const raw = collectionWire(value)
  const fields = listOf(raw.fields)
  return {
    id: optStr(raw, 'id'),
    projectId: optStr(raw, 'project_id'),
    name: str(raw, 'name'),
    schemaMode: raw.schema_mode === 'view' ? 'view' : 'json',
    viewQuery: optStr(raw, 'view_query'),
    fields: fields.map((entry) => {
      const field = collectionWire(entry)
      const options = collectionWire(field.options)
      const type = str(field, 'type', 'text') as CollectionSchema['fields'][number]['type']
      return {
        name: str(field, 'name'),
        type,
        required: isTrue(field, 'required'),
        unique: isTrue(field, 'unique'),
        default: field.default,
        hidden: isTrue(field, 'hidden'),
        readonly: isTrue(field, 'readonly'),
        options: {
          min: typeof options.min === 'number' || typeof options.min === 'string' ? options.min : undefined,
          max: typeof options.max === 'number' || typeof options.max === 'string' ? options.max : undefined,
          pattern: optStr(options, 'pattern'),
          values: Array.isArray(options.values) ? options.values.map(String) : undefined,
          maxSelect: optNumTruthy(options, 'max_select'),
          maxSize: optNumTruthy(options, 'max_size'),
          onlyInt: isTrue(options, 'only_int'),
          exceptDomains: Array.isArray(options.except_domains) ? options.except_domains.map(String) : undefined,
          onlyDomains: Array.isArray(options.only_domains) ? options.only_domains.map(String) : undefined,
          dimensions: options.dimensions === undefined ? undefined : Number(options.dimensions)
        }
      }
    })
  }
}

export function toDocumentItem(value: unknown): DocumentItem {
  const raw = collectionWire(value)
  return {
    id: str(raw, 'id'),
    createdAt: str(raw, 'created_at'),
    updatedAt: str(raw, ['updated_at', 'created_at']),
    data: collectionWire(raw.data)
  }
}

export function toDocumentPage(value: unknown): DocumentPage {
  const raw = collectionWire(value)
  const total = raw.total
  return {
    rows: listOf<DbRow>(raw.rows),
    items: listOf(raw.items, toDocumentItem),
    nextCursor: optStr(raw, 'next_cursor'),
    total: typeof total === 'number' ? total : undefined
  }
}

/** 聚合请求 → query string 参数。数组与驼峰在这里转成后端的 snake_case；空值整键丢弃。 */
export function toAggregateParams(query: AggregateQuery): Record<string, string | number> {
  const params: Record<string, string | number> = {}
  const put = (key: string, value: string | number | undefined) => {
    if (value === undefined || value === '') return
    params[key] = value
  }
  put('mode', query.mode)
  put('metrics', query.metrics && query.metrics.length ? query.metrics.join(',') : undefined)
  put('group_by', query.groupBy)
  put('series', query.series)
  put('x', query.x)
  put('y', query.y)
  put('size', query.size)
  put('filter', query.filter)
  put('sort', query.sort)
  put('limit', query.limit)
  if (query.withTotal) params.with_total = 1
  return params
}

export function toAggregateResult(value: unknown): AggregateResult {
  const raw = collectionWire(value)
  const total = Number(raw.total)
  return {
    columns: listOf(raw.columns, String),
    rows: listOf<unknown[]>(raw.rows),
    // 后端不提供时是 undefined（不是 0）：调用方要区分「总量为 0」与「没有总量」。
    ...(raw.total === undefined || raw.total === null || !Number.isFinite(total) ? {} : { total }),
    truncated: isTrue(raw, 'truncated'),
    scanned: num(raw, 'scanned'),
    durationMs: num(raw, 'duration_ms'),
    requestId: str(raw, 'request_id')
  }
}

export function toSchemaDryRun(value: unknown): SchemaDryRunResult {
  const raw = collectionWire(value)
  const invalid = listOf(raw.invalid)
  return {
    invalid: invalid.map((entry) => {
      const item = collectionWire(entry)
      return { id: str(item, 'id'), field: str(item, 'field'), reason: str(item, 'reason') }
    }),
    scanned: num(raw, 'scanned'),
    truncated: isTrue(raw, 'truncated')
  }
}

export function toExternalDataSource(raw: WireRecord): ExternalDataSource {
  return {
    id: str(raw, 'id'),
    kind: raw.kind === 'mysql' ? 'mysql' : 'postgres',
    host: str(raw, 'host'),
    port: num(raw, 'port'),
    database: str(raw, 'database'),
    username: str(raw, 'username'),
    readOnly: isTrue(raw, 'read_only'),
    status: str(raw, 'status')
  }
}

export function toExternalDataSourceTables(raw: unknown): ExternalDataSourceTable[] {
  const root = objectOf(raw) ?? {}
  return listOf(root.tables, (table: WireRecord) => ({
    name: str(table, 'name'),
    columns: listOf(table.columns, (column: WireRecord) => ({ name: str(column, 'name'), dataType: str(column, 'data_type') }))
  }))
}
