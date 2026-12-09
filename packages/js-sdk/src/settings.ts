import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface Settings {
  [key: string]: unknown
}

export interface QuotaSnapshot {
  llm_allowed: boolean
  database_allowed: boolean
  [key: string]: unknown
}

export interface AuditEntry {
  id: string
  kind?: string
  status?: string
  created_at?: string
  [key: string]: unknown
}

export interface AuditList {
  operations: AuditEntry[]
  limit: number
}

export interface SettingsApi {
  getSettings(): Promise<Settings>
  putSettings(settings: Settings): Promise<Settings>
  getQuota(): Promise<QuotaSnapshot>
  listAudit(opts?: { limit?: number }): Promise<AuditList>
}

export function createSettingsApi(http: HttpClient): SettingsApi {
  const base = (suffix: string) => projectPath(http.projectId, suffix)
  return {
    getSettings: () => http.request('GET', base('/settings')),
    putSettings: (settings) => http.request('PUT', base('/settings'), { body: settings }),
    getQuota: () => http.request('GET', base('/quota')),
    listAudit: (opts) => http.request('GET', base('/audit'), { query: { limit: opts?.limit } })
  }
}
