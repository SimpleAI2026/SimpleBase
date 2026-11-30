# Proposal

## Why

`docs/testreport/v1.1.5-23-g14d2283/report.md` 结论为「可发布」，但留下 3 个门禁问题：`gofmt -l` 报 4 个文件、根模块 `go test` 有 1 个长期基线失败和 1 个偶发失败。基线失败在多个已归档变更里都被记成「既有失败」一笔带过，导致 `go test ./internal/app` 从来不是绿的，真实回归会被这条红线掩盖。本变更把这三项清零，让 AGENTS.md §7「提交前自查」的门禁重新可用。

## What Changes

- **D1 gofmt 门禁**：对 `godatabase/cache/evict.go`、`godatabase/filedb/remote.go`、`godatabase/lease/lease.go`、`godatabase/registry/handle.go` 执行 `gofmt -w`（只有格式变化，没有语义变化）。
- **D2 系统库水位文件误落 `cache_dir`**（修复 `TestNewLocalStorageAppUsesSystemDatabase`）：本地模式下 `ducklake.Factory.AfterWrite` 仍会调用 `SaveLocalState(f.CacheDir, …)`，于是在 `{cache_dir}/system/dbs/{id}/catalog/` 下创建 `local-state.json`。这个水位只服务远端 catalog 同步（读方 `EnsureLocalCatalog`、`CatalogSyncer` 都只在 `Remote.Enabled` 时生效），本地模式下写它没有意义，还违反了 `project-catalog` spec「cache_dir 只放可丢弃内容」以及测试断言。修复：`AfterWrite` 仅在 `f.Remote.Enabled` 时持久化水位。
- **D3 协作用例 flaky**（`TestCollabHumanTaskReplyContinuesTurn`，错误为 `database table is locked: sys_agent_turns`）：根因在测试夹具。`openMemoryDB` 使用 `mode=memory&cache=shared`，共享缓存模式下表级锁冲突返回 `SQLITE_LOCKED`，**`busy_timeout` 对它不生效**；后台 turn 协程写入和 httptest 请求并发时就会偶发失败。生产环境系统库走 DuckLake，不经过这条路径。修复：把三份同构的测试夹具改为 `t.TempDir()` 下的文件库，加上 `_journal_mode=WAL&_busy_timeout=5000`，并保留 pin 连接语义。**不改生产代码**（报告里「给 sys_agent_turns 加 busy_timeout」的建议作用不到问题所在的位置）。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

无。D2 是让实现回到 `project-catalog`「存储身份与本地优先」既有要求，没有新增行为；D1、D3 是格式和测试夹具改动。`.openspec.yaml` 设 `skip_specs: true`。

## Impact

- 生产代码：`godatabase/ducklake/factory.go`（`AfterWrite` 加 1 个条件分支），以及 4 个 gofmt 文件。
- 测试代码：`internal/api/agenthttp/agent_e2e_harness_test.go`、`internal/api/agent_kernel_helpers_test.go`、`internal/agentrun/run_test.go` 中的 `openMemoryDB`；`godatabase/ducklake` 新增本地模式不写 `cache_dir` 的单测。
- 兼容性：远端模式行为不变；已有部署 `cache_dir` 里遗留的 `local-state.json` 是无害残留，不需要迁移（cache 本来就可以清空）。
- 不影响：公开 API、错误形状、配置结构、go.mod、锁文件、前端。
