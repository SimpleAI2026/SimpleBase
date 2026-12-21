// 文件说明：http-api/platform.ts — `httpApi` 的平台与资源（认证、用户、云函数、沙盒、定时任务、项目、API Key、指标、备份、日志、配额、LLM 设置与 trace、存储设置）部分；只在这里出现对应的 URL 与 wire → UI 转换。
// 与 http-api.ts、其余域文件共同组成 `Api` 的唯一实现，不要在页面里直接 import 本文件。
import { http, baseURL, setTokens, clearTokens } from '@/services/http'
import type {
  APIPreviewResult,
  OpenAPIDocument,
  OAuthProviderUpdateInput,
  OAuthSettingsUpdateInput,
  ApiKeyItem,
  CreateUserRequest,
  SandboxCapabilities,
  SandboxItem,
  StorageSettings,
  StorageUpdateResult,
  UpdateUserRequest,
  UserListResult
} from '@/services/types'
import {
  cronJobBody,
  E2B_BASE,
  ENVD_BASE,
  e2bHeaders,
  envdRpc,
  llmTraceGroupParams,
  logQueryParams,
  num,
  rateLimitRule,
  rateLimitSettings,
  SB_META_NAME,
  sandboxPath,
  toApiKeyItem,
  toAuthUser,
  toBackupItem,
  toCronJobItem,
  toCronJobRunItem,
  toFunctionTrigger,
  toGoFunctionItem,
  toGoFuncVersion,
  toLlmSettings,
  toLLMTrace,
  toLLMTraceGroupListResult,
  toLogEvent,
  toLogRetention,
  toMetricsSummary,
  toOAuthProviderConfig,
  toOAuthProviderItem,
  toEndUserList,
  toProjectItem,
  toSandboxFileEntry,
  toSandboxItem,
  toTokenPair,
  toTrendPoints,
  toTriggerWire,
  toUserItem
} from '@/services/converters/platform'
import { collectionWire } from '@/services/converters/data'
import { cronJobsPath, gofunctionsPath, projectPath } from '@/services/paths'
import {
  bool,
  listOf,
  num as numOf,
  objectOf,
  optStr,
  orElse,
  pick,
  str,
  strOr,
  type WireRecord
} from '@/services/wire'
import { del, done, get, getEnvelope, patch, post, put, unwrap } from '@/services/http-api/request'
import type { Api } from '@/services/types'


export const platformApi = {
  preview: {
    document: () => get<OpenAPIDocument>('/v1/openapi.json'),
    request: (method, path, body) =>
      http.request({ method, url: path, data: body, validateStatus: () => true }).then((r): APIPreviewResult => ({
        status: r.status,
        body: typeof r.data === 'string' ? r.data : JSON.stringify(r.data ?? null, null, 2)
      }))
  },
  rateLimits: {
    get: (projectId) =>
      get(projectPath(projectId, 'rate-limits')).then((d) => rateLimitSettings(d ?? {})),
    put: (projectId, rule) =>
      put(projectPath(projectId, 'rate-limits'), {
        method: rule.method,
        path: rule.path,
        per_second: rule.perSecond,
        per_minute: rule.perMinute
      }).then((d) => rateLimitRule(d ?? {})),
    remove: (projectId, method, path) =>
      done(del(projectPath(projectId, 'rate-limits'), { params: { method, path } }))
  },

  auth: {
    login: (req) =>
      post('/v1/auth/login', { username: req.username, password: req.password }).then((d) => {
        const pair = toTokenPair(d ?? {})
        if (pair.accessToken) setTokens(pair.accessToken, pair.refreshToken)
        return pair
      }),
    logout: (refreshToken) =>
      post('/v1/auth/logout', { refresh_token: refreshToken || undefined }).then(() => {
        clearTokens()
      }),
    me: () =>
      get('/v1/auth/me').then((d) => {
        const data = objectOf(d) ?? {}
        const projects = listOf<WireRecord>(data.projects).map((p) => ({
          id: pick<string>(p, 'id'),
          name: orElse(p, 'name', ''),
          owner: bool(p, 'owner')
        }))
        return { ...toAuthUser(data), projects }
      }),
    changePassword: (oldPassword, newPassword) =>
      done(put('/v1/auth/password', { old_password: oldPassword, new_password: newPassword })),
    initialPassword: (req) =>
      post('/v1/auth/password/initial', {
        username: req.username,
        old_password: req.oldPassword,
        new_password: req.newPassword
      }).then((d) => {
        // 端点直接返回正式 TokenPair，与 login 同样落盘。
        const pair = toTokenPair(d ?? {})
        if (pair.accessToken) setTokens(pair.accessToken, pair.refreshToken)
        return pair
      })
  },

  users: {
    list: (limit, cursor, filters) =>
      get('/v1/users', {
        params: {
          limit: limit || 20,
          cursor: cursor || undefined,
          q: filters?.keyword || undefined,
          role: filters?.role || undefined,
          status: filters?.status || undefined
        }
      }).then((d): UserListResult => ({
        users: listOf(d?.users, (u: WireRecord) => toUserItem(u)),
        nextCursor: orElse<string>(d, 'next_cursor', ''),
        total: numOf(d, 'total')
      })),
    create: (req: CreateUserRequest) =>
      post('/v1/users', {
        username: req.username,
        password: req.password,
        role: req.role,
        display_name: req.displayName || '',
        email: req.email || ''
      }).then((d) => toUserItem({ ...(d ?? {}), project_count: 0 })),
    update: (id, req: UpdateUserRequest) =>
      patch('/v1/users/' + encodeURIComponent(id), {
        role: req.role,
        display_name: req.displayName,
        email: req.email,
        status: req.status,
        password: req.password,
        must_change_password: req.mustChangePassword
      }).then((d) => toUserItem(d ?? {}))
  },

  oauth2: {
    list: (projectId) => get(projectPath(projectId, 'end-users', 'oauth2', 'providers'))
      .then((d) => toOAuthProviderConfig(d ?? {})),
    updateProvider: (projectId, provider, input: OAuthProviderUpdateInput) => put(projectPath(projectId, 'end-users', 'oauth2', 'providers', provider), {
      enabled: input.enabled,
      client_id: input.clientId,
      client_secret: input.clientSecret || undefined
    }).then((d) => toOAuthProviderItem(d ?? {})),
    updateSettings: (projectId, input: OAuthSettingsUpdateInput) => put(projectPath(projectId, 'end-users', 'oauth2', 'settings'), {
      return_origins: input.returnOrigins,
      auto_signup: input.autoSignup
    }).then((d) => ({ returnOrigins: listOf(d?.return_origins, String), autoSignup: bool(d, 'auto_signup') }))
  },
  endUsers: {
    list: (projectId, page, pageSize) => get(projectPath(projectId, 'end-users'), { params: { page, page_size: pageSize } })
      .then((d) => toEndUserList(d ?? {})),
    unlinkIdentity: (projectId, endUserId, provider) => done(del(projectPath(projectId, 'end-users', endUserId, 'oauth2', 'identities', provider)))
  },

  triggers: {
    list: (projectId) => get(projectPath(projectId, 'function-triggers'))
      .then((d) => listOf(d?.items, (t: WireRecord) => toFunctionTrigger(t))),
    create: (projectId, input) => post(projectPath(projectId, 'function-triggers'), toTriggerWire(input))
      .then((d) => toFunctionTrigger(d)),
    patch: (projectId, id, input) => patch(projectPath(projectId, 'function-triggers', id), toTriggerWire(input))
      .then((d) => toFunctionTrigger(d)),
    remove: (projectId, id) => done(del(projectPath(projectId, 'function-triggers', id))),
    invoke: (projectId, id, body) => done(post(projectPath(projectId, 'function-triggers', id, 'invoke'), body))
  },

  gofunctions: {
    list: (projectId) =>
      get(gofunctionsPath(projectId)).then((d) => listOf(d?.functions, (f: WireRecord) => toGoFunctionItem(f))),
    create: (projectId, body) =>
      post(gofunctionsPath(projectId), {
        name: body.name,
        source: body.source,
        description: body.description,
        note: body.note,
        activate: body.activate
      }).then((d) => toGoFunctionItem(d ?? {})),
    get: (projectId, name) =>
      get(gofunctionsPath(projectId, name)).then((d) => toGoFunctionItem(d ?? {})),
    saveVersion: (projectId, name, body) =>
      post(gofunctionsPath(projectId, name, undefined, 'versions'), {
        source: body.source,
        note: body.note,
        activate: body.activate
      }).then((d) => toGoFunctionItem(d ?? {})),
    remove: (projectId, name) =>
      done(del(gofunctionsPath(projectId, name))),
    listVersions: (projectId, name) =>
      get(gofunctionsPath(projectId, name, undefined, 'versions')).then((d) => ({
        activeVersion: numOf(d, 'active_version'),
        versions: listOf(d?.versions, (v: WireRecord) => toGoFuncVersion(v))
      })),
    activate: (projectId, name, version) =>
      post(gofunctionsPath(projectId, name, version, 'activate'))
        .then((d) => ({ activeVersion: numOf(d, 'active_version', version) })),
    test: (projectId, name, version, functionName, body) =>
      post(gofunctionsPath(projectId, name, version, 'test'), {
        function_name: functionName,
        body
      }).then((d) => ({
        ok: bool(d, 'ok'),
        statusCode: numOf(d, 'status_code'),
        durationMs: numOf(d, 'duration_ms'),
        version: numOf(d, 'version', version),
        activeVersion: numOf(d, 'active_version'),
        functionName: str(d, 'function_name', functionName),
        data: pick(d, 'data'),
        error: orElse<string>(d, 'error', '')
      }))
  },

  sandboxes: {
    capabilities: (projectId) => get(E2B_BASE + '/ext/capabilities', { headers: e2bHeaders(projectId) }).then((data) => {
      const raw = objectOf(data) ?? {}
      const ssh = objectOf(raw.ssh)
      return {
        available: bool(raw, 'available'),
        backend: str(raw, 'backend'),
        reason: optStr(raw, 'reason'),
        images: listOf(raw.images, String),
        defaultImage: str(raw, 'default_image'),
        defaultTemplate: optStr(raw, 'default_template'),
        cpus: num(raw.cpus),
        memoryMiB: num(raw.memory_mib),
        timeoutDefaultS: num(raw.timeout_default_s),
        timeoutMaxS: num(raw.timeout_max_s),
        maxFileBytes: num(raw.max_file_bytes),
        maxOutputBytes: num(raw.max_output_bytes),
        maxPerProject: num(raw.max_per_project),
        terminal: bool(raw, 'terminal'),
        ssh: ssh
          ? {
              enabled: bool(ssh, 'enabled'),
              listen: optStr(ssh, 'listen'),
              hostKeyFingerprint: optStr(ssh, 'host_key_fingerprint')
            }
          : undefined,
        envdVersion: optStr(raw, 'envd_version')
      } satisfies SandboxCapabilities
    }),
    // GET /e2b/v2/sandboxes：X-Next-Token 分页，单页上限 100；项目上限同为 100，这里取完全部页。
    list: async (projectId, state, metadataFilter) => {
      const out: SandboxItem[] = []
      let nextToken: string | undefined
      const metadata = metadataFilter
        ? Object.entries(metadataFilter).map(([k, v]) => encodeURIComponent(k) + '=' + encodeURIComponent(v)).join('&')
        : undefined
      for (let page = 0; page < 20; page++) {
        const r = await getEnvelope(E2B_BASE + '/v2/sandboxes', {
          headers: e2bHeaders(projectId),
          params: { state, metadata, limit: 100, nextToken }
        })
        const rows = listOf<Record<string, unknown>>(r.data)
        out.push(...rows.map((raw) => toSandboxItem(raw)))
        const next = r.headers?.['x-next-token']
        nextToken = next ? String(next) : undefined
        if (!nextToken) break
      }
      return out
    },
    get: (projectId, id) => get(sandboxPath(id), { headers: e2bHeaders(projectId) }).then((d) => toSandboxItem(d ?? {})),
    create: (projectId, body) => {
      const metadata: Record<string, string> = { ...(body.metadata || {}) }
      if (body.name) metadata[SB_META_NAME] = body.name
      return post(E2B_BASE + '/sandboxes', {
        templateID: body.templateId || '',
        timeout: body.timeoutS,
        metadata
      }, { headers: e2bHeaders(projectId), timeout: 90000 }).then((d) => toSandboxItem(d ?? {}))
    },
    remove: (projectId, id) => done(del(sandboxPath(id), { headers: e2bHeaders(projectId) })),
    connect: (projectId, id, timeoutS) => post(sandboxPath(id, '/connect'), { timeout: timeoutS ?? 300 }, {
      headers: e2bHeaders(projectId), timeout: 90000
    }).then((d) => toSandboxItem(d ?? {})),
    pause: (projectId, id) => done(post(sandboxPath(id, '/pause'), undefined, { headers: e2bHeaders(projectId) })),
    terminalTicket: (projectId, id) => post(E2B_BASE + '/ext/sandboxes/' + encodeURIComponent(id) + '/terminal-tickets', undefined, {
      headers: e2bHeaders(projectId)
    }).then((d) => ({ ticket: str(d, 'ticket'), expiresIn: num(d?.expires_in) })),
    // 浏览器 WebSocket 不能带 Authorization，凭一次性票据升级；协议随页面（https→wss）。
    terminalWebSocketUrl: (id, ticket) => {
      const base = new URL(baseURL || window.location.origin, window.location.origin)
      base.protocol = base.protocol === 'https:' ? 'wss:' : 'ws:'
      base.pathname = E2B_BASE + '/ext/sandboxes/' + encodeURIComponent(id) + '/terminal'
      base.search = '?ticket=' + encodeURIComponent(ticket)
      return base.toString()
    },
    files: {
      // envd filesystem.Filesystem/ListDir（Connect-JSON）
      list: (projectId, id, path, depth) => unwrap<WireRecord>(envdRpc(projectId, id, '/filesystem.Filesystem/ListDir', { path, depth: depth ?? 1 }))
        .then((d) => listOf(d?.entries, (raw: WireRecord) => toSandboxFileEntry(raw))),
      // envd GET /files?path=
      read: (projectId, id, path) => get<Blob>(ENVD_BASE + '/files', {
        headers: { ...e2bHeaders(projectId), 'E2b-Sandbox-Id': id },
        params: { path }, responseType: 'blob'
      }),
      // envd POST /files?path=（application/octet-stream，自动建父目录、覆盖已有文件）
      write: (projectId, id, path, content) => done(post(ENVD_BASE + '/files',
        typeof content === 'string' ? new Blob([content], { type: 'application/octet-stream' }) : content,
        {
          headers: { ...e2bHeaders(projectId), 'E2b-Sandbox-Id': id, 'Content-Type': 'application/octet-stream' },
          params: { path }
        }
      )),
      remove: (projectId, id, path) => done(unwrap(envdRpc(projectId, id, '/filesystem.Filesystem/Remove', { path })))
    }
  },

  cronjobs: {
    list: (projectId) =>
      get(cronJobsPath(projectId)).then((d) => listOf(d?.jobs, (raw: WireRecord) => toCronJobItem(raw))),
    create: (projectId, body) =>
      post(cronJobsPath(projectId), cronJobBody(body)).then((d) => toCronJobItem(d)),
    update: (projectId, jobId, body) =>
      patch(cronJobsPath(projectId, jobId), cronJobBody(body)).then((d) => toCronJobItem(d)),
    remove: (projectId, jobId) =>
      done(del(cronJobsPath(projectId, jobId))),
    runs: (projectId, jobId, limit) =>
      get(cronJobsPath(projectId, jobId, 'runs'), { params: limit ? { limit } : undefined })
        .then((d) => listOf(d?.runs, (raw: WireRecord) => toCronJobRunItem(raw))),
    trigger: (projectId, jobId) =>
      done(post(cronJobsPath(projectId, jobId, 'trigger')))
  },

  projects: {
    list: () =>
      get('/v1/projects').then((d) => listOf(d?.projects, (raw: WireRecord) => toProjectItem(raw))),
    create: (req) =>
      post('/v1/projects', {
        name: req.name,
        id: req.id || undefined,
        engine: req.engine || undefined,
        owner_user_id: req.ownerUserId || undefined
      }).then((d) => toProjectItem(d ?? {}))
  },

  apiKeys: {
    list: (projectId) =>
      get(projectPath(projectId, 'api-keys'))
        .then((d) => listOf(d?.keys, (raw: WireRecord) => toApiKeyItem(raw))),
    create: (projectId, permissions, scope) =>
      post(projectPath(projectId, 'api-keys'), {
        permissions: permissions && permissions.length ? permissions : undefined,
        scope: scope ? {
          resources: scope.resources,
          actions: scope.actions,
          hidden_fields: scope.hiddenFields,
          readonly_fields: scope.readonlyFields,
          expires_at: scope.expiresAt
        } : undefined
      }).then((d) => {
        const item = toApiKeyItem(d ?? {}) as ApiKeyItem & { secret: string }
        return { ...item, secret: strOr(d, 'secret') }
      }),
    revoke: (projectId, keyId) =>
      done(del(projectPath(projectId, 'api-keys', keyId)))
  },

  metrics: {
    summary: (projectId) =>
      get(projectPath(projectId, 'metrics', 'summary'))
        .then((d) => toMetricsSummary(d)),
    trend: (projectId) =>
      get(projectPath(projectId, 'metrics', 'trend'))
        .then((d) => toTrendPoints(d))
  },

  backups: {
    list: (projectId) =>
      get(projectPath(projectId, 'backups'))
        .then((d) => listOf(d?.items, (raw: WireRecord) => toBackupItem(raw))),
    create: (projectId) =>
      post(projectPath(projectId, 'backups'), {}).then((d) => toBackupItem(d)),
    remove: (projectId, id) =>
      done(del(projectPath(projectId, 'backups', id))),
    restore: (projectId, id) =>
      done(post(projectPath(projectId, 'backups', id, 'restore'), {})),
    download: (projectId, id) =>
      get<Blob>(projectPath(projectId, 'backups', id, 'download'), { responseType: 'blob' })
  },

  logs: {
    list: (projectId, q) =>
      get<unknown>(projectPath(projectId, 'logs'), {
        params: logQueryParams(q)
      }).then((d) => {
        const raw = objectOf(d)
        const events = raw && Array.isArray(raw.events) ? raw.events : d
        return listOf(events, (row: WireRecord) => toLogEvent(row))
      }),
    stats: (projectId, q, groupBy = 'hour') =>
      get<unknown>(projectPath(projectId, 'logs', 'stats'), { params: { ...logQueryParams(q), group_by: groupBy } })
        .then((d) => {
          const raw = objectOf(d)
          if (!raw || !Array.isArray(raw.items)) return []
          return raw.items.map((item: unknown) => {
            const stat = collectionWire(item)
            return { key: str(stat, 'key'), count: numOf(stat, 'count'), errors: numOf(stat, 'errors') }
          })
        }),
    export: (projectId, q) =>
      get<Blob>(projectPath(projectId, 'logs', 'export'), { params: logQueryParams(q), responseType: 'blob' }),
    getRetention: (projectId) =>
      get(projectPath(projectId, 'logs', 'retention'))
        .then((d) => toLogRetention(d)),
    putRetention: (projectId, keepDays) =>
      done(put(projectPath(projectId, 'logs', 'retention'), { keep_days: keepDays }))
  },

  quota: {
    status: (projectId) =>
      get(projectPath(projectId, 'quota'))
        .then((d) => ({
          llmAllowed: bool(d, 'llm_allowed'),
          databaseAllowed: bool(d, 'database_allowed')
        }))
  },

  llmSettings: {
    get: (projectId) =>
      get(projectPath(projectId, 'llm', 'settings'))
        .then((d) => toLlmSettings(d)),
    put: (projectId, settings, apiKey) =>
      put(projectPath(projectId, 'llm', 'settings'), {
        default_provider: settings.defaultProvider || '',
        default_model: settings.defaultModel || '',
        api_key: apiKey || '',
        base_url: settings.baseUrl || '',
        temperature: settings.temperature,
        max_tokens: settings.maxTokens
      }).then((d) => toLlmSettings(d))
  },

  llmTraces: {
    groups: (projectId, q) =>
      get(projectPath(projectId, 'llm', 'trace-groups'), {
        params: llmTraceGroupParams(q)
      }).then((d) => toLLMTraceGroupListResult(d)),
    detail: (projectId, traceId) =>
      get(projectPath(projectId, 'llm', 'trace-groups', traceId))
        .then((d) => listOf<WireRecord>(d?.spans).map((row) => toLLMTrace(row)))
  },

  storage: {
    get: () => get<StorageSettings>('/v1/system/storage'),
    put: (body) => put<StorageUpdateResult>('/v1/system/storage', body)
  },
} satisfies Partial<Api>
