# Design

## 0. 证据

| # | 缺陷 | 复现（2026-11-29） | 结论 |
| --- | --- | --- | --- |
| D1 | gofmt 4 个文件 | `gofmt -l $(git ls-files '*.go' \| grep -v ^examples/)` 仍输出这 4 个文件，diff 共 58 行 | 稳定复现，属未提交改动 |
| D2 | `TestNewLocalStorageAppUsesSystemDatabase` | `go test ./internal/app -run …$ -count=1` 稳定失败 `app_test.go:147: catalog must not live in cache_dir`；隔离实例 `.session_tmps/sbui/.cache/system/dbs/<id>/catalog/` 下只有 `local-state.json`，真实 `catalog.ducklake(.wal)` 在 `data/sb-admin/databases/<id>/catalog/` | 数据位置正确，只是水位文件误落到 cache |
| D3 | `TestCollabHumanTaskReplyContinuesTurn` | `-count=5`、`-count=10 -race` 均未复现；报告日志中为 `turn_store_failed: database table is locked: sys_agent_turns`，同时伴随 `httptest.Server blocked in Close` | 偶发，与全量并行负载相关 |

## 1. D2：水位文件只在远端模式落盘

### 根因

`layoutAt(dataLocal=true)` 已把 catalog/data 放到 `{data_dir}/{project}/databases/{id}/`，但水位读写函数 `ReadLocalState/SaveLocalState(cacheDir, id)` 固定用 `layoutForEngine(cacheDir, …)`，也就是 `{cacheDir}/{id}/catalog/local-state.json`。`Factory.AfterWrite` 没有区分模式，每次写入都会调用 `SaveLocalState(f.CacheDir, …)`，于是 `ensure` 不创建的 `catalog/` 目录被 `saveLocalStateAt` 的 `MkdirAll` 建了出来，测试看到目录存在就失败。

水位字段（`SnapshotID/SyncedSnapshotID/SyncedSeq/PrunedSeq`）的读方：

- `EnsureLocalCatalog`：首行 `if store == nil || !remote.Enabled { return false, nil }`
- `CatalogSyncer.syncOnce / nextManifestSeq / pruneProgress`：只在远端模式下装配（`assemble_storage.go` 中 `cfg.IsDBRemote() && Bucket != ""`）

本地模式下水位**没有任何读方**。

### 方案

```go
// AfterWrite
f.Syncer.MarkDirty(db.ID, snap)
if !f.Remote.Enabled || f.CacheDir == "" {
    return nil // 本地模式：catalog 在 data_dir，就是唯一权威副本，无需同步水位
}
...SaveLocalState(f.CacheDir, …)
```

### 备选（不采用）

| 方案 | 不采用的原因 |
| --- | --- |
| 改测试断言为「catalog 文件不存在」而不是「目录不存在」 | 掩盖问题：cache 中仍会持续产生无用文件，违背 spec 中 cache 只放可丢弃内容的精神 |
| 本地模式把水位挪到 `data_dir` | 没有读方，属于过度设计 |
| `ReadLocalState/SaveLocalState` 改签名接收 `Layout` | 影响 4 个调用点和 syncer 测试，超出最小修复范围 |

### 验证

- 新增 `godatabase/ducklake` 单测 `TestAfterWriteLocalModeSkipsCacheState`：`Factory{CacheDir: tmp, Remote: {Enabled:false}}`，执行 `AfterWrite` 后 `{tmp}/{id}` 不存在。
- 原测试 `TestFactoryAfterWriteWithLake`（CacheDir 为空）不受影响；远端水位测试（`catalog_syncer_test.go` 等）全部通过。
- `go test ./internal/app` 全绿。

## 2. D3：测试夹具从共享缓存内存库改为 WAL 文件库

### 根因

`openMemoryDB` 使用 `file:sbtestN?mode=memory&cache=shared`。SQLite 共享缓存下，连接间冲突是**表级锁**，返回 `SQLITE_LOCKED (6)`，不是 `SQLITE_BUSY`；`busy_timeout` 只处理 BUSY，所以没有任何重试。协作轮次在后台 goroutine 写 `sys_agent_turns`，测试主协程同时调用 `ListAgentTasks` / 轮询 `lastTurn` 读同一张表，碰巧重叠时就直接失败，`group/engine_exec.go` 随后把它记成 `turn_store_failed`。

### 方案

```go
func openMemoryDB(t *testing.T) *sql.DB {
    dsn := "file:" + filepath.Join(t.TempDir(), "sys.db") + "?_journal_mode=WAL&_busy_timeout=5000&_txlock=immediate"
    ...保留 SetMaxIdleConns 与 pin 连接
}
```

- WAL：读写并发互不阻塞；写写冲突返回 BUSY，由 `busy_timeout` 等待。
- `_txlock=immediate`：事务开始即拿写锁，避免 deferred 事务升级时出现死锁型 BUSY。
- 函数名保留 `openMemoryDB`，注释更新为「测试独占临时库」，调用方零改动。
- 三份同构副本（`agenthttp`、`api`、`agentrun`）一起改，避免同类 flaky 在别处复发。

### 备选（不采用）

| 方案 | 不采用的原因 |
| --- | --- |
| 生产系统库写入加重试 / busy_timeout | 生产走 DuckLake（已有 `RetryOnConflict` 与 `writeGate`），这个错误只在测试驱动出现 |
| `SetMaxOpenConns(1)` | 流式 run 长时间占用连接时，轮询读会被饿死（原注释已说明为什么需要多连接） |
| 测试里给 `waitCollabTurnStatus` 加重试 | turn 已经被标成 failed，重试无法恢复 |

### 验证

- `CGO_ENABLED=1 go test ./internal/api/agenthttp -run TestCollab -count=30 -race` 0 失败。
- 在 CPU 受限条件下复跑：`GOMAXPROCS=2 go test ./internal/api/agenthttp -count=3`（模拟全量并行负载）0 失败。
- `go test ./internal/api/... ./internal/agentrun/` 全绿，耗时与基线相比变化不超过 ±20%。

## 3. D1：gofmt

`gofmt -w` 4 个文件；`gofmt -l` 为空。这些文件属于 `add-godatabase-runtime-refactor` 的未提交改动，本变更只做格式化，不碰语义。

## 4. 风险

- D2：如果有未知调用方依赖本地模式下的 `{cacheDir}/{id}/catalog/local-state.json`，会读到零值。已全仓检索 `ReadLocalState`，4 个调用点都只在远端路径上，风险低。
- D3：文件库比内存库多了磁盘 I/O；临时目录在 tmpfs/APFS 上，影响可以忽略，验收时对比包耗时。
