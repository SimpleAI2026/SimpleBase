# evidence

本目录是 `simplify-codebase-round5` 的取证产物。**除 `patches/11-*` 外，补丁都是从验证副本对真实工作树 `diff -u` 生成，并在干净快照上应用后与副本逐字节比对（0 差异）。**

## 补丁

| 补丁 | 文件数 | 验证命令（见 `../tasks.md` 对应任务） |
| --- | ---: | --- |
| `01-perfbench-profile-hook` | 1 | `go build/vet ./cmd/perfbench` |
| `02-read-caches` | 10 | `go test ./internal/systemdb ./internal/collection/... ./internal/catalog -race` |
| `03-write-conflict-retry` | 6 | `(cd godatabase && go test . ./registry -race)`、`go test ./internal/api/httpkit` |
| `04-gca-idleclock-stale-timer` | 2 | `(cd gocloudagent && go test ./cloudagent -run TestIdleClock -race -count=3)` |
| `05-gca-netguard-ranges-and-dead-dial` | 2 | `(cd gocloudagent && go test ./mcp -race)`、`go test ./internal/agentbridge` |
| `06-gca-group-execute-recover` | 2 | `(cd gocloudagent && go test ./group -race)` |
| `07-gca-dead-code-and-small-apply` | 21 | `(cd gocloudagent && go vet ./... && go test ./... -race)`、`staticcheck ./...` |
| `08-internal-dead-code` | 5 | `go test ./internal/collection/... ./internal/datasource/...` |
| `09-internal-small-apply` | 3 | `go test ./internal/api/httpkit ./internal/api/iamhttp ./internal/agentbridge` |
| `10-internal-unused-test-helpers` | 12 | `go vet ./internal/...`、`staticcheck -checks U1000 ./internal/...` |
| `11-docs-write-conflict` | 2 | `git diff --stat docs/` |

应用：`scripts/apply-patches.sh --check | --apply [NN…] | --reverse [NN…]`（在仓库根执行）。

## 补丁失败（`--check` 报 `FAIL`）

目标文件已和取证时不同。**不要手改补丁。** 报告冲突文件与补丁号，跳过该补丁。若用户要求重新生成：在新工作树上 `git apply` 能过的补丁先应用；失败的那一组，按 `design.md` 的对应决策手工重做，重新跑该组验证命令，再用 `scripts/mkpatches.py <真实仓库> <验证副本> <输出目录>` 生成。

## 其他

- `perf.md` / `dead-symbols.md` / `findings.md`：数字与结论的出处。
- `perf/`：原始报告（`baseline-*`、`after-run1-*`、`after-run2-*`）与基线 CPU profile（`go tool pprof -top -cum perf/baseline-cpu.pprof`）。
- `scripts/deldecl.go.txt` 以 `.go.txt` 存放，避免被仓库的 `go build ./...` 当作一个 `main` 包；用法见文件头。
- 环境：darwin/arm64，14 核，go1.26.1，DuckDB v1.5.5；绝对数字随机器变化，验收看同机前后倍数。
