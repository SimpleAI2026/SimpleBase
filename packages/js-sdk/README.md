# @simplebase/sdk

JavaScript / TypeScript client for SimpleBase HTTP `/v1` (SQL, document collections, S3).

## Install

```bash
# from this monorepo (until published)
cd packages/js-sdk && yarn && yarn build
```

```ts
import { createClient } from '@simplebase/sdk'

const sb = createClient({
  url: 'http://127.0.0.1:8080',
  apiKey: process.env.SIMPLEBASE_API_KEY!,
  projectId: process.env.SIMPLEBASE_PROJECT_ID!,
  databaseId: process.env.SIMPLEBASE_DATABASE_ID
})
```

## 云沙盒 e2e

```ts
const result = await sb.sandboxes.run({
  files: [{ path: '/workspace/test.py', content: 'assert 1+1==2\nprint("ok")' }],
  command: 'python3 test.py'
})
if (result.timed_out || result.exit_code !== 0) throw new Error(result.stderr)
```

`run` 同步执行并清理临时沙盒（`keep:true` 可保留）。[查看完整云沙盒文档](../../docs/automation/sandbox-e2e.md)。

## 文档集合

`sb.database(id).collection(name)` 支持 `list({limit,cursor,offset,sort,filter,fields,count})`、`get`、`insert`、`update`、`patch`、`batch`、`remove`、`truncate` 和 `getSchema/putSchema/deleteSchema`。列表同时返回兼容的 `rows` 与结构化 `items/next_cursor/total`。filter 只接受已在 Schema 注册的字段。

`import({format,body,dryRun})` 上传原始 CSV/NDJSON；`export()` 返回原始 `Response`，调用方可直接消费 `body` 流。`dryRunView(query)` 校验逻辑视图并推断字段。

Docs: see [`docs/sdk/`](../../docs/sdk/) in the repo Wiki (`/docs`).

## 项目资源与自动化

除数据库、集合、对象存储与云沙盒外，客户端还提供完整的项目级分组：

```ts
await sb.kv.exec(['SET', 'last_run', 'ok'])
const functions = await sb.functions.list()
const run = await sb.functions.invoke('reports', 'Build', { day: '2026-12-04' })
const jobs = await sb.cronJobs.list()
await sb.triggers.invoke('trigger-id', { source: 'example' })
const logs = await sb.logs.search({ level: 'error', limit: 20 })
await sb.backups.create()
const migration = await sb.migrations.status()

const projects = await sb.projects.list()
const key = await sb.apiKeys.create(['database:read'])
const users = await sb.users.list({ limit: 20 })
const settings = await sb.settings.getSettings()
const quota = await sb.settings.getQuota()
const audit = await sb.settings.listAudit({ limit: 20 })
```

云函数版本通过 `sb.functions.versions.list/get/create/activate` 管理，试跑使用 `sb.functions.test`。定时任务支持 `get/create/update/remove/runs/trigger`，触发器支持 `list/create/update/remove/invoke`，备份支持 `list/create/remove/restore`。项目设置还可通过 `putSettings` 更新。除 `raw.request` 逃生口外，这些入口都返回具名 TypeScript 类型并统一抛出 `SimpleBaseError`。

## 终端用户 OAuth2

```ts
const methods = await sb.endUsers.authMethods()
const session = await sb.endUsers.oauth2.signInWithPopup('google', {
  returnUrl: 'https://app.example.com/login'
})
const endUserClient = sb.asEndUser(session)
await endUserClient.database('db-id').collection('notes').insert({ title: 'mine' })

// returnUrl 页面处理整页回跳；COOP 弹窗也经 BroadcastChannel 通知主窗口。
await sb.endUsers.oauth2.completeRedirect()
const saved = sb.endUsers.session.get()
sb.endUsers.session.clear()
```

`start()` 把服务端 `state` 写入 `sessionStorage`，`exchange()` 在请求前校验本地 state。`completeRedirect()` 从 URL fragment 读取一次性 `login_code`，兑换后清理 fragment。会话在本地保存并根据 `expires_in` 判断过期，不提供 refresh；401 或过期后重新登录。`createClient` 可用 `endUserToken` 替代 `apiKey`，`asEndUser(session)` 派生终端用户作用域客户端。

浏览器中只放终端用户自己的会话；带写权限的 API Key 与 provider client secret 只留服务端。浏览器跨域直连时必须显式开启并精确配置 SimpleBase CORS。
