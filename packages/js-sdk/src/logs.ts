import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface LogEvent {
  id?: string
  time?: string
  level?: string
  message?: string
  [key: string]: unknown
}

export interface LogEventList {
  events: LogEvent[]
}

export interface LogStatsResult {
  items: Record<string, unknown>[]
}

export interface LogRetention {
  scope: string
  keep_days: number
}

export interface LogSearchOptions {
  level?: string
  q?: string
  limit?: number
  from?: Date
  to?: Date
}

export interface LogStatsOptions {
  groupBy?: string
  from?: Date
  to?: Date
}

export interface LogsApi {
  search(opts?: LogSearchOptions): Promise<LogEventList>
  stats(opts?: LogStatsOptions): Promise<LogStatsResult>
  getRetention(): Promise<LogRetention>
  setRetention(days: number): Promise<LogRetention>
}

export function createLogsApi(http: HttpClient): LogsApi {
  const base = (suffix: string) => projectPath(http.projectId, `/logs${suffix}`)
  return {
    search: (opts) => http.request('GET', base(''), {
      query: {
        level: opts?.level,
        q: opts?.q,
        limit: opts?.limit,
        from: opts?.from?.toISOString(),
        to: opts?.to?.toISOString()
      }
    }),
    stats: (opts) => http.request('GET', base('/stats'), {
      query: {
        group_by: opts?.groupBy,
        from: opts?.from?.toISOString(),
        to: opts?.to?.toISOString()
      }
    }),
    getRetention: () => http.request('GET', base('/retention')),
    setRetention: (days) => http.request('PUT', base('/retention'), { body: { keep_days: days } })
  }
}
