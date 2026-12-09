import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface APIKey {
  id: string
  permissions: string[]
  secret?: string
  created_at?: string
}

export interface APIKeyList {
  keys: APIKey[]
}

export interface APIKeysApi {
  list(): Promise<APIKeyList>
  create(permissions: string[]): Promise<APIKey>
  revoke(id: string): Promise<void>
}

export function createAPIKeysApi(http: HttpClient): APIKeysApi {
  const base = (id = '') => projectPath(http.projectId, `/api-keys${id ? `/${encodeURIComponent(id)}` : ''}`)
  return {
    list: () => http.request('GET', base()),
    create: (permissions) => http.request('POST', base(), { body: { permissions } }),
    async revoke(id) {
      await http.request('DELETE', base(id))
    }
  }
}
