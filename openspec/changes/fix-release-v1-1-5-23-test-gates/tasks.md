# Tasks

## 1. D1 gofmt 门禁

- [x] 1.1 `gofmt -w godatabase/cache/evict.go godatabase/filedb/remote.go godatabase/lease/lease.go godatabase/registry/handle.go`；验证 `gofmt -l $(git ls-files '*.go' | grep -v '^examples/')` 输出为空，`(cd godatabase && GOWORK=off go build ./... && GOWORK=off go vet ./...)` 通过。

## 2. D2 系统库水位文件不落 cache_dir

- [x] 2.1 先写失败测试：`godatabase/ducklake` 新增 `TestAfterWriteLocalModeSkipsCacheState`（本地模式 `AfterWrite` 后 `{CacheDir}/{id}` 不存在）；确认修复前失败。
- [x] 2.2 修改 `godatabase/ducklake/factory.go` 中的 `AfterWrite`：`MarkDirty` 后若 `!f.Remote.Enabled || f.CacheDir == ""` 直接返回；更新函数注释说明「水位只服务远端同步」。
- [x] 2.3 验证：`(cd godatabase && GOWORK=off go test ./ducklake/... ./filedb/... ./registry/...)` 全绿；`CGO_ENABLED=1 go test ./internal/app -count=1` 全绿（含 `TestNewLocalStorageAppUsesSystemDatabase`）。
- [x] 2.4 回归：`tests/e2e/lib/fixtures.sh up --fresh` 后 `find .session_tmps/sbui/.cache/system -name local-state.json` 为空，`tests/e2e/run.sh --only 05-databases,00-global` 全过。

## 3. D3 协作用例 flaky

- [x] 3.1 将 `internal/api/agenthttp/agent_e2e_harness_test.go`、`internal/api/agent_kernel_helpers_test.go`、`internal/agentrun/run_test.go` 中的 `openMemoryDB` 改为 `t.TempDir()` 文件库 + `_journal_mode=WAL&_busy_timeout=5000&_txlock=immediate`，保留 pin 连接与 `SetMaxIdleConns`，更新注释。
- [x] 3.2 验证稳定性：`CGO_ENABLED=1 go test ./internal/api/agenthttp -run TestCollab -count=30 -race` 0 失败；`GOMAXPROCS=2 CGO_ENABLED=1 go test ./internal/api/agenthttp -count=3` 0 失败。
- [x] 3.3 验证无回归：`CGO_ENABLED=1 go test -race ./internal/agentrun/ ./internal/api/...` 全绿，记录包耗时并与修复前对比（±20% 内）。

## 3b. 修复期间新发现

- [x] 3.4 `godatabase/registry` `TestAcquire_MaxOpenEvictsIdleHandle` 偶发（200 次失败 22 次）：两次连续 `Release` 刷新 `lastUsed` 同一时间戳 → LRU 退化为 map 随机序；测试中两次 `Release` 间隔 2ms；验证 `-count=500` 0 失败。

## 4. 收口

- [x] 4.1 全量门禁：`gofmt -l` 空；`CGO_ENABLED=1 go build ./internal/... ./cmd/... && go vet …`；`go test ./internal/app -run TestArchitectureGate`；`CGO_ENABLED=1 go test ./... -timeout 900s` **0 FAIL**（不再有「既有基线失败」）。实测：gofmt 空、build+vet 通过、根模块 42 个包全部 ok；godatabase 独立模块 `ducklake`（80 PASS，359s）/`filedb`/`registry` 全部 ok。包耗时：agentrun 1.3s、api 35.6s、agenthttp 102.9s（基线 105.1s），无劣化。
- [x] 4.2 更新 `docs/testreport/v1.1.5-23-g14d2283/report.md`「缺陷清单」：3 项标注「已修复（fix-release-v1-1-5-23-test-gates）」并附验证命令。
- [x] 4.3 `openspec validate fix-release-v1-1-5-23-test-gates --strict` 通过；`git diff --stat` 只涉及上述 4 个 gofmt 文件、`factory.go`、新增单测、3 个测试夹具与报告文档（另含 3.4 的 `registry_test.go`）。
- [ ] 4.4 `openspec archive fix-release-v1-1-5-23-test-gates`（`skip_specs: true`）。
