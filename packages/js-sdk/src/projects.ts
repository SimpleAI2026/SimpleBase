import type { HttpClient } from './http.js'

export interface Project {
  id: string
  name: string
  engine?: string
  tenant_id?: string
  personal?: boolean
  created_at?: string
  [key: string]: unknown
}

export interface ProjectList {
  projects: Project[]
}

export interface CreateProjectInput {
  name: string
  engine?: 'duckdb' | 'sqlite'
  id?: string
}

export interface ProjectsApi {
  list(): Promise<ProjectList>
  create(input: CreateProjectInput): Promise<Project>
}

export function createProjectsApi(http: HttpClient): ProjectsApi {
  return {
    list: () => http.request('GET', '/v1/projects'),
    create: (input) => http.request('POST', '/v1/projects', { body: input })
  }
}
