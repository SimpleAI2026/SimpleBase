import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface FunctionInfo {
  id: string
  name: string
  file: string
  description?: string
  active_version?: number
  latest_version?: number
  published?: boolean
  exports?: string[]
  source?: string
  created_at?: string
  updated_at?: string
}

export interface FunctionList {
  functions: FunctionInfo[]
}

export interface FunctionVersion {
  version: number
  exports?: string[]
  note?: string
  created_at?: string
  active?: boolean
  source?: string
}

export interface FunctionVersionList {
  versions: FunctionVersion[]
}

export interface FunctionActivationResult {
  active_version: number
}

export interface FunctionRunResult {
  ok?: boolean
  status_code?: number
  duration_ms?: number
  version?: number
  active_version?: number
  function_name?: string
  data?: unknown
  error?: string
  [key: string]: unknown
}

export interface FunctionVersionsApi {
  list(name: string): Promise<FunctionVersionList>
  get(name: string, version: string | number): Promise<FunctionVersion>
  create(name: string, source: string, note: string, opts?: { activate?: boolean }): Promise<FunctionVersion>
  activate(name: string, version: string | number): Promise<FunctionActivationResult>
}

export interface FunctionsApi {
  list(): Promise<FunctionList>
  get(name: string): Promise<FunctionInfo>
  create(name: string, source: string, description: string, opts?: { activate?: boolean }): Promise<FunctionInfo>
  update(name: string, description: string): Promise<FunctionInfo>
  remove(name: string): Promise<void>
  versions: FunctionVersionsApi
  test(name: string, version: string | number, exportName: string, body?: unknown): Promise<FunctionRunResult>
  invoke(name: string, exportName: string, body?: unknown): Promise<FunctionRunResult>
}

export function createFunctionsApi(http: HttpClient): FunctionsApi {
  const base = (name = '') => projectPath(http.projectId, `/gofunctions${name ? `/${encodeURIComponent(name)}` : ''}`)
  const versionPath = (name: string, version: string | number, suffix = '') =>
    `${base(name)}/versions/${encodeURIComponent(String(version))}${suffix}`
  return {
    list: () => http.request('GET', base()),
    get: (name) => http.request('GET', base(name)),
    create(name, source, description, opts) {
      return http.request('POST', base(), {
        body: { name, source, description, activate: opts?.activate ?? true }
      })
    },
    update: (name, description) => http.request('PATCH', base(name), { body: { description } }),
    async remove(name) {
      await http.request('DELETE', base(name))
    },
    versions: {
      list: (name) => http.request('GET', `${base(name)}/versions`),
      get: (name, version) => http.request('GET', versionPath(name, version)),
      create(name, source, note, opts) {
        return http.request('POST', `${base(name)}/versions`, {
          body: { source, note, activate: opts?.activate ?? false }
        })
      },
      activate: (name, version) => http.request('POST', versionPath(name, version, '/activate'), { body: {} })
    },
    test(name, version, exportName, body = {}) {
      return http.request('POST', versionPath(name, version, '/test'), {
        body: { function_name: exportName, body }
      })
    },
    invoke(name, exportName, body = {}) {
      const path = `/go/${encodeURIComponent(http.projectId)}/${encodeURIComponent(name)}/${encodeURIComponent(exportName)}`
      return http.request('POST', path, { body })
    }
  }
}
