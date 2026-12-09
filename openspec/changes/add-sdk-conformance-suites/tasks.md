# Tasks

## 0. 前置确认

- [x] 0.1 确认 TS 覆盖率工具可用性：`ls packages/js-sdk/node_modules/.bin | grep -E '^(c8|vitest)$'`；`npx vitest run --coverage` 报 `MISSING DEPENDENCY '@vitest/coverage-v8'`。若 `c8` 可用则以 `c8 vitest run` 出报告；否则改用「方法清单 vs 测试登记表差集为空」作为门槛，**不新增依赖**。
- [x] 0.2 `rg -n "client\.(List|Get|Create|Update|Test|Invoke|Search|Log|Migration|Restore|Delete)" internal/sbcli examples --glob '*.go'` 列出 go-sdk 返回值改造的全部调用点，记录到本文件附录。

## 1. 共享契约骨架

- [x] 1.1 新增 `packages/testdata/sdk-contract.json`：`{version, cases[]}`，每条含 `id`、`method`、`path`（`{project}`/`{database}` 占位）、`query`（字符串值；`null` 表示不得出现）、`call.go`、`call.js`、`response{status, body}`。先落 12 条已实现能力（databases 2、sql 3、documents 4、storage 2、migrations 1）。
- [x] 1.2 `packages/go-sdk/contract_test.go`：读 `../testdata/sdk-contract.json`，`goInvocations map[string]func(context.Context, *Client) error`；断言 method/escaped path/query，并按 `response` 回包。缺登记 → `t.Fatalf("no Go invocation registered for %s")`。
- [x] 1.3 `packages/js-sdk/src/__tests__/contract.test.ts`：同 JSON，`jsInvocations: Record<string, (c) => Promise<unknown>>`，注入 `fetch` 断言 URL/headers/body。
- [x] 1.4 双向校验：契约 id 集合与登记表 key 集合必须相等（两侧各一条断言），防止「只加实现不加用例」与「只加用例不写调用」。

## 2. js-sdk 能力补齐

- [x] 2.1 `src/kv.ts`：`kv.exec(argv: string[])` → `POST /v1/projects/:p/kv`，body `{type:'cmd', argvs}`；空数组本地抛错。
- [x] 2.2 `src/functions.ts`：`list`、`get`、`create(name,source,description,{activate})`、`update`、`remove`、`versions`（list/get/create/activate）、`test`、`invoke`。`invoke` 路径为 `/go/:project/:name/:export`（不带 `/v1`），需绕过 `projectPath` 手工拼接。
- [x] 2.3 `src/cronJobs.ts`：`list`、`get`、`create`、`update`、`remove`、`runs`、`trigger`。
- [x] 2.4 `src/triggers.ts`：`list`、`create`、`update`、`remove`、`invoke`。
- [x] 2.5 `src/logs.ts`：`search({level,q,limit,from,to})`、`stats({groupBy,from,to})`、`getRetention()`、`setRetention(days)`；时间统一 `toISOString()`。
- [x] 2.6 `src/backups.ts`：`list`、`create`、`remove`、`restore`。
- [x] 2.7 `src/migrations.ts`：`status()`、`plan()`。
- [x] 2.8 `src/projects.ts`：`list`、`create({name,engine,id})`；`src/apiKeys.ts`：`list`、`create(permissions)`、`revoke(id)`；`src/users.ts`：`list({limit,cursor})`、`get`、`create`、`update`、`remove`。
- [x] 2.9 `src/settings.ts`：`getSettings`、`putSettings`、`getQuota`、`listAudit({limit})`。
- [x] 2.10 `src/index.ts` 导出新分组与类型；`client.ts` 在 `SimpleBaseClient` 上挂 `kv/functions/cronJobs/triggers/logs/backups/migrations/projects/apiKeys/users/settings`。
- [x] 2.11 每个新分组在契约文件补对应 case，并登记 `jsInvocations`。

## 3. go-sdk 返回类型收敛

- [x] 3.1 `resources.go` 新增具名类型：`FunctionList`、`FunctionVersionList`、`FunctionRunResult{StatusCode,DurationMs,Version,FunctionName,Data json.RawMessage,Error string}`、`CronJob`、`CronRunList`、`LogEventList`、`LogStatsResult`、`LogRetention`、`User`、`UserList`、`Project`、`ProjectList`、`APIKeyList`、`Settings`、`QuotaSnapshot`、`AuditList`。
- [x] 3.2 逐方法改签名（函数、版本、cron、日志、用户、项目、Key、settings/quota/audit），`Raw` 保持不变作为逃生口。
- [x] 3.3 同步 `internal/sbcli`、`examples/*` 调用点；`go build ./... && go vet ./...` 必须通过。
- [x] 3.4 契约文件补 resources 全部分组的 case（约 40 条），登记 `goInvocations` 与 `jsInvocations`。

## 4. go-sdk 行为测试（不属契约文件）

- [x] 4.1 `client_test.go` 补 URL 校验矩阵：`http://user:pass@host`、`http://host/path`、`?q`、`#f`、`file://`、空 scheme；`Token` 覆盖 `APIKey`。
- [x] 4.2 `http_test.go`：`request` 空 body 返回 nil；`>32 MiB` 响应报错；非 JSON 错误体仍产出 `*APIError`；`requestStream` 非 2xx 关闭 body。
- [x] 4.3 `sql_test.go`：`Execute` 成功与 `SQL is required`；`Batch` 空语句报错、`transactional=false` 的逐项 `ErrorCode`。
- [x] 4.4 `documents_test.go`：`GetDocument`、`PatchDocument`、`BatchDocuments`、`TruncateCollection`、四个 schema 方法、`DryRunView`；集合名非法（`_x`、`1x`、超长）本地拒绝。
- [x] 4.5 `storage_test.go`：`GetSite`、`SetPublic`、`SetPublicFolder`；上传 `Content-Type` 推断矩阵（空 / 给定 / 从文件名推断）；`ExportCollection` 写满 writer。
- [x] 4.6 `backups_test.go`、`sandboxes_test.go`、`triggers_test.go`：全方法成功路径 + 至少一条错误路径；`SandboxCapabilities` 的 `Available=false` 分支。
- [x] 4.7 `go test ./packages/go-sdk -coverprofile` → `go tool cover -func` 总覆盖率 ≥ 90%。

## 5. js-sdk 行为测试

- [x] 5.1 `errors.test.ts`：`errorFromResponse` 三种体形状（嵌套 `{error:{}}`、平铺 `{code,message}`、非 JSON 文本）、`requestId` 从 header 与 body 两处取值、默认 `http_error`。
- [x] 5.2 `http.test.ts` 补：`buildQuery` 丢弃 `undefined/null`、`formData` 不覆盖 `Content-Type`、网络异常映射为 `status:0, code:'network_error'`、`204` 返回 `undefined`。
- [x] 5.3 `client.test.ts`：`database(id)` 与默认 `databaseId` 的优先级、`collection(name)` 非法名校验、`sql`/`collections` 缺 `databaseId` 抛 `database_id_required`。
- [x] 5.4 `sql.test.ts` / `collections.test.ts` / `storage.test.ts`：每个方法一条成功 + 一条错误；`collection.export()` 返回未消费的 `Response`（断言 `response.text()` 可读）。
- [x] 5.5 `yarn test` 与 `yarn typecheck` 全绿。

## 6. 文档与验收

- [x] 6.1 `packages/js-sdk/README.md` 补新增分组的最小示例；`packages/go-sdk/README.md` 说明 `Raw` 与具名方法的取舍。
- [x] 6.2 `docs/sdk/index.md` 的能力对照表按新分组更新。
- [x] 6.3 `openspec validate add-sdk-conformance-suites --strict` 通过。
- [x] 6.4 最终验证：`go test ./packages/go-sdk -cover`、`(cd packages/js-sdk && yarn test && yarn typecheck)`、`go build ./...`、`go vet ./...`。

## 附录 A：go-sdk 返回值改造调用点

0.2 的原始 `client.(...)` 模式因多数调用方变量名为 `c` / `r.c` 而未命中；补充按方法名扫描后，完整调用点如下（行号为改造前定位）：

- `internal/sbcli/commands.go:322,333`：`GetLogRetention`、`SetLogRetention`。
- `internal/sbcli/commands_admin.go:53,78,98,114,124,129,147,162`：`LogStats`、用户列表/创建/更新、项目列表、Key 列表/创建；同文件还调用 settings、quota、audit 与搜索日志。
- `internal/sbcli/commands_cron.go:42,55,72`：`ListCronJobs`、`CreateCronJob`、`UpdateCronJob`。
- `internal/sbcli/commands_function.go:15,43,56,76,83,98,118,140,158`：函数列表/创建/更新、版本列表/获取/创建、激活、试跑、调用。
- `internal/sbcli/dev_replay.go:119`：`ListProjects`，用于引擎检查。
- `internal/sbcli/dev_replay_runtime.go:47,73,118,143,181,196,213,226,334,366,389`：函数试跑、版本解析、远端函数读取/创建、版本创建/获取/激活、描述更新、cron 列表/创建/更新。
- `internal/sbcli/migrations.go:37,44`：`MigrationStatus`、`MigrationPlan`，保留具名返回值的直接转发。
- `examples/ops-assistant/server/main.go:180,191,273,295`、`examples/community/server/main.go:324,336,411,433`、`examples/iot-telemetry/server/main.go:208,219,332,354`：`ListCronJobs`、`ListFunctions`、`TriggerCronJob`；均改用 `CronJobList.Jobs` / `FunctionList.Functions`。

TS 覆盖率前置确认：`node_modules/.bin` 有 `vitest`、无 `c8`；`vitest run --coverage` 明确报告缺少 `@vitest/coverage-v8`。按 0.1 约定使用共享契约与登记表差集为空的门槛，未新增依赖。
