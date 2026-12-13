// api-mock/platform.ts — 平台域 mock，命名空间与 http-api/platform.ts 对应。从 api-mock.ts 拆出（T-01）。
import { vi } from 'vitest'
import type { RateLimitRuleInput } from '@/services/types'

export const platformApi = {
  preview: {
    document: vi.fn(),
    request: vi.fn()
  },
  rateLimits: {
    get: vi.fn(),
    put: vi.fn(),
    remove: vi.fn()
  },
  auth: {
    login: vi.fn(),
    logout: vi.fn(),
    me: vi.fn(),
    changePassword: vi.fn(),
    initialPassword: vi.fn()
  },
  users: {
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    update: vi.fn(),
    remove: vi.fn()
  },
  oauth2: {
    list: vi.fn(),
    updateProvider: vi.fn(),
    updateSettings: vi.fn()
  },
  endUsers: {
    list: vi.fn(),
    unlinkIdentity: vi.fn()
  },
  projects: {
    list: vi.fn(),
    create: vi.fn()
  },
  metrics: {
    summary: vi.fn(),
    trend: vi.fn()
  },
  backups: {
    list: vi.fn(),
    create: vi.fn(),
    remove: vi.fn(),
    restore: vi.fn(),
    download: vi.fn()
  },
  logs: {
    list: vi.fn(),
    stats: vi.fn(),
    export: vi.fn(),
    getRetention: vi.fn(),
    putRetention: vi.fn()
  },
  quota: {
    status: vi.fn()
  },
  /** llm.chat / llm.stream 与 agentSchedules 已删除（零生产引用）。 */
  llmSettings: {
    get: vi.fn(),
    put: vi.fn()
  },
  llmTraces: {
    list: vi.fn(),
    groups: vi.fn(),
    detail: vi.fn()
  },
  storage: {
    get: vi.fn(),
    put: vi.fn()
  },
  triggers: {
    list: vi.fn(),
    create: vi.fn(),
    patch: vi.fn(),
    remove: vi.fn(),
    invoke: vi.fn()
  },
  gofunctions: {
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    saveVersion: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    listVersions: vi.fn(),
    activate: vi.fn(),
    test: vi.fn()
  },
  sandboxes: {
    capabilities: vi.fn(), list: vi.fn(), create: vi.fn(), get: vi.fn(),
    remove: vi.fn(), connect: vi.fn(), pause: vi.fn(),
    terminalTicket: vi.fn(), terminalWebSocketUrl: vi.fn(),
    files: { list: vi.fn(), read: vi.fn(), write: vi.fn(), remove: vi.fn() }
  },
  cronjobs: {
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    runs: vi.fn(),
    trigger: vi.fn()
  },
  apiKeys: {
    list: vi.fn(),
    create: vi.fn(),
    revoke: vi.fn()
  },
}

/** 平台域默认值（与拆分前逐字一致）。 */
export function applyPlatformDefaults() {
  platformApi.auth.login.mockResolvedValue({
    tokenType: 'Bearer',
    accessToken: 'at',
    expiresIn: 7200,
    refreshToken: 'rt',
    user: {
      id: 'u1',
      username: 'simplebase2026',
      role: 'superadminl1',
      displayName: 'Super',
      email: '',
      status: 'active',
      mustChangePassword: false
    }
  })
  platformApi.auth.logout.mockResolvedValue(undefined)
  platformApi.auth.me.mockResolvedValue({
    id: 'u1',
    username: 'simplebase2026',
    role: 'superadminl1',
    displayName: 'Super',
    email: '',
    status: 'active',
    mustChangePassword: false,
    projects: []
  })
  platformApi.auth.changePassword.mockResolvedValue(undefined)
  platformApi.auth.initialPassword.mockResolvedValue({
    tokenType: 'Bearer',
    accessToken: 'at',
    expiresIn: 7200,
    refreshToken: 'rt',
    user: {
      id: 'u1',
      username: 'simplebase2026',
      role: 'superadminl1',
      displayName: 'Super',
      email: '',
      status: 'active',
      mustChangePassword: false
    }
  })
  platformApi.users.list.mockResolvedValue({ users: [], nextCursor: '', total: 0 })
  platformApi.users.create.mockResolvedValue({
    id: 'u-new',
    username: 'alice',
    role: 'user',
    displayName: '',
    email: '',
    status: 'active',
    mustChangePassword: false,
    projectCount: 0
  })
  platformApi.users.update.mockResolvedValue({
    id: 'u1',
    username: 'simplebase2026',
    role: 'superadminl1',
    displayName: '',
    email: '',
    status: 'active',
    mustChangePassword: false,
    projectCount: 0
  })
  platformApi.oauth2.list.mockResolvedValue({ providers: [], callbackUrl: '', returnOrigins: [], autoSignup: true })
  platformApi.oauth2.updateProvider.mockResolvedValue({ name: 'google', displayName: 'Google', enabled: true, configured: true, clientId: 'client', secretConfigured: true })
  platformApi.oauth2.updateSettings.mockResolvedValue({ returnOrigins: [], autoSignup: true })
  platformApi.endUsers.list.mockResolvedValue({ items: [], page: 1, pageSize: 20, total: 0 })
  platformApi.endUsers.unlinkIdentity.mockResolvedValue(undefined)
  platformApi.projects.list.mockResolvedValue([])
  platformApi.projects.create.mockResolvedValue({ id: 'p-new', name: 'New', createdAt: 't' })
  platformApi.metrics.summary.mockResolvedValue({
    totalRequests: 10,
    errorRate: 0.015,
    avgLatencyMs: 12.6,
    activeDatabases: 1,
    latencyP50Ms: 8.4,
    latencyP90Ms: 45,
    latencyP99Ms: 320,
    latencySampleCount: 10,
    latencyOverflowMs: 30000
  })
  platformApi.metrics.trend.mockResolvedValue([
    { date: '01-01', requests: 10, errors: 1 },
    { date: '01-02', requests: 0, errors: 0 }
  ])
  platformApi.backups.list.mockResolvedValue([])
  platformApi.backups.create.mockResolvedValue({ id: 'b1', projectId: 'p', sizeBytes: 1, sha256: 'x', engine: 'duckdb', formatVersion: 1, status: 'ready', createdAt: '2026-01-01T00:00:00Z' })
  platformApi.backups.remove.mockResolvedValue(undefined)
  platformApi.backups.restore.mockResolvedValue(undefined)
  platformApi.backups.download.mockResolvedValue(new Blob(['x']))
  platformApi.logs.list.mockResolvedValue([])
  platformApi.logs.stats.mockResolvedValue([])
  platformApi.logs.export.mockResolvedValue(new Blob(['id\n']))
  platformApi.logs.getRetention.mockResolvedValue({ scope: 'project', keepDays: 14, updatedAt: '2024-01-01T00:00:00Z' })
  platformApi.logs.putRetention.mockResolvedValue(undefined)
  platformApi.quota.status.mockResolvedValue({ llmAllowed: true, databaseAllowed: true })
  platformApi.llmSettings.get.mockResolvedValue({
    defaultProvider: 'openai',
    defaultModel: 'gpt-4o-mini',
    baseUrl: '',
    apiKeyMasked: '',
    hasApiKey: false,
    temperature: 0.7,
    maxTokens: 1024
  })
  platformApi.llmSettings.put.mockResolvedValue({
    defaultProvider: 'openai',
    defaultModel: 'gpt-4o-mini',
    baseUrl: '',
    apiKeyMasked: '',
    hasApiKey: false,
    temperature: 0.7,
    maxTokens: 1024
  })
  platformApi.storage.get.mockResolvedValue({
    database: 'local',
    files: 'local',
    data_dir: '/tmp/simplebase-data',
    cache_dir: '/tmp/simplebase-cache',
    bucket: '',
    prefix: '',
    source: { database: 'yaml', files: 'yaml', data_dir: 'default' },
    config_path: 'config.yaml',
    writable_config: true,
    data_present: { local: false }
  })
  platformApi.storage.put.mockResolvedValue({
    settings: {},
    restart_required: true,
    reset_required: true,
    commands: ['./build.sh reset', './build.sh dev']
  })
  platformApi.gofunctions.list.mockResolvedValue([])
  platformApi.gofunctions.create.mockResolvedValue({
    id: 'gf-1',
    name: 'hello',
    file: 'hello.go',
    exports: ['Hello'],
    createdAt: 't',
    updatedAt: 't'
  })
  platformApi.gofunctions.get.mockResolvedValue({
    id: 'gf-1',
    name: 'hello',
    file: 'hello.go',
    source: 'package main\nfunc Hello() string { return "hi" }\n',
    exports: ['Hello'],
    createdAt: 't',
    updatedAt: 't'
  })
  platformApi.gofunctions.saveVersion.mockResolvedValue({
    id: 'gf-1',
    name: 'hello',
    file: 'hello.go',
    activeVersion: 2,
    latestVersion: 2,
    published: true,
    exports: ['Hello'],
    createdAt: 't',
    updatedAt: 't'
  })
  platformApi.gofunctions.listVersions.mockResolvedValue({
    activeVersion: 1,
    versions: [{ version: 1, exports: ['Hello'], note: '', createdAt: 't', active: true }]
  })
  platformApi.gofunctions.activate.mockResolvedValue({ activeVersion: 1 })
  platformApi.gofunctions.test.mockResolvedValue({
    ok: true,
    statusCode: 200,
    durationMs: 5,
    version: 1,
    activeVersion: 1,
    functionName: 'Hello',
    data: {},
    error: ''
  })
  platformApi.gofunctions.remove.mockResolvedValue(undefined)
  platformApi.sandboxes.capabilities.mockResolvedValue({ available: false, backend: 'local', images: [], defaultImage: '',
    cpus: 1, memoryMiB: 512, timeoutDefaultS: 300, timeoutMaxS: 3600, maxFileBytes: 1048576, maxOutputBytes: 65536,
    maxPerProject: 5, terminal: false })
  platformApi.sandboxes.list.mockResolvedValue([])
  platformApi.sandboxes.create.mockResolvedValue({ id: 'sbx-1', name: 'test', state: 'running', status: 'running', source: 'api' })
  platformApi.sandboxes.connect.mockResolvedValue({ id: 'sbx-1', name: 'test', state: 'running', status: 'running', source: 'api' })
  platformApi.sandboxes.pause.mockResolvedValue(undefined)
  platformApi.sandboxes.remove.mockResolvedValue(undefined)
  platformApi.sandboxes.terminalTicket.mockResolvedValue({ ticket: 'tk', expiresIn: 30 })
  platformApi.sandboxes.terminalWebSocketUrl.mockImplementation((id: string, ticket: string) => `ws://localhost/e2b/ext/sandboxes/${id}/terminal?ticket=${ticket}`)
  platformApi.sandboxes.files.list.mockResolvedValue([])
  platformApi.sandboxes.files.read.mockResolvedValue(new Blob([]))
  platformApi.sandboxes.files.write.mockResolvedValue(undefined)
  platformApi.sandboxes.files.remove.mockResolvedValue(undefined)
  platformApi.cronjobs.list.mockResolvedValue([])
  platformApi.cronjobs.create.mockResolvedValue({
    id: 'cj-1',
    name: 'nightly',
    description: '',
    scheduleKind: 'cron',
    cronExpr: '0 2 * * *',
    funcFile: 'hello',
    funcExport: 'Hello',
    inputJson: '{}',
    enabled: true,
    lastStatus: '',
    lastError: '',
    runCount: 0,
    targetMissing: false,
    createdAt: 't',
    updatedAt: 't',
    nextRunAt: '2024-01-02T00:00:00Z'
  })
  platformApi.cronjobs.update.mockResolvedValue({
    id: 'cj-1',
    name: 'nightly',
    description: '',
    scheduleKind: 'cron',
    cronExpr: '0 2 * * *',
    funcFile: 'hello',
    funcExport: 'Hello',
    inputJson: '{}',
    enabled: false,
    lastStatus: '',
    lastError: '',
    runCount: 0,
    targetMissing: false,
    createdAt: 't',
    updatedAt: 't'
  })
  platformApi.cronjobs.remove.mockResolvedValue(undefined)
  platformApi.cronjobs.runs.mockResolvedValue([])
  platformApi.cronjobs.trigger.mockResolvedValue(undefined)
  platformApi.apiKeys.list.mockResolvedValue([])
  platformApi.apiKeys.create.mockResolvedValue({ id: 'k1', secret: 'sb_live_mock_secret', permissions: [] })
  platformApi.apiKeys.revoke.mockResolvedValue(undefined)
  platformApi.rateLimits.get.mockResolvedValue({
    enabled: true,
    defaults: { perSecond: 60, perMinute: 300 },
    max: { perSecond: 100000, perMinute: 6000000 },
    rules: [],
    canManage: true
  })
  platformApi.rateLimits.put.mockImplementation(async (_projectId: string, rule: RateLimitRuleInput) => ({
    ...rule,
    updatedAt: new Date().toISOString()
  }))
  platformApi.rateLimits.remove.mockResolvedValue(undefined)
}
