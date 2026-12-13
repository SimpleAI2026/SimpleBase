import { createServer } from 'node:http'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { realpathSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { createClient } from '../../../packages/js-sdk/dist/index.js'

const { SIMPLEBASE_URL: url, SIMPLEBASE_API_KEY: apiKey, SIMPLEBASE_PROJECT_ID: projectId, SIMPLEBASE_DATABASE_ID: databaseId } = process.env
if (![url, apiKey, projectId, databaseId].every(Boolean)) throw new Error('Source examples/wechat/.env first')

const sb = createClient({ url, apiKey, projectId, databaseId })
const sql = sb.database(databaseId).sql
const events = sb.database(databaseId).collection('wechat_events')
const apiBase = `/v1/projects/${projectId}`

// 本地模式固定使用演示用户，不做登录。
const USER_ID = 'u-me'
const USER_NAME = '我'

const rows = result => result.rows.map(row => Object.fromEntries(result.columns.map((column, index) => [column, row[index]])))
const kv = (...argvs) => sb.raw.request('POST', `${apiBase}/kv`, { body: { type: 'cmd', argvs: argvs.map(String) } })
const callFunction = (name, exportName, input) => sb.raw.request('POST', `/go/${projectId}/${name}/${exportName}`, { body: input })
const reply = (res, status, value) => {
  res.writeHead(status, { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' })
  res.end(JSON.stringify(value))
}

async function input(req) {
  let body = ''
  for await (const chunk of req) {
    body += chunk
    if (body.length > 65536) throw new Error('Request too large')
  }
  return JSON.parse(body || '{}')
}

class BadRequest extends Error {}

function bad(message) { throw new BadRequest(message) }
function parseId(value, field) {
  if (typeof value !== 'string' || !/^[A-Za-z0-9_-]{1,64}$/.test(value)) bad(`Invalid ${field}`)
  return value
}

// ── 用户与通讯录 ──────────────────────────────────────────

async function attachAvatars(items) {
  for (const item of items) {
    if (!item.avatar_key) continue
    const presigned = await sb.raw
      .request('GET', `${apiBase}/s3/presign?key=${encodeURIComponent(item.avatar_key)}`)
      .catch(() => null)
    item.avatar_url = presigned?.url || null
  }
  return items
}

async function contacts() {
  const users = rows(await sql.query('SELECT id, name, avatar_key, status, last_seen_at FROM users WHERE id <> ? ORDER BY name', [USER_ID], { maxRows: 100 }))
  await attachAvatars(users)
  const requests = rows(await sql.query("SELECT id, from_user, status, created_at FROM friend_requests WHERE to_user = ? AND status = 'pending' ORDER BY created_at DESC", [USER_ID], { maxRows: 20 }))
  return { users, requests }
}

// ── 会话 ─────────────────────────────────────────────────

// 未读数：会话里不是我发的、且晚于我最后已读消息的消息数。
async function conversationList() {
  const list = rows(await sql.query(
    `SELECT c.id, c.kind, c.title, c.avatar_key, m.muted, m.last_read_message_id,
            (SELECT COUNT(*) FROM messages ms WHERE ms.conversation_id = c.id AND ms.sender_id <> ? AND ms.revoked = FALSE
              AND (? = '' OR ms.created_at > (SELECT created_at FROM messages WHERE id = ?))) AS unread,
            (SELECT ms.content FROM messages ms WHERE ms.conversation_id = c.id ORDER BY ms.created_at DESC LIMIT 1) AS last_message,
            (SELECT ms.created_at FROM messages ms WHERE ms.conversation_id = c.id ORDER BY ms.created_at DESC LIMIT 1) AS last_active_at
     FROM conversations c JOIN conversation_members m ON m.conversation_id = c.id
     WHERE m.user_id = ? ORDER BY last_active_at DESC NULLS LAST`,
    [USER_ID, '', '', USER_ID], { maxRows: 100 }
  ))
  await attachAvatars(list)
  const ranked = await callFunction('digest', 'Rank', {
    items: list.map(item => ({ id: item.id, unread: Number(item.unread), last_active_at: item.last_active_at || '1970-01-01T00:00:00Z' })),
    limit: list.length
  }).catch(() => ({ items: [] }))
  const byId = new Map(list.map(item => [item.id, item]))
  const order = new Map((ranked.items || []).map((item, index) => [item.id, index]))
  const sorted = list.slice().sort((a, b) => (order.get(a.id) ?? 99) - (order.get(b.id) ?? 99))
  return {
    items: sorted.map(item => ({
      id: item.id,
      kind: item.kind,
      title: item.kind === 'peer' ? peerTitle(byId, item.id) : item.title,
      avatar_url: item.avatar_url,
      muted: Boolean(item.muted),
      unread: Number(item.unread),
      last_message: item.last_message || '',
      last_active_at: item.last_active_at || ''
    }))
  }
}

// 单聊会话没有标题，从对方用户取名字。
async function peerTitle(byId, conversationId) {
  const peer = rows(await sql.query(
    'SELECT u.name FROM conversation_members cm JOIN users u ON u.id = cm.user_id WHERE cm.conversation_id = ? AND cm.user_id <> ? LIMIT 1',
    [conversationId, USER_ID], { maxRows: 1 }
  ))[0]
  return peer?.name || '会话'
}

async function messages(conversationId) {
  parseId(conversationId, 'conversation')
  const list = rows(await sql.query(
    'SELECT id, sender_id, kind, content, media_key, reply_to, created_at, revoked FROM messages WHERE conversation_id = ? ORDER BY created_at ASC LIMIT 200',
    [conversationId], { maxRows: 200 }
  ))
  const senders = rows(await sql.query('SELECT id, name, avatar_key FROM users', [], { maxRows: 100 }))
  await attachAvatars(senders)
  const byId = new Map(senders.map(item => [item.id, item]))
  return {
    items: list.map(item => ({
      id: item.id,
      sender_id: item.sender_id,
      sender_name: byId.get(item.sender_id)?.name || item.sender_id,
      sender_avatar_url: byId.get(item.sender_id)?.avatar_url || null,
      kind: item.kind,
      content: item.revoked ? '' : item.content,
      reply_to: item.reply_to || null,
      created_at: item.created_at,
      revoked: Boolean(item.revoked),
      mine: item.sender_id === USER_ID
    }))
  }
}

// 发送消息：先做合规检查，再写入消息表；幂等键用 KV SET NX 抢锁，重复提交返回同一条。
async function sendMessage(body, idemKey) {
  const conversationId = parseId(body.conversation_id, 'conversation')
  const content = typeof body.content === 'string' ? body.content.trim() : ''
  if (!content) bad('消息内容不能为空')
  if (content.length > 2000) bad('消息过长')
  const kind = body.kind === 'image' ? 'image' : 'text'
  if (kind === 'image' && !body.media_key) bad('图片消息缺少 media_key')
  const member = rows(await sql.query('SELECT 1 AS ok FROM conversation_members WHERE conversation_id = ? AND user_id = ?', [conversationId, USER_ID], { maxRows: 1 }))[0]
  if (!member) bad('不在该会话中')

  const check = await callFunction('moderation', 'Check', { content }).catch(() => null)
  if (check && check.ok === false) bad(`消息未发送：${check.reason || '内容有风险'}`)

  const idem = idemKey && /^[0-9a-f-]{36}$/i.test(idemKey) ? idemKey : randomUUID()
  // 消息 ID 由幂等键推导：重放时先按 ID 查回，查不到再用 KV 锁兜底并发。
  const messageId = `m-${idem.replace(/-/g, '').slice(0, 12)}`
  const existing = rows(await sql.query('SELECT id FROM messages WHERE id = ?', [messageId], { maxRows: 1 }))[0]
  if (existing) return { ok: true, message_id: existing.id, duplicated: true }
  const locked = await kv('SET', `wechat:idem:${idem}`, '1', 'NX', 'EX', '600').catch(() => null)
  if (locked === null) bad('消息正在发送，请稍后刷新')

  const createdAt = new Date().toISOString()
  await sql.execute(
    'INSERT INTO messages (id, conversation_id, sender_id, kind, content, media_key, reply_to, created_at, revoked) VALUES (?, ?, ?, ?, ?, ?, ?, ?, FALSE)',
    [messageId, conversationId, USER_ID, kind, content, body.media_key || '', body.reply_to || '', createdAt]
  )
  await emitEvent('message', 'create', `${conversationId}:${messageId}`)
  return { ok: true, message_id: messageId, created_at: createdAt }
}

// 撤回：只允许撤回自己发的消息，两分钟内。
async function revokeMessage(conversationId, messageId) {
  parseId(conversationId, 'conversation')
  parseId(messageId, 'message')
  const row = rows(await sql.query('SELECT sender_id, created_at FROM messages WHERE id = ? AND conversation_id = ?', [messageId, conversationId], { maxRows: 1 }))[0]
  if (!row) bad('消息不存在')
  if (row.sender_id !== USER_ID) bad('只能撤回自己的消息')
  if (Date.now() - new Date(row.created_at).getTime() > 2 * 60 * 1000) bad('超过 2 分钟，不能撤回')
  await sql.execute('UPDATE messages SET revoked = TRUE, content = ? WHERE id = ?', ['', messageId])
  await emitEvent('message', 'revoke', `${conversationId}:${messageId}`)
  return { ok: true }
}

// 标记会话已读：把我的 last_read_message_id 更新为该会话最新一条消息。
async function markRead(conversationId) {
  parseId(conversationId, 'conversation')
  const latest = rows(await sql.query('SELECT id FROM messages WHERE conversation_id = ? ORDER BY created_at DESC LIMIT 1', [conversationId], { maxRows: 1 }))[0]
  await sql.execute('UPDATE conversation_members SET last_read_message_id = ? WHERE conversation_id = ? AND user_id = ?', [latest?.id || '', conversationId, USER_ID])
  return { ok: true }
}

async function toggleMute(conversationId, muted) {
  parseId(conversationId, 'conversation')
  await sql.execute('UPDATE conversation_members SET muted = ? WHERE conversation_id = ? AND user_id = ?', [muted ? 'TRUE' : 'FALSE', conversationId, USER_ID])
  return { ok: true, muted: Boolean(muted) }
}

// ── 朋友圈 ───────────────────────────────────────────────

async function moments() {
  const list = rows(await sql.query(
    `SELECT mo.id, mo.content, mo.image_key, mo.created_at, u.name, u.avatar_key,
            (SELECT COUNT(*) FROM moment_likes ml WHERE ml.moment_id = mo.id) AS likes,
            EXISTS(SELECT 1 FROM moment_likes ml WHERE ml.moment_id = mo.id AND ml.user_id = ?) AS liked
     FROM moments mo JOIN users u ON u.id = mo.user_id ORDER BY mo.created_at DESC LIMIT 50`,
    [USER_ID], { maxRows: 50 }
  ))
  await attachAvatars(list)
  return {
    items: list.map(item => ({
      id: item.id,
      content: item.content,
      image_url: item.avatar_url,
      created_at: item.created_at,
      author: { name: item.name, avatar_url: item.avatar_url },
      likes: Number(item.likes),
      liked: Boolean(item.liked)
    }))
  }
}

async function toggleMomentLike(momentId) {
  parseId(momentId, 'moment')
  const existing = rows(await sql.query('SELECT 1 AS ok FROM moment_likes WHERE moment_id = ? AND user_id = ?', [momentId, USER_ID], { maxRows: 1 }))[0]
  if (existing) {
    await sql.execute('DELETE FROM moment_likes WHERE moment_id = ? AND user_id = ?', [momentId, USER_ID])
    return { ok: true, liked: false }
  }
  await sql.execute('INSERT INTO moment_likes (moment_id, user_id, created_at) VALUES (?, ?, ?)', [momentId, USER_ID, new Date().toISOString()])
  return { ok: true, liked: true }
}

// ── 触发器回调与平台能力 ─────────────────────────────────

// 消息事件写入集合，驱动 record_change 触发器，由云函数 audit.OnRecord 转发回 BFF 落审计。
async function emitEvent(kind, action, detail) {
  try {
    await events.insert({ kind, action, detail: String(detail).slice(0, 200), at: new Date().toISOString() })
  } catch (error) {
    console.warn('emitEvent failed:', error.message)
  }
}

async function recordAudit(body) {
  const source = String(body.source || 'record_change').slice(0, 32)
  const kind = String(body.kind || '').slice(0, 32)
  const target = String(body.target || '').slice(0, 128)
  const action = String(body.action || '').slice(0, 32)
  const recordId = String(body.record_id || '').slice(0, 64)
  const key = String(body.key || '').slice(0, 256)
  const detail = String(body.detail || '').slice(0, 256)
  await sql.execute(
    'INSERT INTO audit_log (id, source, kind, target, action, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)',
    [randomUUID(), source, kind, target, action, detail || `${recordId}${key}`, new Date().toISOString()]
  )
  return { ok: true }
}

async function auditList() {
  const list = rows(await sql.query('SELECT source, kind, action, detail, created_at FROM audit_log ORDER BY created_at DESC LIMIT 30', [], { maxRows: 30 }))
  const total = Number(rows(await sql.query('SELECT COUNT(*) AS c FROM audit_log'))[0]?.c || 0)
  const bySource = rows(await sql.query('SELECT source, COUNT(*) AS c FROM audit_log GROUP BY source'))
  const calls = {}
  for (const row of bySource) calls[row.source] = Number(row.c)
  return { items: list, total, calls }
}

async function platform() {
  const [objects, functions, jobs, audit] = await Promise.all([
    sb.storage.list({ refresh: true }).catch(() => []),
    sb.raw.request('GET', `${apiBase}/gofunctions`).catch(() => ({ functions: [] })),
    sb.raw.request('GET', `${apiBase}/cron-jobs`).catch(() => ({ jobs: [] })),
    auditList()
  ])
  const keys = []
  let cursor = '0'
  for (let page = 0; page < 10 && keys.length < 40; page++) {
    const res = await kv('SCAN', cursor, 'MATCH', 'wechat:*', 'COUNT', '50').catch(() => null)
    if (!Array.isArray(res)) break
    cursor = String(res[0] ?? '0')
    for (const key of res[1] || []) keys.push(key)
    if (cursor === '0') break
  }
  const kvRows = []
  for (const key of keys.slice(0, 20)) {
    const [type, ttl] = await Promise.all([kv('TYPE', key).catch(() => ''), kv('TTL', key).catch(() => -1)])
    let value = ''
    if (type === 'string') value = String(await kv('GET', key).catch(() => ''))
    else if (type === 'hash') value = JSON.stringify(await kv('HGETALL', key).catch(() => []))
    else if (type === 'list') value = JSON.stringify(await kv('LRANGE', key, '0', '5').catch(() => []))
    else if (type === 'set') value = JSON.stringify(await kv('SMEMBERS', key).catch(() => []))
    else if (type === 'zset') value = JSON.stringify(await kv('ZRANGE', key, '0', '5', 'WITHSCORES').catch(() => []))
    kvRows.push({ key, type: type || 'unknown', ttl: Number(ttl) > 0 ? Number(ttl) : 0, value: String(value).slice(0, 120) })
  }
  const snapshot = await readTriggersSnapshot()
  const triggers = snapshot.triggers.map(item => ({ ...item, calls: audit.calls[item.export_source || item.kind] || 0 }))
  const jobList = jobs.jobs || []
  const lastRuns = {}
  for (const job of jobList) {
    const history = await sb.raw.request('GET', `${apiBase}/cron-jobs/${job.id}/runs?limit=1`).catch(() => ({ runs: [] }))
    lastRuns[job.name] = history.runs?.[0]?.status || ''
  }
  return {
    kv: kvRows,
    objects: (objects || []).map(item => ({ key: item.key, size: item.size })),
    functions: (functions.functions || []).map(fn => ({ name: fn.name, latest_version: fn.latest_version, published: fn.published, exports: fn.exports })),
    cron_jobs: jobList.map(job => ({
      name: job.name,
      schedule_kind: job.schedule_kind,
      cron_expr: job.cron_expr,
      func_file: job.func_file,
      func_export: job.func_export,
      last_run_status: lastRuns[job.name]
    })),
    triggers,
    dropped: snapshot.dropped,
    audit
  }
}

// 触发器管理面要求 project:admin，运行时 Key 读不到，改读初始化脚本写下的快照。
async function readTriggersSnapshot() {
  try {
    const snapshot = JSON.parse(await readFile(new URL('../.simplebase/triggers.json', import.meta.url), 'utf8'))
    return { triggers: snapshot.triggers || [], dropped: snapshot.dropped || 0 }
  } catch {
    return { triggers: [], dropped: 0 }
  }
}

// 平台演示动作：写消息事件、上传对象、invoke HTTP 触发器。默认关闭，WECHAT_PLATFORM_WRITE=1 才可用。
async function platformAction(action, body) {
  if (action === 'emit-event') {
    await emitEvent('demo', 'create', body.detail || '平台页手动写入的演示事件')
    return { ok: true }
  }
  if (action === 'upload') {
    const key = typeof body.key === 'string' && body.key.startsWith('wechat/') ? body.key : bad('key 必须以 wechat/ 开头')
    if (!/^wechat\/[A-Za-z0-9_.\-/]{1,120}$/.test(key)) bad('Invalid key')
    const content = String(body.content || `示例对象 ${new Date().toISOString()}`)
    await sb.storage.upload(key, content, { contentType: 'text/plain' })
    return { ok: true, key }
  }
  if (action === 'invoke-trigger') {
    const snapshot = await readTriggersSnapshot()
    const httpTrigger = snapshot.triggers.find(item => item.kind === 'http' && item.enabled)
    if (!httpTrigger?.id) bad('没有启用的 HTTP 触发器')
    const result = await sb.raw.request('POST', `${apiBase}/function-triggers/${httpTrigger.id}/invoke`, { body: { source: 'http', detail: '平台页手动 invoke' } })
    return { ok: true, ...result }
  }
  bad('Unknown action')
}

// ── 路由 ─────────────────────────────────────────────────

// 示例级 CORS：Origin 一律放行（仅适合本地与演示，生产请收紧为白名单）。
function applyCors(req, res) {
  res.setHeader('access-control-allow-origin', '*')
  res.setHeader('access-control-allow-methods', 'GET,POST,PATCH,DELETE,OPTIONS')
  res.setHeader('access-control-allow-headers', req.headers['access-control-request-headers'] || '*')
  res.setHeader('access-control-expose-headers', '*')
  res.setHeader('access-control-max-age', '600')
}

const platformWriteEnabled = () => process.env.WECHAT_PLATFORM_WRITE === '1'

export async function handle(req, res) {
  try {
    applyCors(req, res)
    if (req.method === 'OPTIONS') {
      res.writeHead(204)
      return res.end()
    }
    const parsed = new URL(req.url, 'http://localhost')
    const path = parsed.pathname

    if (req.method === 'GET' && (path === '/' || path === '/index.html')) {
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' })
      return res.end(await readFile(new URL('../web/index.html', import.meta.url)))
    }
    if (req.method === 'GET' && path === '/config.js') {
      res.writeHead(200, { 'content-type': 'text/javascript; charset=utf-8', 'cache-control': 'no-cache' })
      return res.end(await readFile(new URL('../web/config.js', import.meta.url)))
    }
    if (req.method === 'GET' && path === '/health') return reply(res, 200, { ok: true })

    if (req.method === 'GET' && path === '/api/conversations') return reply(res, 200, await conversationList())
    if (req.method === 'GET' && path === '/api/conversations/messages') return reply(res, 200, await messages(parsed.searchParams.get('id')))
    if (req.method === 'POST' && path === '/api/messages') {
      return reply(res, 201, await sendMessage(await input(req), req.headers['idempotency-key']))
    }
    if (req.method === 'POST' && /^\/api\/conversations\/[^/]+\/read$/.test(path)) {
      return reply(res, 200, await markRead(path.split('/')[3]))
    }
    if (req.method === 'POST' && /^\/api\/conversations\/[^/]+\/mute$/.test(path)) {
      const { muted } = await input(req)
      return reply(res, 200, await toggleMute(path.split('/')[3], muted))
    }
    if (req.method === 'POST' && /^\/api\/messages\/[^/]+\/revoke$/.test(path)) {
      const { conversation_id: conversationId } = await input(req)
      return reply(res, 200, await revokeMessage(conversationId, path.split('/')[3]))
    }
    if (req.method === 'GET' && path === '/api/contacts') return reply(res, 200, await contacts())
    if (req.method === 'GET' && path === '/api/moments') return reply(res, 200, await moments())
    if (req.method === 'POST' && /^\/api\/moments\/[^/]+\/like$/.test(path)) {
      return reply(res, 200, await toggleMomentLike(path.split('/')[3]))
    }

    if (req.method === 'GET' && path === '/api/audit') return reply(res, 200, await auditList())
    if (req.method === 'GET' && path === '/api/platform') return reply(res, 200, await platform())
    if (req.method === 'POST' && /^\/api\/platform\/[a-z-]+$/.test(path)) {
      if (!platformWriteEnabled()) return reply(res, 403, { error: '平台写入动作默认关闭，启动 BFF 时设置 WECHAT_PLATFORM_WRITE=1 才可用' })
      return reply(res, 200, await platformAction(path.slice('/api/platform/'.length), await input(req)))
    }
    if (req.method === 'POST' && path === '/api/hooks/audit') {
      const remote = req.socket.remoteAddress || ''
      if (!['127.0.0.1', '::1', '::ffff:127.0.0.1'].includes(remote)) return reply(res, 403, { error: 'Forbidden' })
      return reply(res, 200, await recordAudit(await input(req)))
    }

    return reply(res, 404, { error: 'Not found' })
  } catch (error) {
    if (error instanceof BadRequest) return reply(res, 400, { error: error.message })
    return reply(res, 500, { error: error.message })
  }
}

const isMain = (moduleUrl) => {
  try { return Boolean(process.argv[1]) && realpathSync(process.argv[1]) === realpathSync(fileURLToPath(moduleUrl)) } catch { return false }
}
if (isMain(import.meta.url)) {
  createServer(handle).listen(Number(process.env.WECHAT_PORT || 8094), '127.0.0.1', () => {
    console.log('微信示例 BFF: http://127.0.0.1:' + (process.env.WECHAT_PORT || 8094))
  })
}
