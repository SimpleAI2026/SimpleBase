# 死代码取证

> 工具：`deadcode`（需从服务入口与独立 CLI 入口各跑一次，取**交集**才算真不可达）、`staticcheck`。
> 口径：生产代码行 = 总行 − 注释行 − 空行，不含 `_test.go`（同 `scripts/loc.sh`）。

## 1. gocloudagent：13 个函数，合计 95 行（占 `gocloudagent` 的 0.9%）

| 符号 | 行 | 被谁引用 | 处理（补丁 05 / 07） |
| --- | ---: | --- | --- |
| `acp.Conn.call` | 3 | `conn_test.go` 10 处 | **挪到 `_test.go`**（保留测试缝） |
| `acp.Conn.flush` | 6 | `conn_test.go` 1 处 | 挪到 `_test.go` |
| `acp.guard.reset` | 5 | `guardrails_test.go` | 挪到 `_test.go` |
| `acp.proc.wait` | 3 | `secret_test.go` | 挪到 `_test.go` |
| `acp.Runner.Exited` | 9 | `runner_lifecycle_test.go`、`secret_test.go` | 挪到 `_test.go` |
| `agentcore.ToolCallGate.size` | 5 | `callgate_test.go` | 挪到 `_test.go` |
| `mcp.ConnectStdio`（+ `StdioOptions`、`DefaultTerminateDuration`） | 10+ | 仅 `client_test.go` 一条用例 | 删除，连同该用例 |
| `mcp.ToolName` / `sanitizeSegment` / `DisplayName` / `IsMCPToolID` | 21+15+11+3 | 仅 `naming_test.go` | 删除；`naming.go` 只保留仍被引用的 `ParseToolID` |
| `mcp.GuardDialContext` | 3 | 仅 `netguard_test.go` | 删除；测试改用 `NetPolicy{}.DialContext()` |
| `plan.PlanSchemaJSON` | 1 | 仅 `tool_test.go` | 删除；测试直接用包内常量 `planSchema` |

**不要**把这 13 个当「可全删」：其中 6 个是被大量测试使用的测试缝，正确做法是「挪进 `_test.go`」，生产行数减少、测试覆盖不变。

另有 3 处 staticcheck 生产代码小项（补丁 07）：`group/engine_state.go` 的 `transientRunCodes`（U1000，未使用的 var）、`acp/runner.go` 的冗余 `if _, ok := m[k]; ok { delete(m, k) }`（S1033）、`acp.newConn` 被忽略的 `queueSize` 形参（唯一调用方恒传 0）。

## 2. internal：23 个不可达函数，合计 190 行，其中只有 7 个可安全删除

| 类别 | 符号（行） | 处理 |
| --- | --- | --- |
| **零引用，已删（补丁 08，−63 行）** | `collection.ParseAccessExpressions`(21)、`OwnerExpression`(16)、`SortedExpressionOps`(8)+`OwnerExpressionPreview` 类型+其专属测试、`datasource.AllowAllHosts`(1)、`DenyListFor`(3)、`IsReadOnlyIntent`(8) | 删除 |
| 测试专用内存实现（约 110 行） | `objectstore.memoryFileStore.*`、`NewMemoryBlobStore`、`NewMemoryFileStore`（被 14 个测试文件使用） | **保留**：是测试夹具，删了要重写 14 个文件 |
| 3 行薄封装，测试使用 | `newRateLimiter`、`oaiRespRequest.toLLMRequest`、`AuthMiddlewareWithDelegation`、`DispatchKnown`、`functionrun.NewRunner`、`agentrun.NewServiceWithStore`、`systemdb.NewStoreForTest`（30 个测试引用） | **保留** |
| 接口方法 / 测试 | `memoryReader.ReadAt`(10)、`InProcessCLI.Run`(12) | **保留**：`ReadAt` 是 `io.ReaderAt` 实现，`deadcode` 看不到接口满足；`Run` 被 80 个测试引用 |

## 3. 未使用的测试辅助（U1000）：约 560 行，零风险，不计入 `loc.sh`

`staticcheck -checks U1000 ./internal/...` 在 `_test.go` 中报告 70 条（55 个函数、12 个类型、1 个变量、2 个字段）。补丁 10 删除全部：`internal/api/agent_kernel_helpers_test.go`（17 个声明）、`kernel_compat_test.go`（含 2 个别名与 1 个变量）、`filehttp/helpers_test.go`、`datahttp/helpers_test.go`、`agenthttp/helpers_test.go`、`functionhttp/helpers_test.go`、`handler_validation_test.go`、`system_test_helpers_test.go`、`agenthttp/agent_e2e_harness_test.go`、`agentbridge/access_test.go`、`agentbridge/failclosed_test.go`、`auth/oauth2_test.go`（2 个字段）。`gocloudagent` 另有 4 条（`testClock.set`、`fakeProfile` 及其方法、`fakeExecutor.lastInput`），在补丁 07 里。

## 4. 重复代码与 UI

| 扫描 | 结果 | 结论 |
| --- | --- | --- |
| Go 精确克隆（8 行窗口） | `gocloudagent` 0 · `godatabase` 0 · `gosandbox` 23 · `internal` 63（多为噪声） | 没有可机械合并的大块 |
| UI 精确克隆（6 行窗口） | 252 处 | 全是 `<template>` / `<script setup>` 样板，不可抽取 |
| UI 零跨文件引用的导出 | 236 个 | 几乎全是仅本文件使用的 `XxxOptions` 接口；去掉 `export` 不减行 |
| UI `types` / `converters` / `http-api` 三层镜像 | 不等价于通用 camelize | `converters/agent.ts` 用逐字段 `str/num/bool/listOf` 带默认值，通用转换会改语义 → **本轮不动** |

## 5. staticcheck 生产代码遗留（未纳入补丁，可选 Apply）

- `gosandbox/proto/codec.go`：8 处 S1021（可合并变量声明与赋值），行为等价。
- `fakellm/server.go:256`：S1000。
- 复现：`(cd gosandbox && staticcheck ./... )`、`staticcheck ./internal/... ./cmd/...`。

## 6. 复现

```bash
# 根模块
deadcode -test=false ./cmd/... > /tmp/deadcode-root.txt
python3 openspec/changes/simplify-codebase-round5/evidence/scripts/deadsyms.py . /tmp/deadcode-root.txt
# gocloudagent：两个入口取交集（命令形式为参考；结果应与本表 13 项一致，不一致以本表为准并回填差异）
(cd gocloudagent && GOWORK=off deadcode ./cmd/... > /tmp/gca-cli.txt; GOWORK=off deadcode -test=false ./... > /tmp/gca-all.txt)
# 测试里的未使用声明
CGO_ENABLED=1 staticcheck -checks U1000 ./internal/... > /tmp/u1000.txt
python3 openspec/changes/simplify-codebase-round5/evidence/scripts/testdead.py . /tmp/u1000.txt
```
