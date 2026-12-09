import { createHttpClient, type HttpClient } from './http.js'
import { createDatabasesApi, type DatabasesApi } from './databases.js'
import { createSqlApi, type SqlApi } from './sql.js'
import { createCollectionsApi, type CollectionsApi, type CollectionApi } from './collections.js'
import { createStorageApi, type StorageApi } from './storage.js'
import { createSandboxesApi, type SandboxesApi } from './sandboxes.js'
import { createKvApi, type KvApi } from './kv.js'
import { createFunctionsApi, type FunctionsApi } from './functions.js'
import { createCronJobsApi, type CronJobsApi } from './cronJobs.js'
import { createTriggersApi, type TriggersApi } from './triggers.js'
import { createLogsApi, type LogsApi } from './logs.js'
import { createBackupsApi, type BackupsApi } from './backups.js'
import { createMigrationsApi, type MigrationsApi } from './migrations.js'
import { createProjectsApi, type ProjectsApi } from './projects.js'
import { createAPIKeysApi, type APIKeysApi } from './apiKeys.js'
import { createUsersApi, type UsersApi } from './users.js'
import { createSettingsApi, type SettingsApi } from './settings.js'
import { createEndUsersApi, type EndUsersApi, type EndUserSession } from './endUsers.js'
import type { CreateClientOptions } from './types.js'
import { SimpleBaseError } from './errors.js'

export interface DatabaseRef {
  readonly id: string
  sql: SqlApi
  collections: CollectionsApi
  collection(name: string): CollectionApi
}

export interface SimpleBaseClient {
  readonly projectId: string
  readonly url: string
  databases: DatabasesApi
  storage: StorageApi
  sandboxes: SandboxesApi
  kv: KvApi
  functions: FunctionsApi
  cronJobs: CronJobsApi
  triggers: TriggersApi
  logs: LogsApi
  backups: BackupsApi
  migrations: MigrationsApi
  projects: ProjectsApi
  apiKeys: APIKeysApi
  users: UsersApi
  settings: SettingsApi
  endUsers: EndUsersApi
  asEndUser(session: EndUserSession): SimpleBaseClient
  /** Default-database SQL helpers (requires databaseId in createClient or .database()) */
  sql: SqlApi
  collections: CollectionsApi
  collection(name: string): CollectionApi
  database(id: string): DatabaseRef
  raw: {
    request: HttpClient['request']
  }
}

function requireDbId(id: string | undefined, action: string): string {
  if (!id) {
    throw new SimpleBaseError({
      message: `${action} requires databaseId — pass createClient({ databaseId }) or use client.database(id)`,
      status: 0,
      code: 'database_id_required'
    })
  }
  return id
}

export function createClient(opts: CreateClientOptions): SimpleBaseClient {
  if (!opts?.url) throw new Error('url is required')
  if (!opts?.apiKey && !opts?.endUserToken) throw new Error('apiKey or endUserToken is required')
  if (!opts?.projectId) throw new Error('projectId is required')

  const http = createHttpClient(opts)
  const databases = createDatabasesApi(http)
  const storage = createStorageApi(http)
  let defaultDatabaseId = opts.databaseId

  const database = (id: string): DatabaseRef => {
    const sql = createSqlApi(http, id)
    const collections = createCollectionsApi(http, id)
    return {
      id,
      sql,
      collections,
      collection: (name) => collections.collection(name)
    }
  }

  const client: SimpleBaseClient = {
    projectId: opts.projectId,
    url: http.baseUrl,
    databases,
    storage,
    sandboxes: createSandboxesApi(http),
    kv: createKvApi(http),
    functions: createFunctionsApi(http),
    cronJobs: createCronJobsApi(http),
    triggers: createTriggersApi(http),
    logs: createLogsApi(http),
    backups: createBackupsApi(http),
    migrations: createMigrationsApi(http),
    projects: createProjectsApi(http),
    apiKeys: createAPIKeysApi(http),
    users: createUsersApi(http),
    settings: createSettingsApi(http),
    endUsers: createEndUsersApi(http),
    asEndUser(session) {
      return createClient({ ...opts, apiKey: undefined, endUserToken: session.token })
    },
    get sql() {
      return createSqlApi(http, requireDbId(defaultDatabaseId, 'sql'))
    },
    get collections() {
      return createCollectionsApi(http, requireDbId(defaultDatabaseId, 'collections'))
    },
    collection(name) {
      return createCollectionsApi(http, requireDbId(defaultDatabaseId, 'collection')).collection(name)
    },
    database,
    raw: {
      request: http.request.bind(http)
    }
  }

  return client
}
