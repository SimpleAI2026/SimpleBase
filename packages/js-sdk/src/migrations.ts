import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface MigrationTableStatus {
  name: string
  present: boolean
}

export interface MigrationStatus {
  format_version: number
  ready: boolean
  expected: number
  present: number
  missing: string[]
  tables: MigrationTableStatus[]
}

export interface MigrationPlan {
  format_version: number
  pending: string[]
  statements: string[]
}

export interface MigrationsApi {
  status(): Promise<MigrationStatus>
  plan(): Promise<MigrationPlan>
}

export function createMigrationsApi(http: HttpClient): MigrationsApi {
  return {
    status: () => http.request('GET', projectPath(http.projectId, '/migrations/status')),
    plan: () => http.request('GET', projectPath(http.projectId, '/migrations/plan'))
  }
}
