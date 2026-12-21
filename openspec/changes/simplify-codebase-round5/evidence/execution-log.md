# 执行记录（apply 阶段，按实际发生写，不事后美化）

## T0 预检（2026-12-19，darwin/arm64，go1.26.1）

- **T0.1** 工作树 579 个未提交条目（第 4 轮遗留 + 本变更目录），分支 `main`，HEAD `44215816`。用户明确要求实现，未要求先提交；本轮**不替用户提交**，改为在应用补丁前把全部补丁目标文件（59 个已存在文件）拷到 `/tmp/r5/pre-apply/` 作为回退快照；主回退手段仍是 `apply-patches.sh --reverse NN`。
- **T0.2** 行数基线：`internal 60238`、`gocloudagent 10711`、`godatabase 9509`、`gosandbox 13488`、`gofunction 7113`、`ui/src 45886`（与取证时完全一致）。
- **T0.3** `apply-patches.sh --check`：11 个补丁全部 `ok`。
- **T0.4** 基线性能（`perfbench -suite db -c 8 -n 300`，本次执行前实测，8 个用例 `err=0`）：

  | 用例 | rps | p95 (ms) |
  | --- | ---: | ---: |
  | DB-INSERT | 2,462 | 4.23 |
  | DB-SELECT | 2,467 | 4.60 |
  | DB-UPDATE | 2,603 | 3.92 |
  | DB-DELETE | 1,374 | 7.29 |
  | DB-BATCH | 1,984 | 5.00 |
  | DB-DOC-CREATE | 106 | 80.19 |
  | DB-DOC-LIST | 221 | 38.96 |
  | DB-DOC-UPDATE-DELETE（样本/s，每样本 4 请求） | 30.5 | 67.62 |

- **T0.5** 基线通过：`go build/vet ./internal/... ./cmd/...`、`TestArchitectureGate`、`TestKernelResidueFiles`、`gocloudagent` 全部包。
- **T0.6** 注释保护基线（开工前就被判孤儿注释删除的文件，共 7 个）：`gocloudagent/acp/conn.go`、`acp/protocol.go`、`acp/runner.go`、`group/engine_exec.go`、`group/engine_state.go`、`internal/api/llmhttp/oai_responses.go`、`internal/systemdb/agent_threads.go`。注意其中 4 个与本变更的补丁目标重叠（`conn.go`、`runner.go`、`engine_exec.go`、`engine_state.go`）：这些文件在 T4.3 里会被基线整体跳过，所以它们在本变更里的注释删除要靠 `git diff` 人工核对（取证时在模拟仓库上只报出 4 个文件、每处都是随已删代码一起删的注释）。

## T2.5 性能验收（补丁 01+02+03 应用后，同机同命令，两次运行；基线为上面 T0.4）

| 用例 | 基线 rps | 优化后 run1 / run2 | 倍数（run1 / run2） | 错误数 |
| --- | ---: | ---: | ---: | ---: |
| DB-INSERT | 2462.1 | 11571 / 11523 | ×4.7 / ×4.7 | 0 → 0 / 0 |
| DB-SELECT | 2466.8 | 22702 / 22699 | ×9.2 / ×9.2 | 0 → 0 / 0 |
| DB-UPDATE | 2602.9 | 13751 / 13746 | ×5.3 / ×5.3 | 0 → 0 / 0 |
| DB-DELETE | 1374.2 | 6861 / 5916 | ×5.0 / ×4.3 | 0 → 0 / 0 |
| DB-BATCH | 1983.8 | 4185 / 4194 | ×2.1 / ×2.1 | 0 → 0 / 0 |
| DB-DOC-CREATE | 106.2 | 9754 / 9798 | ×91.8 / ×92.2 | 0 → 0 / 0 |
| DB-DOC-LIST | 221.2 | 7804 / 7908 | ×35.3 / ×35.7 | 0 → 0 / 0 |
| DB-DOC-UPDATE-DELETE | 30.5 | 2835 / 2761 | ×93.0 / ×90.5 | 0 → 0 / 0 |

阈值（`tasks.md` T2.5）：文档三项 ≥10×、`DB-SELECT/INSERT/UPDATE/DELETE` ≥3×、`DB-BATCH` ≥1.5×、全部 `err=0`。**全部满足。**

## 应用补丁（11 个全部 `applied`）与验收

- 顺序：04、06 → 05（决策 A）→ 01、03 → 02、11 → 07 → 08、09 → 10。每步在应用后立即跑该任务的验证命令，全部通过。
- **T1.1 突变验证**：把 `runclock.go` 临时还原成快照里的补丁前版本，`TestIdleClockStaleTimerIgnoredAfterRearm` 失败（`stale timer fired right after re-arm`）；恢复后通过。
- **T1.3**：选了默认 A（拦 `100.64.0.0/10` 等）。这是唯一的产品决策点，随时可用 `apply-patches.sh --reverse 05` 退回。
- **T4.1** 全部通过：`gofmt -l` 无输出；`go build/vet ./internal/... ./cmd/...`；`TestArchitectureGate`、`TestKernelResidueFiles`；根模块 `go test ./...` 全绿；`-race ./internal/agentrun/ ./internal/api/ ./internal/app/`；`gocloudagent` `-race` 全绿；`godatabase` 根包与 `registry` 全绿；`godatabase/ducklake` 的 `-run 'Conflict|IsTransaction|WriteGate'` 通过（整包仍依赖联网下载 `ducklake` 扩展，未跑）。`internal/app/testdata/arch-baseline.txt` 没有改动。
- **T4.2** `./scripts/loc.sh`：`internal 60238→60309（+71）`、`gocloudagent 10711→10627（−84）`、`godatabase 9509→9553（+44）`，其余不变；`loc.sh` 范围内净 **+31 行**。
  - **更正**：规划阶段文档里写的 `godatabase +32`、净 `+19` 是在「非事务批处理不重放」修复（`runBatch`，约 +12 行）之前量的，已改成 `+44` / `+31`；补丁 02 的生产行数也从 +97 更正为 +135（含容量上限与失效保护）。
- **T4.3** 注释保护：开工基线 7 个文件；补丁后（不带基线运行）**新增报出 2 个**：`gocloudagent/mcp/client.go`（`StdioOptions.Command` 字段注释的尾行，随已删类型一起删）与 `gocloudagent/mcp/naming.go`（`ToolName` 的说明，随已删函数一起删）。`gocloudagent/group/engine_state.go`（`transientRunCodes` 的说明）本来就在开工基线里，所以它在本变更里的注释删除不会被脚本单独验证，靠 `git diff` 人工核对过。`internal/api/httpkit/sse.go` 在模拟仓库里被报出，在真实工作树里没有被报出，仍按 tasks 的清单加进了基线（无害，只是多豁免一个文件）。把这 4 个文件并入基线后 `comment_guard.sh` 退出 0。
- **清理**：`go build ./cmd/perfbench`（不带 `-o`）在仓库根留下了 129 MB 的 `perfbench` 二进制（未被 gitignore），已删除，并把 T2.1 的验证命令改成 `-o /dev/null`。
- **未执行**：T5.1（`openspec archive`，会把 delta spec 合入 `openspec/specs/` 并移动变更目录，等你确认）；`tasks.md` §6 的需批准项。
