# 性能取证：文档写路径与 SQL 路径

> 全部数字来自本机实测（darwin/arm64，14 核，go1.26.1，`perfbench -suite db -c 8 -n 300`，warmup 50）。
> 原始报告在 `perf/`：`baseline-report_db_c8_n300.json`（优化前）、`after-run1-…` / `after-run2-…`（优化后两次独立运行）。
> 机器不同则绝对值不同：验收看**同机前后倍数**与**错误数**，不看绝对值。

## 1. 前后对比

| 用例 | 基线 rps | 基线 p95 (ms) | 优化后 rps（两次） | 优化后 p95 (ms) | 倍数 | 错误数 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| DB-SELECT | 2,566 | 4.27 | 22,587 / 23,003 | 0.49 | ×8.9 | 0 → 0 / 0 |
| DB-INSERT | 2,254 | 5.73 | 11,385 / 11,436 | 0.99 | ×5.1 | 0 → 0 / 0 |
| DB-UPDATE | 2,645 | 3.87 | 13,209 / 13,566 | 0.90 | ×5.1 | 0 → 0 / 0 |
| DB-DELETE | 1,359 | 7.54 | 6,882 / 6,490 | 1.57 | ×4.9 | 0 → 0 / 0 |
| DB-BATCH | 2,083 | 4.83 | 4,309 / 4,064 | 2.41 | ×2.0 | 0 → 0 / 0 |
| DB-DOC-CREATE | 106 | 78.89 | 10,021 / 9,625 | 1.14 | ×92 | 0 → 0 / 0 |
| DB-DOC-LIST | 220 | 38.84 | 7,666 / 7,908 | 1.42 | ×35 | 0 → 0 / 0 |
| DB-DOC-UPDATE-DELETE（样本/s，每样本 4 请求） | 31 | 266.52 | 2,891 / 2,746 | 4.08 | ×92 | 0 → 0 / 0 |

上表的「优化后」是应用补丁 `02` + `03` 之后的结果（**02 必须与 03 同时应用**，见 §4）。

## 2. 基线归因

**SQL 路径**（`DB-SELECT/INSERT/UPDATE/DELETE`）：服务端阶段计时显示 `catalog_lookup` 占 83%–94%（`DB-BATCH` 62%），`db_exec` 只占 5%–37%。慢的不是用户库，而是每个请求都要读一次系统库里的项目记录。

**文档路径**（`DB-DOC-*`）：处理器没有阶段打点，阶段计时 100% 落在 `unattributed`。改用 CPU profile（`perf/baseline-cpu.pprof`，`go tool pprof -top -cum`）归因：**91% 的 CPU 在 DuckLake `QueryContext`**，来自每个文档请求 4 次未缓存的系统库查询：

| 调用点 | CPU 占比 | 修复 |
| --- | ---: | --- |
| `collection.Repository.Get`（集合 schema；找不到时没有缓存） | 50.9% | 负缓存（补丁 02，TTL 5 s，条目数上限 1024） |
| `systemdb.GetProjectSetting`（`loadAccessRule`，行级规则） | 17.0% | 5 s 读缓存 + 写后失效（补丁 02） |
| `systemdb.ListFunctionTriggers`（`DataHandler.publish`） | 15.6% | 5 s 读缓存 + 写/改/归档后失效（补丁 02） |
| `catalog.sqlRepository.GetProject`（`ResolveProjectStorage ← GetDatabase ← acquireDatabase`） | 11.5% | 5 s 读缓存（补丁 02；同时解释了 SQL 路径的 `catalog_lookup`） |

优化后 SQL 路径的 `catalog_lookup` 降到 0.1%–0.5%，`db_exec` 升到 87%–97%，即瓶颈回到用户库本身。

## 3. 被证伪的假设（不要再做）

初版方案假设「`ensureCollection` 每次写入都执行 `CREATE TABLE IF NOT EXISTS` + 探测，缓存它能带来大提升」。**实测推翻**：独立 DuckDB 微基准（`INSERT` ≈ 140 µs，`ensureCollection` 的两条语句合计 ≈ 93 µs）对比 `DB-DOC-CREATE` 的 9.3 ms/请求，`ensureCollection` 只占约 1%。`checkUnique` 的 `json_extract` 全表扫描在 1k / 10k / 100k 行下为 252 µs / 575 µs / 3.57 ms，同样不是当前瓶颈。**不要为这两处加缓存**；它们只在大表上才需要评估，届时另开变更。

## 4. 为什么 02 必须带 03：基线「0 个错误」是慢出来的

只应用 02 时，`DB-DOC-UPDATE-DELETE` 出现 14–22 个 HTTP 500，原始错误是 DuckDB 的 `TransactionContext Error: Conflict on update!`（18 次）与 `Conflict on tuple deletion!`（3 次）。基线之所以 0 错误，只是因为太慢、并发写同一行的窗口太小。这是**已存在的缺陷 BUG-DATA-01**：`godatabase.IsTransactionConflict` 只认 DuckLake 的 `Transaction conflict` 措辞，`registry.Handle.Execute/Batch` 又没有重放，所以引擎原生的冲突文案直接以 500 `internal_error` 暴露。补丁 03 修它；03 之后三次独立运行均 0 错误。

## 5. 复现命令

```bash
# 构建（应用补丁 01 之后可用 PERFBENCH_PROFILE_DIR 产出 cpu/block/mutex profile）
CGO_ENABLED=1 go build -o /tmp/perfbench ./cmd/perfbench
cd /tmp && CGO_ENABLED=1 ./perfbench -suite db -c 8 -n 300 -out /tmp/perf-run1
PERFBENCH_PROFILE_DIR=/tmp/prof CGO_ENABLED=1 ./perfbench -suite db -c 8 -n 300 -out /tmp/perf-prof
go tool pprof -top -cum /tmp/prof/cpu.pprof | head -40
```

`perfbench` 没有按用例过滤的开关，`-suite db` 会跑全部 8 个用例；产物目录用 `-out` 指到仓库外。
