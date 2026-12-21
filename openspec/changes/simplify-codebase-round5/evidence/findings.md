# 缺陷与被否决项取证

状态口径：**已复现**＝有失败的测试；**已验证修复**＝补丁在隔离副本中让该测试由红转绿，且整套测试通过；**已否决**＝取证后证明不该改。

## 1. 已验证的缺陷（补丁 03 / 04 / 05 / 06）

### BUG-GCA-01　`idleClock` 旧定时器误取消 run（已复现，已验证修复 · 补丁 04）

- 位置：`gocloudagent/cloudagent/runclock.go` 的 `idleClock`。
- 机制：`time.AfterFunc` 的回调到点后阻塞在 `c.mu` 上；此时 `touch()` / `enterTool()` / `exitTool()` 抢到锁、`Stop()` 掉的是「已经触发」的旧定时器（无效），并装上新定时器；旧回调随后拿到锁，只检查 `fired` / `stopped`，于是 `fireLocked()` 取消了刚刚续期的 run，用户看到 `run_timeout`。
- 修复：`gen uint64`，`armLocked` 每次 `gen++` 并把当次代数闭包进回调，`onTimer(gen)` 发现 `gen != c.gen` 直接返回。净增 3 行。
- 验证：`TestIdleClockStaleTimerIgnoredAfterRearm` 在原代码上失败（`stale timer fired right after re-arm`），修复后 `-race -count=3` 通过。

### BUG-GCA-03　出站 SSRF 防护缺口（已复现，已验证修复 · 补丁 05）

- 位置：`gocloudagent/mcp/netguard.go` 的 `IsBlockedIP`。
- 缺口：未拦截 `100.64.0.0/10`（含阿里云元数据 `100.100.100.200`）、`198.18.0.0/15`、`192.0.0.0/24`、`240.0.0.0/4`（含 `255.255.255.255`）、NAT64 `64:ff9b::/96` 内嵌私网 IPv4（`64:ff9b::a00:1` ＝ `10.0.0.1`）与 `64:ff9b:1::/48`。宿主只用 `NewGuardedTransport()`，连接时校验的就是 `IsBlockedIP`，所以这些地址能被外部 MCP 连接器连上。
- 修复：`specialNets`（5 个 CIDR）+ NAT64 内嵌 IPv4 递归判定；`AllowPrivate=true` 仍整体放行（本机 CLI 的 Tailscale 场景），未指定与组播永远拒绝。
- **策略决策点**：现有测试 `TestIsBlockedIPTable` 把 `100.64.0.1` 明确列在「允许」里（注释写「CGNAT 不在 IsPrivate 内」）。补丁把它改成「拒绝」，等于推翻一条既有断言。理由：宿主部署在云上时，`100.100.100.200` 是真实的元数据出口，且硬约束 10 要求 fail-closed。**默认应用**；若产品要继续支持把 MCP 服务放在 CGNAT / Tailscale 网段的**服务端**部署，改为只拦 `100.100.100.200` 并保留其余放行——这是需要你确认的唯一产品选择（见 `tasks.md` T1.3 的分支）。

### BUG-GCA-04　群轮次后台 goroutine 无 `recover`（路径确凿，已验证修复 · 补丁 06）

- 位置：`gocloudagent/group/engine.go:220`、`engine_state.go:72` 的 `go e.execute(...)`。`gocloudagent` 非测试代码里 `recover()` 为 0 处。
- 影响：Runner、Store 或计划校验里任何一次 panic 会终止整个服务进程（所有项目的在途 run 一起丢）。触发条件未证实，属健壮性缺口。
- 修复：`execute` 里在既有收尾 `defer` **之后**再 `defer` 一个 recover（后进先出，先于收尾执行），调用 `failTurn(WithoutCancel(ctx), turn, "internal_panic", …)` 并 `b.finish(EndFailed)`。
- 验证：`TestEngineExecutePanicFailsTurnInsteadOfCrashing`。在原代码上，该测试直接以 `panic: boom` 终止整个测试进程（这正是线上的失败形态）；修复后轮次为 `failed`、错误码以 `internal_panic` 开头、线程已释放。

### BUG-DATA-01　用户库并发写同一行返回 500（已复现，已验证修复 · 补丁 03）

见 `perf.md` §4。要点：`IsTransactionConflict` 只认 `Transaction conflict`，DuckDB 原生冲突文案 `TransactionContext Error: Conflict on update!` / `Conflict on tuple deletion!` 被当成未知错误以 500 `internal_error` 抛给客户端，且不重放。
修复边界（**重要，别扩大**）：

- 重放只用于**单条语句**与**事务批处理**——冲突意味着整笔已回滚。
- **非事务批处理不重放**：`godatabase.batchIndependent` 在第 N 条失败时前 N−1 条已各自提交，整批重放会把它们再执行一遍。这是原型阶段发现并修掉的错误，测试 `TestRunBatchNeverReplaysIndependentBatch` 守住它。
- 扩大 `IsTransactionConflict` 也影响 `godatabase/ducklake` 的 `RetryOnConflict` 与 `syncer_observe` 的分类：它们会把引擎原生冲突文案同样当作冲突重放，语义一致（冲突＝语句未生效）。

### 原型阶段自查出的 3 个缺陷（已在补丁里修掉，列出供审阅）

| 缺陷 | 后果 | 修复与守护测试 |
| --- | --- | --- |
| 集合 schema 负缓存无上限，key 含请求路径里的集合名 | 随机名探测可无界撑大内存 | 条目上限 1024 + 满时回收过期项；`TestRepositoryNegativeCacheIsBounded` |
| `queryCache` 从不淘汰，设置缓存的 key 含集合名 | 同上 | 上限 4096 + 回收；`TestQueryCacheIsBounded` |
| 单飞查询用第一个调用方的 `ctx` | 一个客户端断开会让同一时刻的其他请求读到 `context canceled`，在 `loadAccessRule` 里会 fail-closed 成 500 | 读缓存的加载函数用 `context.WithoutCancel`；`TestCachedReadsSurviveCallerCancellation`（去掉修复即失败，已做突变验证） |

## 2. 已否决（不要做）

| 项 | 否决理由 |
| --- | --- |
| BUG-GCA-02：`proc.kill()` 在子进程已回收后仍向 `-pid` 发 SIGKILL，加 `if p.exited() { return }` | 子进程（组长）退出后，组内后代可能仍在运行；POSIX 保证只要进程组非空，其组 ID 不会被分配给别的进程。`kill(-pid)` 此时恰是回收残留后代的手段，`runner_lifecycle_test.go:428` 的注释「失败时也要回收整个进程组，避免泄漏」就是这个用途。加守卫会让残留子代理 / shell 变孤儿。唯一风险是「组已空且 PID 被复用成另一个组长」的极窄窗口，收益不抵退化 |
| 删除 `llmhttp/oai_responses.go`（870 行） | `acp/profile_codex.go:548` 写死 `wire_api = "responses"`，`agentbridge/modelendpoint.go:73,126` 把 gateway 模型出口固定为 `/v1/responses` |
| 剥离 E2B 层（`sandboxhttp` 1,503 + `e2bproto` 379 = 1,882 行） | 不是兼容层：控制台沙盒管理自己走 `/e2b/v2/sandboxes`；删除等于重设计沙盒 API |
| 缓存 `ensureCollection` / `checkUnique` | 见 `perf.md` §3：占比约 1%，不是瓶颈 |
| UI 三层镜像通用化 | 不等价，见 `dead-symbols.md` §4 |
| 为 `acp/conn.go` 依赖 acp-go-sdk 日志文案的分类逻辑补契约测试 / 改实现 | 取证后发现**已有覆盖**，无需动作：队列溢出文案由 `TestRunnerQueueOverflowMapsToRunError`（真实 SDK + fake agent 的 `overflow` 场景）守护；`deadline exceeded` / 取消映射由 `TestConnCallTimeoutAndCancel` 守护；`peer disconnected` 映射由 `TestConnCloseUnblocksCallAndRejectsNewCalls` 守护。SDK 升级后若文案变化，这三条会先红。固定版本 `v0.20.0` 由 `dependency_boundary_test.go` 约束 |

## 3. 低置信候选（未立项，需先有失败测试）

- `agentrun/run.go:147-153`：`StartDirectRun` 里 `ClaimThread` 后 `defer ReleaseThread`，锁只覆盖持久化阶段；真正执行（`ExecuteRun → StartRun`）稍后再次 claim，排队中的 run 存在一个无线程锁的窗口。**没有失败用例前不要改。**
- `agentrun/group_runner.go:60`：心跳 goroutine 持有 `mu` 调 `AppendEvent`，可能阻塞 `track`。价值低。
