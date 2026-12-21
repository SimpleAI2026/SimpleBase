# Tasks

> **执行者必读（弱模型也能照做）**
>
> 1. 本变更的全部代码改动已经写成 **11 个经验证的补丁**，在 `evidence/patches/`。**不要自己重写这些改动，也不要手改补丁**：用 `evidence/scripts/apply-patches.sh` 应用，用每个任务里列出的命令验证。
> 2. 每个任务四段：**做什么 → 验证命令 → 期望结果 → 失败怎么办**。验证命令的期望结果没出现，就是失败；失败时按「失败怎么办」处理，**不要继续下一个任务**。
> 3. 所有命令在仓库根（`SimpleBase/`）执行。`$CHG` 表示 `openspec/changes/simplify-codebase-round5`。
> 4. 禁止事项（任何任务都适用）：不改 `go.mod` / `go.sum` / `package.json` / 锁文件；不新增依赖；不删注释与既有断言来凑数字；不在 `internal/app/testdata/arch-baseline.txt` 里调高任何数；不 `git commit`、不 `git push`（提交由用户决定）。
> 5. 补丁彼此**文件不相交**，但有一条**语义依赖：`02` 必须与 `03` 一起应用**（只加缓存会放大并发写冲突，把 500 暴露出来，见 `evidence/perf.md` §4）。
> 6. 本变更**不承诺** −10%~−20% 代码行。可证实的生产代码净变化约 **+31 行**（缓存与重放新增，死代码删除），收益在缺陷修复与 **×5~×92 的吞吐提升**，见 `proposal.md`「目标核算」。

## 0. 预检（只读）

- [x] **T0.1　工作树状态**
  - 做什么：`git status --short | wc -l`，记录数字。工作树里有第 4 轮遗留的未提交改动（取证时 578 个文件）；补丁是按这份工作树生成的。
  - 期望：命令成功。**请用户先自行提交或 stash 第 4 轮改动**，这样本轮任何一步都能 `git apply -R` 或 `git checkout` 回退。用户明确说「不用提交」时才继续。
  - 失败怎么办：无。
- [x] **T0.2　基线行数**
  - 做什么：`./scripts/loc.sh | sed -n 1,9p`，把 `internal`、`gocloudagent`、`godatabase`、`ui/src` 的「代码」列抄进 PR 描述。
  - 期望（取证时）：`internal 60238`、`gocloudagent 10711`、`godatabase 9509`、`gosandbox 13488`、`gofunction 7113`、`ui/src 45886`。数字不同说明代码已变，**照抄你看到的**，后面「期望增减」按差值核对。
- [x] **T0.3　补丁可应用性**
  - 验证：`$CHG/evidence/scripts/apply-patches.sh --check`
  - 期望：11 行全是 `ok`。
  - 失败怎么办：某个补丁 `FAIL` ＝ 目标文件与取证时不同。**不要手改补丁**；用 `git diff --stat <文件>` 看是谁改了，把冲突文件和补丁号报告给用户，**跳过这个补丁及其验证任务**，继续其余补丁。
- [x] **T0.4　基线性能（同一台机器、改动之前）**
  - 验证：
    ```bash
    CGO_ENABLED=1 go build -o /tmp/perfbench-before ./cmd/perfbench
    (cd /tmp && CGO_ENABLED=1 ./perfbench-before -suite db -c 8 -n 300 -out /tmp/perf-before)
    ```
  - 期望：8 个用例都跑完，`err=0`。把每个用例的 `rps` 记下来（T2.5 要对比）。取证机上 `DB-DOC-CREATE` 约 106 rps。
- [x] **T0.5　基线测试**
  - 验证：
    ```bash
    CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...
    go test ./internal/app -run TestArchitectureGate -count=1
    go test ./internal/api -run TestKernelResidueFiles -count=1
    (cd gocloudagent && GOWORK=off go test ./... -count=1)
    ```
  - 期望：全部通过。
  - 失败怎么办：基线就红 ＝ 与本变更无关，**先报告用户**，不要往下做。另：`(cd godatabase && GOWORK=off go test ./ducklake/...)` 在没有网络时会因为下载 DuckDB 的 `ducklake` 扩展失败（报错含 `Could not establish connection`），那是环境问题；取证时只在副本里验证了 `-run 'Conflict|IsTransaction|WriteGate'` 通过，**整包基线未在原仓库上对照**，请在有网络的机器上跑整包确认。

- [x] **T0.6　注释保护基线**
  - 做什么：`./scripts/comment_guard.sh > /tmp/guard-before.txt 2>&1; sed -n 's/^孤儿注释删除 \([^（]*\)（.*/\1/p' /tmp/guard-before.txt | sort -u > /tmp/guard-baseline.txt; wc -l < /tmp/guard-baseline.txt`（注意文件名后面跟的是全角括号，不能用 `awk '{print $2}'`）
  - 期望：命令成功；`/tmp/guard-baseline.txt` 是**开工前**就被判为孤儿注释删除的文件（工作树里有第 4 轮遗留改动，可能为空，也可能有几个）。T4.3 要用它。

## 1. 缺陷修复

- [x] **T1.1　BUG-GCA-01 `idleClock` 旧定时器误取消 run（补丁 04）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 04`
  - 验证：`(cd gocloudagent && GOWORK=off go test ./cloudagent -run 'TestIdleClock' -race -count=3)`
  - 期望：`ok`。新增用例 `TestIdleClockStaleTimerIgnoredAfterRearm`。
  - 突变验证（建议）：把 `gocloudagent/cloudagent/runclock.go` 临时还原为补丁前的版本（`git stash push gocloudagent/cloudagent/runclock.go`）后重跑上面命令，应当 `FAIL … stale timer fired right after re-arm`；再 `git stash pop`。
  - 失败怎么办：`-race` 报数据竞争或别的 `TestIdleClock*` 变红 → `apply-patches.sh --reverse 04`，报告用户。
- [x] **T1.2　BUG-GCA-04 群轮次 panic 不再带走进程（补丁 06）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 06`
  - 验证：`(cd gocloudagent && GOWORK=off go test ./group -race -count=1)`
  - 期望：`ok`，含新用例 `TestEngineExecutePanicFailsTurnInsteadOfCrashing`（断言轮次为 `failed`、错误码前缀 `internal_panic`、线程已释放）。
  - 失败怎么办：`--reverse 06`，报告。
- [x] **T1.3　BUG-GCA-03 出站 SSRF 网段缺口（补丁 05）　⚠ 有一个产品决策点**
  - 先确认决策（问用户一句话，默认选 A）：
    - **A（默认）**：拦 `100.64.0.0/10`、`198.18.0.0/15`、`192.0.0.0/24`、`240.0.0.0/4`、`64:ff9b:1::/48` 与 NAT64 内嵌私网 IPv4；`AllowPrivate=true` 的本机 CLI 仍整体放行。**会推翻既有断言** `TestIsBlockedIPTable` 里「`100.64.0.1` 允许」。
    - **B**：服务端必须继续连 CGNAT / Tailscale 网段的 MCP → 不要应用 05；改为在 `IsBlockedIP` 里只加一条 `ip.Equal(net.ParseIP("100.100.100.200"))`，并在 `specs/agent-collaboration/spec.md` 对应 Requirement 里把网段清单缩成这一项。
  - A 的做法：`$CHG/evidence/scripts/apply-patches.sh --apply 05`
  - 验证：
    ```bash
    (cd gocloudagent && GOWORK=off go test ./mcp -race -count=1 && GOWORK=off go vet ./mcp)
    CGO_ENABLED=1 go test ./internal/agentbridge -count=1
    ```
  - 期望：均 `ok`。补丁 05 同时删除了无人使用的 `mcp.GuardDialContext`（测试改用 `NetPolicy{}.DialContext()`）。
  - 失败怎么办：`internal/agentbridge` 里有测试因为连不上而红 → 说明宿主测试依赖了被新拦截的网段；**不要放宽 `IsBlockedIP`**，把失败用例名报告给用户。
- [x] **T1.4　BUG-GCA-02 `proc.kill()` 加 `exited()` 守卫　【不要做】**
  - 这是**已否决项**：守卫会让 `kill(-pid)` 无法回收组长退出后残留的后代进程。理由与测试依据见 `evidence/findings.md` §2。**没有任何代码改动，勾选即可。**

## 2. 性能与并发写正确性（02 + 03 必须一起）

- [x] **T2.1　perfbench 增加 profile 开关（补丁 01）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 01`
  - 验证：`CGO_ENABLED=1 go build -o /dev/null ./cmd/perfbench && CGO_ENABLED=1 go vet ./cmd/perfbench`（**不要**省掉 `-o /dev/null`：单个 main 包的 `go build` 会在当前目录留下 129 MB 的 `perfbench` 二进制，且未被 gitignore）
  - 期望：无输出。之后 `PERFBENCH_PROFILE_DIR=<目录>` 会写出 `cpu.pprof` / `block.pprof` / `mutex.pprof`。
- [x] **T2.2　BUG-DATA-01 并发写冲突重放与 409（补丁 03）— 先于 02**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 03`
  - 验证：
    ```bash
    (cd godatabase && GOWORK=off go vet ./... && GOWORK=off go test . ./registry -race -count=1)
    CGO_ENABLED=1 go test ./internal/api/httpkit -count=1
    CGO_ENABLED=1 go test ./internal/api/... ./internal/app/... -count=1
    ```
  - 期望：均 `ok`。关键用例：`TestRetryConflictReplaysThenSucceeds`、`TestRetryConflictExhaustedWrapsSentinel`、`TestRunBatchNeverReplaysIndependentBatch`（**非事务批处理不得整批重放**，别删）、`TestWriteConflictMapsTo409`（409 `write_conflict` 且消息不含引擎原文）。
  - 失败怎么办：`--reverse 03`，并且**不要应用 02**。
- [x] **T2.3　系统库热路径读缓存（补丁 02）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 02`
  - 验证：
    ```bash
    CGO_ENABLED=1 go test ./internal/systemdb ./internal/collection/... ./internal/catalog -race -count=1
    ```
  - 期望：`ok`。关键用例（都不能删）：`TestQueryCacheDeleteDuringInflightDoesNotRepopulate`（在途旧值不回写）、`TestQueryCacheIsBounded`、`TestRepositoryNegativeCacheIsBounded`、`TestCachedReadsSurviveCallerCancellation`、`TestProjectSettingCacheReadAfterWrite`、`TestFunctionTriggerCacheInvalidatedByWrites`、`TestGetProjectCacheServesHitWithoutQuery`。
  - 失败怎么办：`--reverse 02`；报告哪条用例红。**不要调大 TTL 或去掉上限来让测试过。**
- [x] **T2.4　文档补一行（补丁 11）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 11`（`docs/data/sql.md` 常见问题表与 `docs/sdk/go-errors.md` 各加 `409 write_conflict`）。
  - 验证：`git diff --stat docs/data/sql.md docs/sdk/go-errors.md`，期望两个文件各改动 1 行。
- [x] **T2.5　性能验收（必须在 02 + 03 + 01 都应用之后，同一台机器）**
  - 验证：
    ```bash
    CGO_ENABLED=1 go build -o /tmp/perfbench-after ./cmd/perfbench
    (cd /tmp && CGO_ENABLED=1 ./perfbench-after -suite db -c 8 -n 300 -out /tmp/perf-after)
    ```
    连跑两次取两次结果。
  - 期望（相对 T0.4 的**同机基线**）：
    - 所有用例 `err=0`（含 `DB-DOC-UPDATE-DELETE`；出现 500 说明 03 没生效）。
    - `DB-DOC-CREATE`、`DB-DOC-LIST`、`DB-DOC-UPDATE-DELETE` 各 **≥ 10×**（取证机 ×35~×92）。
    - `DB-SELECT/INSERT/UPDATE/DELETE` 各 **≥ 3×**（取证机 ×5~×9）。
    - `DB-BATCH` **≥ 1.5×**（取证机 ×2）。
  - 失败怎么办：倍数不足 → 先确认 T2.3 的 `go test` 通过、`git diff --stat` 里 `internal/systemdb/settings.go` 等确实有改动；仍不足就**如实报告数字**，不要改阈值，也不要加更长的 TTL。

## 3. 死代码与小清理（只减不增行为）

- [x] **T3.1　gocloudagent 死代码与小项（补丁 07）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 07`。内容：删除 `mcp.ConnectStdio`/`StdioOptions`/`DefaultTerminateDuration`、`mcp.ToolName`/`sanitizeSegment`/`DisplayName`/`IsMCPToolID`（`naming.go` 只留 `ParseToolID`）、`plan.PlanSchemaJSON`；把 6 个仅测试使用的方法挪进 `_test.go`；删 `transientRunCodes`、冗余 `if…delete`、`newConn` 的无效 `queueSize` 形参；删 4 个未使用的测试辅助。
  - 验证：
    ```bash
    (cd gocloudagent && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./... -race -count=1)
    (cd gocloudagent && GOWORK=off staticcheck ./...)
    gofmt -l gocloudagent
    ```
  - 期望：build/vet/test 全绿；`staticcheck` 无输出；`gofmt -l` 无输出。
  - 失败怎么办：`--reverse 07`。
- [x] **T3.2　internal 零引用函数（补丁 08）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 08`。删 `collection.ParseAccessExpressions`/`OwnerExpression`/`SortedExpressionOps`/`OwnerExpressionPreview`（及其唯一的专属测试 `TestOwnerExpressionPreview`）、`datasource.AllowAllHosts`/`DenyListFor`/`IsReadOnlyIntent`。
  - 验证：`CGO_ENABLED=1 go test ./internal/collection/... ./internal/datasource/... -count=1`
  - 期望：`ok`。
  - 失败怎么办：`--reverse 08`。**不要顺手删 `memoryFileStore`、`NewMemoryBlobStore` 等测试夹具**——它们被 14 个测试文件使用，见 `evidence/dead-symbols.md` §2。
- [x] **T3.3　三处 staticcheck 小项（补丁 09）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 09`。内容：`httpkit.SSEWriter` 去掉 `c`/`mu`/`seq` 三个未使用字段并改正失真的头注释；`agentbridge/skilltool.go` 的 `== false` 改 `!`（S1002）；`iamhttp/oauth2_handler.go` 用首字母大写替换已弃用的 `strings.Title`（**不要改用 `golang.org/x/text`**，它在 `go.mod` 里是 indirect，用了就要改 `go.mod`）。
  - 验证：`CGO_ENABLED=1 go test ./internal/api/httpkit ./internal/api/iamhttp ./internal/agentbridge -count=1`
  - 期望：`ok`。
- [x] **T3.4　未使用的测试辅助（补丁 10）**
  - 做什么：`$CHG/evidence/scripts/apply-patches.sh --apply 10`。删 70 条 U1000 报告对应的测试辅助（约 560 行，不计入 `loc.sh`）。
  - 验证：
    ```bash
    CGO_ENABLED=1 go vet ./internal/...
    CGO_ENABLED=1 staticcheck -checks U1000 ./internal/...
    gofmt -l internal
    CGO_ENABLED=1 go test ./internal/... -count=1
    ```
  - 期望：vet 无输出、`staticcheck` 无输出、`gofmt -l` 无输出、测试全绿。
  - 失败怎么办：`--reverse 10`；如果只是某个辅助其实被构建标签文件使用 → 报告该符号名，不要自行恢复整个文件。

## 4. 总验收（全部补丁应用后）

- [x] **T4.1　后端全量**
  - 验证：
    ```bash
    gofmt -l internal cmd gocloudagent godatabase bench
    CGO_ENABLED=1 go build ./internal/... ./cmd/... && CGO_ENABLED=1 go vet ./internal/... ./cmd/...
    go test ./internal/app -run TestArchitectureGate -count=1
    go test ./internal/api -run TestKernelResidueFiles -count=1
    CGO_ENABLED=1 go test ./... -count=1
    go test -race ./internal/agentrun/ ./internal/api/ ./internal/app/ -count=1
    (cd gocloudagent && GOWORK=off go vet ./... && GOWORK=off go test ./... -race -count=1)
    (cd godatabase && GOWORK=off go vet ./... && GOWORK=off go test . ./registry/... -count=1)
    ```
  - 期望：全部通过；`gofmt -l` 无输出；`internal/app/testdata/arch-baseline.txt` **没有被改动**（`git diff --stat` 里没有它）。
- [x] **T4.2　行数核对**
  - 验证：`./scripts/loc.sh | sed -n 1,9p`
  - 期望（相对 T0.2，取证机的值）：`internal +71`（60238→60309）、`gocloudagent −84`（10711→10627）、`godatabase +44`（9509→9553）、其余不变。`gocloudagent` 净降 0.8%，`internal` / `godatabase` 因缓存与重放净增——这是预期，**不要为了让数字好看去删缓存上限、测试或注释**。
- [x] **T4.3　注释保护（`scripts/comment_guard.sh`，硬约束：注释只能随它描述的代码一起删）**
  - 验证：
    ```bash
    printf '%s\n' gocloudagent/group/engine_state.go gocloudagent/mcp/client.go gocloudagent/mcp/naming.go internal/api/httpkit/sse.go >> /tmp/guard-baseline.txt
    COMMENT_GUARD_BASELINE=/tmp/guard-baseline.txt ./scripts/comment_guard.sh; echo "exit=$?"
    ```
  - 期望：`exit=0`。这 4 个文件是**已核对过的假阳性**（实际只会多报出其中**不在 T0.6 基线里**的文件；取证机上是 `mcp/client.go` 与 `mcp/naming.go`，`engine_state.go` 本来就在开工基线里，`sse.go` 在真实工作树里不会被报出）：被删的注释行都是已删代码的文档注释续行（`transientRunCodes` 的说明、`StdioOptions.Command` 字段注释的尾行、`ToolName` 的说明），或是 `sse.go` 文件头里被改写的「[下游] gocloudagent/cloudagent」一行（该文件根本不 import `cloudagent`，原行是错的）。
  - 失败怎么办：脚本报出**这 4 个之外、也不在 T0.6 基线里**的文件 → 说明你删了不该删的注释，`git diff` 找到那几行，恢复它们（或把它们改写成仍然准确的注释），不要加进基线文件。
- [x] **T4.4　OpenSpec**
  - 验证：`openspec validate simplify-codebase-round5 --strict`
  - 期望：`Change 'simplify-codebase-round5' is valid`。

## 5. 收尾

- [ ] **T5.1　归档**：全部勾选后 `openspec archive simplify-codebase-round5`，两份 delta spec 合入 `openspec/specs/data-service` 与 `openspec/specs/agent-collaboration`。归档前不要把 `evidence/` 里的补丁删掉。
- [x] **T5.2　向用户交付的说明（照实写）**：贴出 T0.4 与 T2.5 的前后 rps 表、T4.2 的行数变化、被否决项（BUG-GCA-02、`oai_responses`、E2B、`ensureCollection` 缓存），并明确写出「本轮没有达到 −10%~−20% 代码行，原因见 `proposal.md`」。

## 6. 需要用户批准的结构性裁剪（默认**不执行**，不属于本变更的完成条件）

执行者看到这里不要自行动手；把它们作为选项交给用户。

| # | 选项 | 已测数据 | 收益 | 风险 / 未知 |
| --- | --- | --- | --- | --- |
| P1 | 整体外移 `gocloudagent/cli`（独立 CLI，产物不进镜像，`build/bin/gocloudagent`） | 生产 1,569 行（占 `gocloudagent` 14.6%）：`command.go` 452、`repl.go` 264、`session.go` 227、`config.go` 222、`render.go` 134、`acp.go` 119、`mcpservers.go` 85、`plan_mcp.go` 66；另有仅 CLI 使用的 `plan.FileStore` 方法与 `mcp.NewGuardedClient`/`CheckURL` | `gocloudagent` −14.6%（单项就能越过 −10%） | 失去本地 CLI 能力；文档 `docs/cli.md`、`scripts/test.sh`、`build.sh` 要同步；用户是否还在用该 CLI 未知 |
| P2 | `sandbox/sshd`（604 行） | 行数已测 | 约 −1.0% internal（604/60238） | 使用面**未调查**，先查路由与文档引用 |
| P3 | `datasource`（525 行） | 行数已测 | 约 −0.9% internal | 使用面**未调查**；本变更已删其 3 个死函数 |
| P4 | UI 死代码深扫（knip / ts-prune 一类） | 未运行（会下载工具包，不得改 `package.json`，需用户同意用 `npx` 临时运行） | 未知 | 236 个「零跨文件引用导出」几乎都是本文件内的 `XxxOptions`，去 `export` 不减行 |
| P5 | 其余未量化的系统库按请求查询（鉴权 / 限流 / `projectContext`） | 未剖析 | 同 02 的思路，可能再有倍数 | 需要先用补丁 01 的 profile 开关跑 `-suite http`，按 `evidence/perf.md` §5 的办法归因，再逐个加缓存 |

**已撤回，不要再提**：裁剪 `llmhttp/oai_responses.go`、剥离 E2B 层（理由见 `evidence/findings.md` §2）。
