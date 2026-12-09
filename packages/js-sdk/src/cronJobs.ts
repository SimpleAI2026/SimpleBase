import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface CronJobInput {
  name?: string
  description?: string
  schedule_kind?: string
  cron_expr?: string
  interval_seconds?: number
  run_at?: string
  func_file?: string
  func_export?: string
  input_json?: string
  enabled?: boolean
}

export interface CronJob extends CronJobInput {
  id: string
  project_id?: string
  target_kind?: string
  target_missing?: boolean
  created_at?: string
  updated_at?: string
}

export interface CronJobList {
  jobs: CronJob[]
}

export interface CronRun {
  id: string
  cron_job_id?: string
  status?: string
  started_at?: string
  finished_at?: string
  duration_ms?: number
  error?: string
  [key: string]: unknown
}

export interface CronRunList {
  runs: CronRun[]
}

export interface CronTriggerResult {
  triggered: boolean
}

export interface CronJobsApi {
  list(): Promise<CronJobList>
  get(id: string): Promise<CronJob>
  create(input: CronJobInput): Promise<CronJob>
  update(id: string, input: CronJobInput): Promise<CronJob>
  remove(id: string): Promise<void>
  runs(id: string): Promise<CronRunList>
  trigger(id: string): Promise<CronTriggerResult>
}

export function createCronJobsApi(http: HttpClient): CronJobsApi {
  const base = (id = '') => projectPath(http.projectId, `/cron-jobs${id ? `/${encodeURIComponent(id)}` : ''}`)
  return {
    list: () => http.request('GET', base()),
    get: (id) => http.request('GET', base(id)),
    create: (input) => http.request('POST', base(), { body: input }),
    update: (id, input) => http.request('PATCH', base(id), { body: input }),
    async remove(id) {
      await http.request('DELETE', base(id))
    },
    runs: (id) => http.request('GET', `${base(id)}/runs`),
    trigger: (id) => http.request('POST', `${base(id)}/trigger`, { body: {} })
  }
}
