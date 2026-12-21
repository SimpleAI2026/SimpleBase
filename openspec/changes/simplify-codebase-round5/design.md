# Design

## Context

动机与补丁清单见 `proposal.md`，执行步骤见 `tasks.md`。本文只记录取证事实、技术决策、被否决的方案与风险。

**取证方法**：所有改动先在一份隔离副本（对工作树做 rsync，排除 `ui` / `docs` / `output` 等）里做出来；跑 `go build` / `go vet` / `staticcheck`、根模块全量 `go test`、`gocloudagent` 与 `godatabase` 各自的测试、`-race`、`TestArchitectureGate`、`TestKernelResidueFiles`；再用 `diff -u` 对**真实工作树**生成补丁，把补丁应用到一份干净快照上，与副本**逐字节比对（0 差异）**。每个缺陷修复都做了**突变验证**：把修复还原后，新增测试必须红。所有数字都是实测，未测的写「未测」。

生产代码行 = 总行 − 注释行 − 空行，不含 `_test.go`（同 `scripts/loc.sh`；辅助脚本 `evidence/scripts/loc_dir.sh`）。

## 1. 规模与核算

| 目录 | 基线代码行 | 补丁后 | 变化 | −10% 需要 |
| --- | ---: | ---: | ---: | ---: |
| `gocloudagent` | 10,711 | 10,627 | −84（−0.8%） | −1,071 |
| `internal` | 60,238 | 60,309 | +71 | −6,024 |
| `godatabase` | 9,509 | 9,553 | +44 | — |
| `ui/src` | 45,886 | 45,886 | 0 | −4,589 |

每个补丁的生产代码行变化见 `proposal.md` 表。**净 +31 行**（`loc.sh` 口径：`internal` +71、`gocloudagent` −84、`godatabase` +44；补丁 01 在 `cmd/perfbench`，不在 `loc.sh` 范围内）。 原因：补丁 02 / 03 / 04 / 05 / 06 是在新增必要逻辑（缓存失效保护、容量上限、重放、递增代数、NAT64 判定、recover），合计 +207；补丁 07 / 08 / 09 的真删除合计 −176。要越过 −10% 只有整块裁剪，见 `tasks.md` §6。

## 2. 决策

### D1　系统库热路径读缓存（补丁 02）

**问题**：CPU profile 显示 91% 在 DuckLake `QueryContext`，来自每个文档请求 4 次未缓存的系统库查询（见 `evidence/perf.md` §2）。

**做法**：复用已有的 `systemdb.queryCache`（短 TTL + 每 key 单飞），不引入新依赖：

| 读 | 缓存 | TTL | 失效 |
| --- | --- | --- | --- |
| `systemdb.GetProjectSetting` | `settingCache`，key=`projectID\x00key` | 5 s | `PutProjectSetting` 成功后 `Delete` |
| `systemdb.ListFunctionTriggers` | `triggerCache`，key=`projectID` | 5 s | `Create/Update/ArchiveFunctionTrigger` 成功后 `Delete(projectID)` |
| `catalog.sqlRepository.GetProject` | `sync.Map`，key=`projectID` | 5 s | 无需失效：`sys_projects` 只有 INSERT（`insertProject` 的 3 个调用点：`CreateProject`，以及 `personal_projects.go` 里两处事务内调用），没有 UPDATE / DELETE；未命中（`ErrNotFound`）不缓存 |
| `collection.Repository.Get` 未命中 | 同一个 `r.cache` 里写 `schema=nil` 条目 | 5 s（`missTTL`），上限 1024 | `Put` / `Delete` 已经调用 `Invalidate`，删掉的就是这个 key |

**写者集合已核对**：`sys_collections` 只经 `Repository` 写；`sys_settings_project` 只经 `PutProjectSetting` 写；`sys_function_triggers` 只经上述三个方法写；`sys_projects` 只 INSERT。所以「本进程写后立即失效」覆盖全部写者。

**三个必须守住的性质**（各有测试，原型阶段都曾被自查出缺陷，见 `evidence/findings.md` §1）：

1. **在途旧值不回写**：`queryCache` 加 `gen`；`Do` 启动时记下 `startGen`，写回前发现 `gen` 已变（期间有 `Delete`）就丢弃结果。否则一次在写入之前开始、写入之后才返回的读，会把旧值重新放进缓存，写后读失效。
2. **容量有上限**：`queryCache` 4096、集合 schema 缓存 1024。key 里含请求路径里的集合名，不设上限，随机名探测可以无界撑大内存。满时先回收过期项，仍满则不缓存（退化为每次回源，结果仍正确）。
3. **共享查询不继承某个调用方的取消**：单飞让并发调用方共用同一次查询；加载函数用 `context.WithoutCancel(ctx)`，否则一个客户端断开会让同一刻的其他请求读到 `context canceled`，在 `loadAccessRule` 里会 fail-closed 成 500。

另：`ListFunctionTriggers` 返回的是**副本**（含每个元素的 `Events` 切片），调用方改动不会污染缓存；缓存里的 `nil`（无触发器）原样返回 `nil`。

**被否决的方案**：

- 把 TTL 拉长到 30 s：跨实例可见延迟随之变长，而 5 s 已经把热路径查询压到 <1%。
- 缓存 `ensureCollection` / `checkUnique`：微基准证明占比约 1%（`evidence/perf.md` §3）。
- 在 `Repository.Get` 里对 `ErrNotFound` 之外的错误也缓存：出错不缓存，否则一次瞬时故障会被放大成 5 s 的持续失败。

### D2　用户库并发写冲突（补丁 03）

**问题**：DuckDB 对同一行的并发 UPDATE / DELETE 返回乐观并发冲突（`TransactionContext Error: Conflict on update!` / `Conflict on tuple deletion!`）。`godatabase.IsTransactionConflict` 只匹配 DuckLake 的 `Transaction conflict`，`registry.Handle.Execute/Batch` 又没有重放，结果是 500 `internal_error`。基线「0 错误」只是因为请求太慢、撞不上；补丁 02 把吞吐提上去之后它立刻暴露（14–22 个 500），所以 **03 是 02 的前置条件**。

**做法**：

- `IsTransactionConflict` 同时匹配两种措辞（`godatabase/ducklake` 的 `RetryOnConflict` 与 `syncer_observe` 也在用它，语义一致：冲突＝语句未生效，重放安全）。
- `Handle.Execute` 与**事务批处理**走 `retryConflict`：总尝试 5 次，退避 `(attempt+1)×5 ms`，`ctx` 取消立即返回；耗尽返回 `godatabase.ErrWriteConflict`。
- **非事务批处理不重放**（`runBatch` 的分支）：`godatabase.batchIndependent` 在第 N 条失败时前 N−1 条已各自提交，整批重放会再执行一遍。这是原型阶段发现并修掉的缺陷，由 `TestRunBatchNeverReplaysIndependentBatch` 守住。
- `httpkit.sentinelErrorMappings` 增加 `ErrWriteConflict → 409 write_conflict`，消息是固定文案（`concurrent write conflict; retry shortly`），不透出引擎原文；`TestWriteConflictMapsTo409` 断言这一点。

**被否决**：在 handler 层重试（违反「错误只在最终出口归一化」，且各 handler 各写一份）；无上限重试（会放大负载）。

### D3　`idleClock` 旧定时器误取消 run（补丁 04）

`time.AfterFunc` 一旦到点，`Stop()` 对它无效；回调若恰好阻塞在 `c.mu` 上，会在 `touch()` 重设定时器之后才拿到锁并 `fireLocked()`。修复是给定时器加代数 `gen`：`armLocked` 每次 `gen++` 并把当次代数闭包进回调，`onTimer(gen)` 发现 `gen != c.gen` 就返回。净增 3 行，不改硬上限语义。

### D4　群轮次 panic 收敛（补丁 06）

`go e.execute(...)` 在两处启动，`gocloudagent` 全部非测试代码里没有 `recover()`。Runner 是在该 goroutine 里**同步**调用的（没有再起 goroutine），所以在 `execute` 里 recover 就足够。defer 顺序（后进先出）：先 recover → `failTurn(WithoutCancel(ctx), turn, "internal_panic", …)` + `b.finish(EndFailed)`，再执行既有收尾（释放线程、注册表、broker）。

**不做**：不在每个 goroutine 启动点都加（只有这一处是「用户可达路径上的后台 goroutine」）；不把 panic 栈写进日志以外的任何地方（硬约束 3）。

### D5　出站地址防护（补丁 05）　**决策点**

`IsBlockedIP` 之前只拦标准库的 `IsPrivate` / 回环 / 链路本地 / 组播 / 未指定 / `0.0.0.0/8`。补上：`100.64.0.0/10`（含阿里云元数据 `100.100.100.200`）、`198.18.0.0/15`、`192.0.0.0/24`、`240.0.0.0/4`、`64:ff9b:1::/48`，以及 `64:ff9b::/96` 内嵌 IPv4 的递归判定（`64:ff9b::a00:1` → `10.0.0.1` 拦，`64:ff9b::808:808` → `8.8.8.8` 放，保证 IPv6-only 网络的合法出口不被误伤）。`AllowPrivate=true`（本机 CLI 显式 opt-in）仍整体放行这些网段，未指定地址与组播永远拒绝。

**决策点**：既有测试把 `100.64.0.1` 明确列在「允许」里。补丁把它改成「拒绝」。默认选 A（拦），理由是硬约束 10（fail-closed）与宿主多半部署在云上、`100.100.100.200` 是真实元数据出口；若产品需要服务端连接 CGNAT / Tailscale 网段上的 MCP，选 B（只拦 `100.100.100.200`）。见 `tasks.md` T1.3。

### D6　死代码策略（补丁 07 / 08 / 10）

- 「`deadcode` 报告不可达」≠「可删」。分三类处理：**零引用**（真删）；**只被测试使用的测试缝**（把函数挪进 `_test.go`，生产行数减少、测试不变）；**测试夹具 / 接口实现**（保留，如 `memoryFileStore` 被 14 个测试文件使用、`memoryReader.ReadAt` 满足 `io.ReaderAt`）。
- 未使用的测试辅助（U1000）零风险，但不计入 `loc.sh`。
- 删函数时**同步更新文件头的「主要符号」注释**，否则违反「注释引用的名字必须真实存在」。

### D7　小清理（补丁 09）

`SSEWriter` 的 `c` / `mu` / `seq` 从未被使用，头注释还在描述一个不存在的串行化 `Write`；`strings.Title` 已弃用，**不用 `golang.org/x/text`**（它在 `go.mod` 里是 indirect，使用即需改 `go.mod`，违反硬约束 4），改成首字母大写——内置 provider 只有 `google`，其余名字只是展示用。

## 3. 已否决 / 撤回（不要再做）

见 `evidence/findings.md` §2。要点：`proc.kill()` 守卫（会破坏对组长退出后残留后代的回收）、删 `oai_responses.go`、剥 E2B 层、缓存 `ensureCollection` / `checkUnique`、UI 三层镜像通用化。

## 4. 取证覆盖与缺口（据实声明）

- **已覆盖**：`gocloudagent` 的 `cloudagent`（runclock / runtime / runthread）、`acp`（process / runner / conn）、`mcp/netguard`、`group/engine*`；文档读写路径的完整 profile；两个入口交集的死代码；`internal` 的 `deadcode` 与 U1000 全表；SQL 与文档路径的前后对比。
- **未覆盖**：`plan/` 与 `group/` 其余文件、`agentcore/redact.go`、`acp/linefilter.go`、`acp/guardrails.go` 的无界缓冲审查；`auth` / `ratelimit` / `projectContext` 的按请求系统库查询盘点（补丁 01 的 profile 开关就是为它准备的）；`sandbox/sshd`、`datasource` 的使用面；UI 深度死代码扫描。这些在 `tasks.md` §6 作为选项列出，**不属于本变更的完成条件**。
- **未在原仓库对照的基线**：`godatabase/ducklake` 整包测试在无网络环境下因下载 `ducklake` 扩展失败；取证时只验证了与本变更相关的 `-run 'Conflict|IsTransaction|WriteGate'`。

## 5. 风险

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 跨实例可见延迟 | 只读副本或另一写实例刚改的设置 / 触发器 / 集合 schema，本实例最长 5 s 看不到；`GetProject` 同理 | 与既有 `queryCache` 使用方同口径；TTL 在 spec 里设了上界；本进程写后立即失效 |
| 缓存里的 `Project` 是值拷贝 | 无共享可变状态 | `Project` 只含字符串、布尔与 `time.Time` |
| `IsTransactionConflict` 变宽 | `ducklake.RetryOnConflict` 对原生冲突文案也会重放 | 冲突＝语句未生效，重放安全；`godatabase` 与 `ducklake` 相关测试通过 |
| 补丁对工作树漂移敏感 | 目标文件被改后 `apply-patches.sh --check` 报 `FAIL` | 按 `tasks.md` T0.3 跳过并报告，不手改补丁；`evidence/scripts/mkpatches.py` 可在重新验证后再生成 |
| 05 推翻既有断言 | 服务端连 CGNAT 网段的 MCP 会被拒 | 决策点 B 提供降级方案 |
| 409 对 SDK 的影响 | 之前 500 的并发写现在是 409，客户端若按 5xx 重试策略会改变 | `docs/data/sql.md` 与 `docs/sdk/go-errors.md` 已说明；409 本身表示「可稍后重试」 |
