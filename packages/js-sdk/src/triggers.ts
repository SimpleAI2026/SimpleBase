import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface FunctionTrigger {
  id?: string
  project_id?: string
  kind: string
  target: string
  events: string[]
  func_file: string
  func_export: string
  filter?: string
  enabled: boolean
  created_at?: string
  updated_at?: string
}

export interface FunctionTriggerList {
  items: FunctionTrigger[]
}

export interface TriggersApi {
  list(): Promise<FunctionTriggerList>
  create(input: FunctionTrigger): Promise<FunctionTrigger>
  update(id: string, patch: Partial<FunctionTrigger>): Promise<FunctionTrigger>
  remove(id: string): Promise<void>
  invoke(id: string, body: Record<string, unknown>): Promise<void>
}

export function createTriggersApi(http: HttpClient): TriggersApi {
  const base = (id = '') => projectPath(http.projectId, `/function-triggers${id ? `/${encodeURIComponent(id)}` : ''}`)
  return {
    list: () => http.request('GET', base()),
    create: (input) => http.request('POST', base(), { body: input }),
    update: (id, patch) => http.request('PATCH', base(id), { body: patch }),
    async remove(id) {
      await http.request('DELETE', base(id))
    },
    async invoke(id, body) {
      await http.request('POST', `${base(id)}/invoke`, { body })
    }
  }
}
