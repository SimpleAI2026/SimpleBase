import type { HttpClient } from './http.js'

export interface User {
  id: string
  username: string
  password?: string
  role?: string
  display_name?: string
  email?: string
  status?: string
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

export interface UserList {
  users: User[]
  next_cursor?: string
}

export interface UserInput {
  username?: string
  password?: string
  role?: string
  display_name?: string
  email?: string
  status?: string
}

export interface UsersApi {
  list(opts?: { limit?: number; cursor?: string }): Promise<UserList>
  get(id: string): Promise<User>
  create(input: UserInput): Promise<User>
  update(id: string, input: UserInput): Promise<User>
  remove(id: string): Promise<void>
}

export function createUsersApi(http: HttpClient): UsersApi {
  const base = (id = '') => `/v1/users${id ? `/${encodeURIComponent(id)}` : ''}`
  return {
    list: (opts) => http.request('GET', base(), { query: { limit: opts?.limit, cursor: opts?.cursor } }),
    get: (id) => http.request('GET', base(id)),
    create: (input) => http.request('POST', base(), { body: input }),
    update: (id, input) => http.request('PATCH', base(id), { body: input }),
    async remove(id) {
      await http.request('DELETE', base(id))
    }
  }
}
