import { createServer } from 'node:http'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { realpathSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { createClient } from '../../../packages/js-sdk/dist/index.js'

const { SIMPLEBASE_URL: url, SIMPLEBASE_API_KEY: apiKey, SIMPLEBASE_PROJECT_ID: projectId, SIMPLEBASE_DATABASE_ID: databaseId } = process.env
if (![url, apiKey, projectId, databaseId].every(Boolean)) throw new Error('Source examples/x-feeds/.env first')

const sb = createClient({ url, apiKey, projectId, databaseId })
const sql = sb.database(databaseId).sql
const events = sb.database(databaseId).collection('feed_events')
const apiBase = `/v1/projects/${projectId}`

// 本地模式固定使用演示用户，不做登录。
const USER_ID = 'u-me'
const USER_HANDLE = 'me'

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

// ── 用户 ─────────────────────────────────────────────────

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

async function me() {
  const row = rows(await sql.query('SELECT id, handle, name, avatar_key, bio, followers_count, following_count FROM users WHERE id = ?', [USER_ID], { maxRows: 1 }))[0]
  if (!row) return null
  const [profile] = await attachAvatars([row])
  return {
    id: profile.id,
    handle: profile.handle,
    name: profile.name,
    avatar_url: profile.avatar_url,
    bio: profile.bio,
    followers_count: Number(profile.followers_count),
    following_count: Number(profile.following_count)
  }
}

// ── 时间线 ───────────────────────────────────────────────

// 帖子 shaping：统计点赞 / 回复 / 转发，并标记我与当前用户的关系。
async function shapePosts(list) {
  const authors = [...new Set(list.map(item => item.user_id))]
  const authorRows = authors.length
    ? await attachAvatars(rows(await sql.query(`SELECT id, handle, name, avatar_key, bio FROM users WHERE id IN (${authors.map(() => '?').join(',')})`, authors, { maxRows: 50 })))
    : []
  const byAuthor = new Map(authorRows.map(item => [item.id, item]))
  const ids = list.map(item => item.id)
  const likeRows = ids.length ? rows(await sql.query(`SELECT post_id, COUNT(*) AS c FROM likes WHERE post_id IN (${ids.map(() => '?').join(',')}) GROUP BY post_id`, ids)) : []
  const likedRows = ids.length ? rows(await sql.query(`SELECT post_id FROM likes WHERE post_id IN (${ids.map(() => '?').join(',')}) AND user_id = ?`, [...ids, USER_ID])) : []
  const replyRows = ids.length ? rows(await sql.query(`SELECT reply_to, COUNT(*) AS c FROM posts WHERE reply_to IN (${ids.map(() => '?').join(',')}) GROUP BY reply_to`, ids)) : []
  const likesByPost = new Map(likeRows.map(row => [row.post_id, Number(row.c)]))
  const likedSet = new Set(likedRows.map(row => row.post_id))
  const repliesByPost = new Map(replyRows.map(row => [row.reply_to, Number(row.c)]))
  return list.map(item => ({
    id: item.id,
    text: item.text,
    created_at: item.created_at,
    reply_to: item.reply_to || null,
    repost_of: item.repost_of || null,
    likes: likesByPost.get(item.id) || 0,
    replies: repliesByPost.get(item.id) || 0,
    liked: likedSet.has(item.id),
    author: {
      id: item.user_id,
      handle: byAuthor.get(item.user_id)?.handle || item.user_id,
      name: byAuthor.get(item.user_id)?.name || item.user_id,
      avatar_url: byAuthor.get(item.user_id)?.avatar_url || null
    }
  }))
}

async function timeline(mode = 'following') {
  const limit = 30
  let list
  if (mode === 'following') {
    list = rows(await sql.query(
      `SELECT p.id, p.user_id, p.text, p.reply_to, p.repost_of, p.created_at FROM posts p
       JOIN follows f ON f.followee_id = p.user_id AND f.follower_id = ?
       WHERE p.reply_to = '' ORDER BY p.created_at DESC LIMIT ${limit}`,
      [USER_ID], { maxRows: limit }
    ))
  } else {
    list = rows(await sql.query('SELECT id, user_id, text, reply_to, repost_of, created_at FROM posts WHERE reply_to = ? ORDER BY created_at DESC LIMIT ?', ['', limit], { maxRows: limit }))
  }
  const shaped = await shapePosts(list)
  const merged = await callFunction('timeline', 'Merge', {
    posts: shaped.map(item => ({ id: item.id, user_id: item.author.id, likes: item.likes, replies: item.replies, created_at: item.created_at })),
    following: rows(await sql.query('SELECT followee_id FROM follows WHERE follower_id = ?', [USER_ID])).map(row => row.followee_id),
    limit
  }).catch(() => ({ items: [] }))
  const byId = new Map(shaped.map(item => [item.id, item]))
  const items = (merged.items || []).map(item => byId.get(item.id)).filter(Boolean)
  return { items: items.length ? items : shaped }
}

async function postDetail(postId) {
  parseId(postId, 'post')
  const row = rows(await sql.query('SELECT id, user_id, text, reply_to, repost_of, created_at FROM posts WHERE id = ?', [postId], { maxRows: 1 }))[0]
  if (!row) return null
  const [post] = await shapePosts([row])
  const replies = rows(await sql.query('SELECT id, user_id, text, reply_to, repost_of, created_at FROM posts WHERE reply_to = ? ORDER BY created_at ASC LIMIT 50', [postId], { maxRows: 50 }))
  post.replies_list = await shapePosts(replies)
  return post
}

// 发帖：文本必填，事件写入集合并触发审计。
async function createPost(body, idemKey) {
  const text = typeof body.text === 'string' ? body.text.trim() : ''
  if (!text) bad('帖子内容不能为空')
  if (text.length > 280) bad('帖子不能超过 280 字')
  const replyTo = typeof body.reply_to === 'string' && body.reply_to ? parseId(body.reply_to, 'reply_to') : ''
  const idem = idemKey && /^[0-9a-f-]{36}$/i.test(idemKey) ? idemKey : randomUUID()
  const locked = await kv('SET', `feed:idem:${idem}`, '1', 'NX', 'EX', '600').catch(() => null)
  if (locked === null) bad('重复提交，请稍后刷新')
  const postId = `p-${idem.slice(0, 8)}-${randomUUID().slice(0, 4)}`
  const createdAt = new Date().toISOString()
  await sql.execute('INSERT INTO posts (id, user_id, text, media_keys, reply_to, repost_of, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)', [postId, USER_ID, text, '', replyTo, '', createdAt])
  for (const tag of extractHashtags(text)) {
    await sql.execute('INSERT INTO hashtags (name, post_id) VALUES (?, ?)', [tag, postId]).catch(() => {})
  }
  await emitEvent('post', 'create', `${USER_ID}:${postId}`)
  const post = await postDetail(postId)
  return { ok: true, post }
}

// 从文本提取 #话题（中文 / 字母 / 数字 / 下划线，2-20 字）。
function extractHashtags(text) {
  const tags = new Set()
  for (const match of text.matchAll(/#([\p{L}\p{N}_]{2,20})/gu)) tags.add(match[1])
  return [...tags].slice(0, 5)
}

async function toggleLike(postId) {
  parseId(postId, 'post')
  const existing = rows(await sql.query('SELECT 1 AS ok FROM likes WHERE post_id = ? AND user_id = ?', [postId, USER_ID], { maxRows: 1 }))[0]
  if (existing) {
    await sql.execute('DELETE FROM likes WHERE post_id = ? AND user_id = ?', [postId, USER_ID])
    await emitEvent('like', 'remove', `${USER_ID}:${postId}`)
    return { ok: true, liked: false }
  }
  const post = rows(await sql.query('SELECT 1 AS ok FROM posts WHERE id = ?', [postId], { maxRows: 1 }))[0]
  if (!post) bad('帖子不存在')
  await sql.execute('INSERT INTO likes (post_id, user_id, created_at) VALUES (?, ?, ?)', [postId, USER_ID, new Date().toISOString()])
  await emitEvent('like', 'create', `${USER_ID}:${postId}`)
  return { ok: true, liked: true }
}

async function toggleFollow(userId) {
  parseId(userId, 'user')
  if (userId === USER_ID) bad('不能关注自己')
  const existing = rows(await sql.query('SELECT 1 AS ok FROM follows WHERE follower_id = ? AND followee_id = ?', [USER_ID, userId], { maxRows: 1 }))[0]
  if (existing) {
    await sql.execute('DELETE FROM follows WHERE follower_id = ? AND followee_id = ?', [USER_ID, userId])
    return { ok: true, following: false }
  }
  const user = rows(await sql.query('SELECT 1 AS ok FROM users WHERE id = ?', [userId], { maxRows: 1 }))[0]
  if (!user) bad('用户不存在')
  await sql.execute('INSERT INTO follows (follower_id, followee_id, created_at) VALUES (?, ?, ?)', [USER_ID, userId, new Date().toISOString()])
  await emitEvent('follow', 'create', `${USER_ID}:${userId}`)
  return { ok: true, following: true }
}

// ── 发现：热榜与话题 ──────────────────────────────────────

async function discover() {
  const hot = await kv('ZREVRANGE', 'feed:trend:posts', '0', '9', 'WITHSCORES').catch(() => [])
  const scores = new Map()
  for (let i = 0; i + 1 < (hot?.length || 0); i += 2) scores.set(hot[i], Number(hot[i + 1]))
  let hotPosts = []
  if (scores.size) {
    const ids = [...scores.keys()]
    const list = rows(await sql.query(`SELECT id, user_id, text, reply_to, repost_of, created_at FROM posts WHERE id IN (${ids.map(() => '?').join(',')})`, ids, { maxRows: 10 }))
    hotPosts = (await shapePosts(list)).sort((a, b) => (scores.get(b.id) || 0) - (scores.get(a.id) || 0))
  }
  const topics = rows(await sql.query('SELECT name, COUNT(*) AS posts FROM hashtags GROUP BY name ORDER BY posts DESC LIMIT 10', [], { maxRows: 10 }))
  return {
    topics: topics.map(row => ({ name: row.name, posts: Number(row.posts) })),
    posts: hotPosts
  }
}

async function hashtagFeed(name) {
  const tag = String(name || '').replace(/^#/, '').trim()
  if (!/^[\p{L}\p{N}_]{2,20}$/u.test(tag)) bad('话题格式不正确')
  const list = rows(await sql.query(
    'SELECT p.id, p.user_id, p.text, p.reply_to, p.repost_of, p.created_at FROM posts p JOIN hashtags h ON h.post_id = p.id WHERE h.name = ? ORDER BY p.created_at DESC LIMIT 30',
    [tag], { maxRows: 30 }
  ))
  return { tag, items: await shapePosts(list) }
}

// ── 搜索 ─────────────────────────────────────────────────

async function search(keyword) {
  const key = String(keyword || '').trim()
  if (!key) return { posts: [], users: [] }
  const posts = rows(await sql.query('SELECT id, user_id, text, reply_to, repost_of, created_at FROM posts WHERE text LIKE ? ORDER BY created_at DESC LIMIT 20', [`%${key}%`], { maxRows: 20 }))
  const users = await attachAvatars(rows(await sql.query('SELECT id, handle, name, avatar_key, bio FROM users WHERE name LIKE ? OR handle LIKE ? OR bio LIKE ? LIMIT 10', [`%${key}%`, `%${key}%`, `%${key}%`], { maxRows: 10 })))
  return {
    posts: await shapePosts(posts),
    users: users.map(user => ({ id: user.id, handle: user.handle, name: user.name, avatar_url: user.avatar_url, bio: user.bio }))
  }
}

// ── 触发器回调与平台能力 ─────────────────────────────────

// 帖子互动事件写入集合，驱动 record_change 触发器，由云函数 audit.OnRecord 转发回 BFF 落审计。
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
    const res = await kv('SCAN', cursor, 'MATCH', 'feed:*', 'COUNT', '50').catch(() => null)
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

// 平台演示动作：写帖子事件、上传对象、invoke HTTP 触发器。默认关闭，FEEDS_PLATFORM_WRITE=1 才可用。
async function platformAction(action, body) {
  if (action === 'emit-event') {
    await emitEvent('demo', 'create', body.detail || '平台页手动写入的演示事件')
    return { ok: true }
  }
  if (action === 'upload') {
    const key = typeof body.key === 'string' && body.key.startsWith('x-feeds/') ? body.key : bad('key 必须以 x-feeds/ 开头')
    if (!/^x-feeds\/[A-Za-z0-9_.\-/]{1,120}$/.test(key)) bad('Invalid key')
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
  res.setHeader('access-control-allow-methods', 'GET,POST,DELETE,OPTIONS')
  res.setHeader('access-control-allow-headers', req.headers['access-control-request-headers'] || '*')
  res.setHeader('access-control-expose-headers', '*')
  res.setHeader('access-control-max-age', '600')
}

const platformWriteEnabled = () => process.env.FEEDS_PLATFORM_WRITE === '1'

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

    if (req.method === 'GET' && path === '/api/me') return reply(res, 200, await me())
    if (req.method === 'GET' && path === '/api/timeline') return reply(res, 200, await timeline(parsed.searchParams.get('mode')))
    if (req.method === 'GET' && path === '/api/posts') return reply(res, 200, await postDetail(parsed.searchParams.get('id')))
    if (req.method === 'POST' && path === '/api/posts') {
      return reply(res, 201, await createPost(await input(req), req.headers['idempotency-key']))
    }
    if (req.method === 'POST' && /^\/api\/posts\/[^/]+\/like$/.test(path)) {
      return reply(res, 200, await toggleLike(path.split('/')[3]))
    }
    if (req.method === 'POST' && /^\/api\/users\/[^/]+\/follow$/.test(path)) {
      return reply(res, 200, await toggleFollow(path.split('/')[3]))
    }
    if (req.method === 'GET' && path === '/api/discover') return reply(res, 200, await discover())
    if (req.method === 'GET' && path === '/api/hashtag') return reply(res, 200, await hashtagFeed(parsed.searchParams.get('name')))
    if (req.method === 'GET' && path === '/api/search') return reply(res, 200, await search(parsed.searchParams.get('q')))

    if (req.method === 'GET' && path === '/api/audit') return reply(res, 200, await auditList())
    if (req.method === 'GET' && path === '/api/platform') return reply(res, 200, await platform())
    if (req.method === 'POST' && /^\/api\/platform\/[a-z-]+$/.test(path)) {
      if (!platformWriteEnabled()) return reply(res, 403, { error: '平台写入动作默认关闭，启动 BFF 时设置 FEEDS_PLATFORM_WRITE=1 才可用' })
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
  createServer(handle).listen(Number(process.env.FEEDS_PORT || 8095), '127.0.0.1', () => {
    console.log('X 信息流示例 BFF: http://127.0.0.1:' + (process.env.FEEDS_PORT || 8095))
  })
}
