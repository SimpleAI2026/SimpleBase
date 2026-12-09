// api-mock：测试共享的 `api` 单桶 mock（T-01 按域拆分后的组装入口）。
//
// 83+ 个测试文件仍从 `@/test/api-mock` 导入：`api` 在这里拼成单例，命名空间按拆分前的键顺序逐一引用，
// `resetApiMocks` 的重置遍历顺序因此不变；`applyApiDefaults` 仍只在模块加载时调用一次
// （各域文件不自行应用默认值）。kv.exec / execBatch 已按 Api 真实签名定型。
import { vi } from 'vitest'
import type { KvExecBody } from '@/services/types'
import { platformApi, applyPlatformDefaults } from './platform'
import { dataApi, applyDataDefaults, cmdArg, cmdArgs } from './data'
import { agentApi, applyAgentDefaults } from './agent'

export const api = {
  // platform
  preview: platformApi.preview,
  rateLimits: platformApi.rateLimits,
  auth: platformApi.auth,
  users: platformApi.users,
  oauth2: platformApi.oauth2,
  endUsers: platformApi.endUsers,
  projects: platformApi.projects,
  metrics: platformApi.metrics,
  // data
  databases: dataApi.databases,
  dataSources: dataApi.dataSources,
  sql: dataApi.sql,
  db: dataApi.db,
  s3: dataApi.s3,
  // platform
  backups: platformApi.backups,
  logs: platformApi.logs,
  quota: platformApi.quota,
  llmSettings: platformApi.llmSettings,
  llmTraces: platformApi.llmTraces,
  // agent
  agents: agentApi.agents,
  agentThreads: agentApi.agentThreads,
  agentTags: agentApi.agentTags,
  agentTurns: agentApi.agentTurns,
  agentApprovals: agentApi.agentApprovals,
  mcpServers: agentApi.mcpServers,
  // platform
  storage: platformApi.storage,
  triggers: platformApi.triggers,
  gofunctions: platformApi.gofunctions,
  sandboxes: platformApi.sandboxes,
  cronjobs: platformApi.cronjobs,
  apiKeys: platformApi.apiKeys,
  // data
  kv: dataApi.kv,
}

export { cmdArg, cmdArgs }
export type { KvExecBody }

export function applyApiDefaults() {
  applyPlatformDefaults()
  applyDataDefaults()
  applyAgentDefaults()
}

export function resetApiMocks() {
  for (const ns of Object.values(api)) {
    for (const fn of Object.values(ns)) {
      if (typeof fn === 'function' && 'mockReset' in fn) {
        ;(fn as ReturnType<typeof vi.fn>).mockReset()
      } else if (fn && typeof fn === 'object') {
        for (const nested of Object.values(fn)) {
          if (typeof nested === 'function' && 'mockReset' in nested) (nested as ReturnType<typeof vi.fn>).mockReset()
        }
      }
    }
  }
  applyApiDefaults()
}

applyApiDefaults()
