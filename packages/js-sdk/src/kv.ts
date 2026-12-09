import type { HttpClient } from './http.js'
import { projectPath } from './http.js'

export interface KvApi {
  exec(argv: string[]): Promise<unknown>
}

export function createKvApi(http: HttpClient): KvApi {
  return {
    exec(argv) {
      if (argv.length === 0) throw new Error('kv command is required')
      return http.request('POST', projectPath(http.projectId, '/kv'), {
        body: { type: 'cmd', argvs: argv }
      })
    }
  }
}
