## Why

两个 SDK 的覆盖面与测试强度不对等：

- **能力缺口**：`packages/js-sdk` 只覆盖数据库、集合、SQL、对象存储与云沙盒，云函数、定时任务、触发器、日志、备份、迁移、KV、用户与项目/Key 只能靠调用方手写 `raw.request`。`packages/go-sdk` 有这些能力，但一半以上方法直接返回 `json.RawMessage`，调用方仍需自己解一层。
- **测试缺口**：`packages/go-sdk` 当前行覆盖率 54.6%，`backups.go`、`sandboxes.go`、`triggers.go` 与 `resources.go`（42 个方法）均为 0%；`packages/js-sdk` 仅有 12 个用例，`collections.list/get/update/patch/batch/remove/truncate/schema`、`sql.*`、`storage.getSite/setPublic`、`sandboxes.files.*` 都无断言。
- 两侧对同一 HTTP 接口的路径编码、查询参数、错误映射缺少可对照的验证，改一个 SDK 无法发现另一个已经跑偏。

## What Changes

- **补齐 js-sdk 能力面**：新增 `functions`、`cronJobs`、`triggers`、`logs`、`backups`、`migrations`、`kv`、`projects`/`apiKeys`/`users` 分组，与 go-sdk 的 HTTP 面一一对应；`collection`、`storage`、`sandboxes` 补上缺失断言的分支。
- **收敛 go-sdk 返回类型**：把 `resources.go` 中返回 `json.RawMessage` 的列表/详情方法改为具名结构体，保留 `Raw` 作为逃生口。
- **建立一致性测试套件**：两侧各有一套表驱动的「方法 → 期望 method/path/query/body」用例，共享同一张用例清单 `packages/testdata/sdk-contract.json`，分别由 Go 与 TypeScript 测试读取；任何一侧路径或参数变化都会同时失败。
- **补足行为测试**：Go 侧用 `httptest` 覆盖每个方法成功路径、非 2xx 映射、参数校验与流式读写；TS 侧用注入 `fetch` 覆盖相同矩阵，并补 `SimpleBaseError` 分支。
- 覆盖率门槛写入 `tasks.md`：`packages/go-sdk` ≥ 90%、`packages/js-sdk/src` ≥ 90%（语句），不达标不放行。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `dev-experience`：把「SDK 错误与安全提示」扩写为「SDK 一致性与测试门槛」，明确两侧方法面、错误形状、共享契约用例与覆盖率要求。

## Impact

影响 `packages/go-sdk`（新增具名类型、测试文件）与 `packages/js-sdk/src`（新增分组模块、测试文件）；不改动任何 HTTP 路由、错误形状或 SSE 帧格式，不新增第三方依赖（TS 侧仍只用 `vitest`，Go 侧只用 `net/http/httptest`）。`internal/sbcli` 与 `examples/*` 依赖 go-sdk 的现有签名，改动需保持向后兼容。
