# Design

## 0. 现状盘点（实测，2026-12-04）

### go-sdk 覆盖率（`go test ./packages/go-sdk -coverprofile`）

| 文件 | 覆盖率 | 未覆盖方法 |
| --- | --- | --- |
| `client.go` | 100% | — |
| `databases.go` | 96.0% | — |
| `migrations.go` | 100% | — |
| `errors.go` | 89.6% | 部分分支 |
| `http.go` | 77.9% | `requestStream` 错误分支 |
| `documents.go` | 43.7% | `GetDocument`、`PatchDocument`、`BatchDocuments`、`TruncateCollection`、schema 四件套、`DryRunView` |
| `sql.go` | 59.0% | `Execute` |
| `storage.go` | 60.2% | `GetSite`、`SetPublic` |
| `resources.go` | 15.7% | 42 个方法，仅 `Raw` 与少量被间接调用 |
| `backups.go` | 0% | 全部 5 个 |
| `sandboxes.go` | 0% | 全部 8 个 |
| `triggers.go` | 0% | 全部 5 个 |
| **合计** | **54.6%** | 约 70 个方法零覆盖 |

### js-sdk 能力面（`packages/js-sdk/src/*.ts`）

已有分组：`databases`、`sql`、`collections`、`storage`、`sandboxes`。缺失分组对应 go-sdk 中已存在的 HTTP 能力：

| 缺失分组 | go-sdk 对应方法 | HTTP 根路径 |
| --- | --- | --- |
| `kv` | `KVExec` | `POST /v1/projects/:p/kv` |
| `functions` | `ListFunctions` … `InvokeFunction`（13 个） | `/v1/projects/:p/gofunctions/**`、`POST /go/:p/:name/:export` |
| `cronJobs` | `ListCronJobs` … `TriggerCronJob`（8 个） | `/v1/projects/:p/cron-jobs/**` |
| `triggers` | `ListFunctionTriggers` … `InvokeFunctionTrigger`（5 个） | `/v1/projects/:p/function-triggers/**` |
| `logs` | `SearchLogs`、`SearchLogsWindow`、`LogStats`、`GetLogRetention`、`SetLogRetention`（5 个） | `/v1/projects/:p/logs/**` |
| `backups` | `ListBackups`、`CreateBackup`、`DeleteBackup`、`RestoreBackup`（4 个） | `/v1/projects/:p/backups/**` |
| `migrations` | `MigrationStatus`、`MigrationPlan`（2 个，admin） | `/v1/projects/:p/migrations/**` |
| `projects` | `ListProjects`、`CreateProject`、`CreateProjectWithID`（3 个） | `/v1/projects` |
| `apiKeys` | `ListAPIKeys`、`CreateAPIKey`、`RevokeAPIKey`（3 个） | `/v1/projects/:p/api-keys/**` |
| `users` | `ListUsers`、`GetUser`、`CreateUser`、`UpdateUser`、`DeleteUser`（5 个） | `/v1/users/**` |
| `settings` / `audit` | `GetSettings`、`PutSettings`、`GetQuota`、`ListAudit`（4 个） | `/v1/projects/:p/{settings,quota,audit}` |

这些分组全部是薄封装，无新协议，故放入本次变更一并补齐，避免两次改动同一批文件。

## 1. go-sdk：收敛 `json.RawMessage`

现状：`resources.go` 的列表/详情方法返回 `json.RawMessage`，调用方（`internal/functionrun`、`internal/sbcli/commands_function.go`、`examples/*`）多数只做 `json.Marshal` 透传或再解一层。

方案：**新增具名类型并保留旧签名**。

| 方法 | 现在 | 改为 |
| --- | --- | --- |
| `ListFunctions` | `(json.RawMessage, error)` | `(*FunctionList, error)`，`FunctionList.Items []Function` |
| `CreateFunctionWith` / `UpdateFunction` | `(json.RawMessage, error)` | `(*Function, error)` |
| `ListFunctionVersions` | `(json.RawMessage, error)` | `(*FunctionVersionList, error)` |
| `CreateFunctionVersion` | `(json.RawMessage, error)` | `(*FunctionVersion, error)` |
| `TestFunction` / `InvokeFunction` | `(json.RawMessage, error)` | `(*FunctionRunResult, error)`，`Data json.RawMessage` 保留原始 output |
| `ListCronJobs` … `TriggerCronJob` | `(json.RawMessage, error)` | `(*CronJob, error)` / `(*CronRunList, error)` |
| `SearchLogs` / `LogStats` | `(json.RawMessage, error)` | `(*LogEventList, error)` / `(*LogStatsResult, error)` |
| `GetLogRetention` / `SetLogRetention` | `(json.RawMessage, error)` | `(*LogRetention, error)` |
| `ListUsers` / `GetUser` | `(json.RawMessage, error)` | `(*UserList, error)` / `(*User, error)` |
| `CreateUser` / `UpdateUser` | `(json.RawMessage, error)` | `(*User, error)` |
| `ListProjects` / `CreateProject*` | `(json.RawMessage, error)` | `(*ProjectList, error)` / `(*Project, error)` |
| `ListAPIKeys` | `(json.RawMessage, error)` | `(*APIKeyList, error)` |
| `GetSettings` / `PutSettings` / `GetQuota` / `ListAudit` | `(json.RawMessage, error)` | `(*Settings, error)` / `(*QuotaSnapshot, error)` / `(*AuditList, error)` |

**兼容策略**：方法名与参数不变，仅返回值从 `json.RawMessage` 变具名指针——这在 Go 里是破坏性变更。检查调用点后决定：

1. `internal/sbcli` 里只用了 `client.Raw` 与少数方法 → 直接改调用点。
2. `examples/*` 用 `Raw` → 不受影响。
3. 为保留一个「原样返回」通道，`Raw` 方法保持不动，另加 `RawJSON` 辅助（若某调用方确实想拿原文）。

若改造面超出预算，降级方案：**新增** `ListFunctionsTyped` 等并保留旧方法，旧方法标记 `// Deprecated:`。设计里优先第一种（彻底收敛），tasks 里给出调用点清单。

## 2. 共享契约用例 `packages/testdata/sdk-contract.json`

这是本变更的核心产出，也是「全面测试」的骨架。格式：

```json
{
  "version": 1,
  "cases": [
    {
      "id": "databases.list",
      "method": "GET",
      "path": "/v1/projects/{project}/databases",
      "query": { "limit": "25", "cursor": "next cursor" },
      "call": { "go": "ListDatabases(25, \"next cursor\")", "js": "databases.list({ limit: 25, cursor: 'next cursor' })" },
      "response": { "status": 200, "body": { "databases": [] } }
    }
  ]
}
```

字段约束：

- `id` 全局唯一，`<分组>.<方法>` 形式，用于两侧测试的 `t.Run` / `it` 名。
- `path` 用 `{project}` 与 `{database}` 占位，测试固定注入 `project/one`、`db/one`，从而**同时**验证路径转义（两侧都必须输出 `%2F`）。
- `query` 以字符串值书写（Go 侧 `url.Values` 与 TS 侧 `URLSearchParams` 的语义一致），值为 `null` 表示「该参数不得出现」。
- `call` 是给人读的说明，测试不解析它；真正的调用以两侧各自的表驱动代码为准，靠 `id` 对齐。
- `response.body` 为 `null` 表示 204。

新增用例的文件落点：`packages/testdata/sdk-contract.json`（不是某个模块内部），两侧通过相对路径读取——Go 测试在 `packages/go-sdk`，用 `../testdata/sdk-contract.json`；TS 测试在 `packages/js-sdk/src/__tests__`，用 `new URL('../../../testdata/sdk-contract.json', import.meta.url)`。

## 3. 两侧测试结构

### 3.1 Go：`packages/go-sdk/contract_test.go`

```go
type contractCase struct {
    ID       string                     `json:"id"`
    Method   string                     `json:"method"`
    Path     string                     `json:"path"`
    Query    map[string]*string         `json:"query"`
    Response struct{ Status int; Body json.RawMessage } `json:"response"`
}

func TestContract(t *testing.T) {
    for _, c := range loadContract(t) {
        t.Run(c.ID, func(t *testing.T) {
            call, ok := goInvocations[c.ID]  // map[string]func(context.Context, *Client) error
            if !ok { t.Fatalf("no Go invocation registered for %s", c.ID) }
            srv := httptest.NewServer(...assert method/path/query, reply c.Response...)
            defer srv.Close()
            if err := call(context.Background(), newTestClient(t, srv.URL)); err != nil { t.Fatal(err) }
        })
    }
}
```

`goInvocations` 是显式登记表：契约文件新增用例而 Go 侧没登记，测试立即失败（反向防止漏测）。TS 侧用同一思路的 `jsInvocations: Record<string, (c: SimpleBaseClient) => Promise<unknown>>`。

### 3.2 行为测试（不放进契约文件）

契约文件只管「线上协议形状」，以下用普通用例覆盖：

- go-sdk：`NewClient` 的 URL 校验矩阵（已有，补齐 `user:pass@`、`?q`、`#f`、`/path`）；`response exceeds 32 MiB`；非 JSON 错误体；`requestStream` 非 2xx；上传时 `Content-Type` 推断（已有）；`ImportCollection` 的 CSV/NDJSON 两种 content type；`ExportCollection` 写满整个 `io.Writer`。
- js-sdk：`errorFromResponse` 的三种体形状（`{error:{...}}`、平铺 `{code,message}`、非 JSON 文本）；`buildQuery` 丢弃 `undefined/null`；`requestRaw` 返回未消费的 `Response`（`export` 用例断言 body 可读）；`FormData` 分支不覆盖 `Content-Type`。

### 3.3 覆盖率门槛

- Go：`go test ./packages/go-sdk -coverprofile` → `total ≥ 90%`。
- TS：`@vitest/coverage-v8` 未安装（`npx vitest run --coverage` 报 `MISSING DEPENDENCY`）。本变更 **不新增依赖**（仓库约束），改用 Node 内置 `NODE_V8_COVERAGE` + `c8` 是否可用需确认；若不可用，则以「契约用例数 × 每个方法至少一条成功 + 一条错误路径」作为验收，不引入新 toolchain。

> 待确认项，tasks 中列为 0.1：`c8` 是否已在 `node_modules`。若不在，覆盖率用 `tests/e2e` 之外的静态清单核对（方法清单 vs 测试登记表差集为空）。

## 4. 兼容与顺序

1. 先建契约文件与两侧 `TestContract` 骨架（此时必定失败：登记表为空 → 红）。
2. 先补 js-sdk 的缺失分组，逐个把 `jsInvocations` 填满。
3. 再改 go-sdk 返回类型，同步改 `internal/sbcli` 调用点，把 `goInvocations` 填满。
4. 最后补行为测试与覆盖率收尾。

`internal/sbcli` 与 `examples/` 的编译通过是硬门槛：`go build ./...` 与 `go vet ./...`。

## 5. 风险

| 风险 | 处理 |
| --- | --- |
| 返回值类型改造波及 sbcli | tasks 里先 `rg -n "client\.(List|Get|Create|Update|Test|Invoke|Search|Log|Migration)" internal/sbcli examples` 列全调用点，再动手 |
| 契约文件与实现漂移 | 两侧登记表与实际方法双向校验：登记了但契约没有 → 失败；契约有但没登记 → 失败 |
| js-sdk 新增分组与现有 `raw.request` 语义冲突 | 新分组一律走 `http.request`，不复用 `raw`，避免错误映射分叉 |
| 覆盖率工具缺失导致门槛不可执行 | 见 §3.3 的降级口径，不新增依赖 |
