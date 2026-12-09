# SimpleBase Go SDK

标准库实现的项目级 HTTP 客户端，位于仓库根模块的 `packages/go-sdk`；不包含独立 `go.mod`，目前不作为独立模块发布。使用 Go 1.25+，从仓库内导入：

```go
import gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
```

```go
client, err := gosdk.NewClient(gosdk.Options{
    URL: "http://127.0.0.1:8080", APIKey: os.Getenv("SIMPLEBASE_API_KEY"),
    ProjectID: os.Getenv("SIMPLEBASE_PROJECT_ID"),
})
if err != nil { log.Fatal(err) }
ctx := context.Background()
list, err := client.ListDatabases(ctx, 50, "")
if err != nil { log.Fatal(err) }
if len(list.Databases) == 0 { log.Fatal("create a user database first") }
result, err := client.Database(list.Databases[0].ID).Query(ctx, "SELECT ? AS answer", []any{42}, 0)
if err != nil { log.Fatal(err) }
fmt.Println(result.Columns, result.Rows)
```

示例依次需要导入标准库 `context`、`fmt`、`log`、`os`。提供数据库列表/创建/获取/删除，数据库级 SQL 与文档集合 CRUD，以及项目级对象存储的列表、上传、删除与预签名。文档查询使用 `ListDocumentsWithOptions`；另有 `GetDocument`、`PatchDocument`、`BatchDocuments`、`TruncateCollection`、Schema 管理和项目备份 `List/Create/Delete/RestoreBackup`。所有方法接受 `context.Context`；可通过 `Options.HTTPClient` 注入自定义 HTTP 客户端。上传接收 `io.Reader` 并流式构造 multipart 请求；调用方负责关闭自己提供的文件或其他资源。集合 `ImportCollection` 同样接收 Reader，`ExportCollection` 直接写入调用方的 Writer。另有 `DryRunView`、事件触发器 CRUD/调用与 admin 项目 `MigrationStatus/MigrationPlan`。

## 具名返回类型与 Raw

函数、版本、定时任务、日志、用户、项目、API Key、设置、配额与审计等常规业务方法返回 `*FunctionList`、`*CronJobList`、`*LogEventList` 等具名类型，调用方应优先使用这些类型，避免重复解析 `json.RawMessage`。`InvokeFunction` 把 `/go` 的原始函数返回值放在 `FunctionRunResult.Data` 中；调试 `TestFunction` 则解析完整试跑信封。

只有服务端新增了 SDK 尚未封装的能力、或调用方确实需要自行处理原始 JSON 时，才使用显式的 `Raw(ctx, method, path, query, body)` 逃生口。`Raw` 不参与具名类型约束，调用方需要自行负责解码与兼容。

HTTP 非 2xx 错误可通过 `errors.As(err, &apiErr)` 提取 `*gosdk.APIError`（`Status`、`Code`、`Message`、`RequestID`）；事务批处理即使 HTTP 200 仍可能在 `BatchResult.Error` 返回回滚信息，非事务批处理逐项检查 `ErrorCode`。不要把长期 API Key 放在客户端代码或日志中。公共用法见 `docs/sdk/go-*.md`。

云沙盒 e2e 示例：

```go
result, err := client.RunSandbox(ctx, gosdk.SandboxRunInput{
    Files: []gosdk.SandboxRunFile{{Path: "/workspace/test.py", Content: "print('ok')\n"}},
    SandboxExecInput: gosdk.SandboxExecInput{Command: "python3 test.py"},
})
if err != nil { log.Fatal(err) }
if result.TimedOut || result.ExitCode != 0 { log.Fatal(result.Stderr) }
```

`run` 同步执行，默认自动清理临时沙盒。完整接口见 [`docs/automation/sandbox-e2e.md`](../../docs/automation/sandbox-e2e.md)。

## 终端用户 OAuth2

```go
methods, err := client.EndUsers().AuthMethods(ctx)
session, err := client.EndUsers().ExchangeOAuth2(ctx, "<LOGIN_CODE>", "<STATE>")
me, err := client.EndUsers().Me(ctx, session.Token)
endUserClient, err := client.WithEndUserToken(session.Token)
doc, err := endUserClient.Database("db-id").InsertDocument(ctx, "Notes", gosdk.Document{
    "title": "only visible to its owner",
})
```

`EndUsers().ListOAuthProviders` 与 `UpdateOAuthProvider` 使用项目管理员凭据读取配置或更新非 secret 字段。provider client secret 只在服务端控制台写入，不进入 SDK 配置、示例或日志。终端用户 token 仅用于六个集合文档路由；过期后需重新登录，SDK 不自动刷新。

验证：`go test ./packages/go-sdk`。
