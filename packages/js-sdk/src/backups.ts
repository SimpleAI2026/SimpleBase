import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface Backup {
  id: string
  project_id?: string
  size_bytes?: number
  sha256?: string
  engine?: string
  format_version?: number
  status?: string
  created_at?: string
  expires_at?: string
}

export interface BackupList {
  items: Backup[]
}

export interface BackupsApi {
  list(): Promise<BackupList>
  create(): Promise<Backup>
  remove(id: string): Promise<void>
  restore(id: string): Promise<void>
}

export function createBackupsApi(http: HttpClient): BackupsApi {
  const base = (id = '') => projectPath(http.projectId, `/backups${id ? `/${encodeURIComponent(id)}` : ''}`)
  return {
    list: () => http.request('GET', base()),
    create: () => http.request('POST', base(), { body: {} }),
    async remove(id) {
      await http.request('DELETE', base(id))
    },
    async restore(id) {
      await http.request('POST', `${base(id)}/restore`, { body: {} })
    }
  }
}
