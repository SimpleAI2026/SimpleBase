# 并发与竞争评审（任务 4.7）

> 范围：任务组 4 完成后的编译产物（寄存器文件、边上 Phi 搬运、比较融合、Load/Store 融合、
> 多返回值直写、`scriptClosure`、叶子内联）。评审问题：**运行期是否回写共享编译产物？**
> 日期：2026-12-20。环境：darwin/arm64，Go 1.25。

## 1. 结论

- 运行期不回写共享编译产物；所有对 `compiledFunc` / `funcLayout` / 步骤闭包的写入都发生在
  `compiledFunc.compile()` 内，由 `sync.Once` 发布，之后只读。
- `go test -race -count=3 ./...`（gofunction 全模块 8 个包）**全绿，exit 0，0 条 `DATA RACE`**。
  首次跑 `-count=3` 时有两处**既有的 `-count>1` 测试隔离问题**（§3），已做测试侧修复后复跑通过。
- 新增并发矩阵测试 `gofunction/race_matrix_test.go`（`TestConcurrentSharedCompiledArtifacts`），
  `go test -race -count=3` 通过。

## 2. 共享编译产物逐项检查

| 对象 | 谁写 / 何时写 | 运行期是否写 | 发布 / 保护 |
| --- | --- | --- | --- |
| `funcTable.m`（`*ssa.Function → *compiledFunc`） | `get` 里 `LoadOrStore` 建空壳（编译期与首次调用期） | 只增不改 | `sync.Map`；壳内容由 `ready` 填充 |
| `compiledFunc.layout / blocks / retCodec / ce` | `compile()` | 否 | `ready()` = `sync.Once`；`compile` 内 panic 记入 `cf.err`，重复调用原样再抛，不会读到半成品 |
| `funcLayout.nRegs / inlBase` | 内联器 `compileInlineLeaf` 在**调用方**布局上增长暂存区 | 否 | 仅在调用方自己的 `compile()` 里（持有其 `once`）；被调函数用 `buildLayout(callee)` 另建私有布局，不触碰其 `compiledFunc` |
| `compileEnv.fusedExtract` | `markExtractsFused`（编译期） | 否 | `compileEnv` 只在 `compile()` 栈上使用，编译结束后不再被读写 |
| `compiledBlock`（`steps / pcmap / edge0 / edge1 / back0 / back1 / next0 / next1`） | `compileBlock` / `compile()` 链接阶段 | 否 | 同上；运行期 `runFrameCompiled` 只读，局部 `cb` 指针不回写 |
| 步骤闭包捕获的寄存器下标 / 立即数 / 目标 `*compiledFunc` | 编译期 | 否 | 闭包创建后不可变；可变状态只在 `frame`（regs / env / retDst）里，每次调用独占 |
| `retTarget`（多返回值直写目标） | 编译期构造 | 否 | 帧上的 `retDst` 切片是每帧私有，push / release 复位（`stack.go`） |
| `scriptClosure`（`cf / env / owner / once / rv`） | `newScriptClosure` 创建；`RValue()` 懒建 `reflect.MakeFunc` | `rv` 只经 `sync.Once` 写一次 | 创建后 `cf`、`env` 只读；并发使用由 `closure_test.go` 的并发用例覆盖 |
| `compiledFunc.ftype`（反射函数类型） | `ftOnce` | 一次 | `sync.Once` |
| `takesHostCache` | 首次调用外部函数 | 只增不改 | `sync.Map` |
| `typeCache`（go/types → reflect.Type） | `typeChange` | 只增不改 | `typeCacheMu` `sync.RWMutex`；**无界增长**属于既有泄漏，见 §5 |
| `Program.globals` | 脚本读写全局 | 是（预期） | `globalsMu`；每次 `RunJSON` 命中缓存走 `fork()`，复制可变 globals 容器并重放 `init`，请求间互不可见 |
| `Program.constCache` | 编译期 / 首次常量物化 | 只增不改 | `*sync.Map`，fork 共享同一实例 |
| `Context.funcCache` | 运行期 | 是（每次 Run 私有） | 每个 `Context` 独占，不跨请求 |
| `Context.Host` | `RunOptions` 注入 | 否 | 只挂在本次 `Context`，不进入 `Program`；缓存命中不会跨请求共享（`TestHostSDKCacheIsolation` + 新并发用例） |
| `execStack` / `stackPool` | 每个执行入口独占 | 是（独占） | `sync.Pool`；`release` 复位 `retDst` 等字段，避免上一次调用残留 |

### 2.1 锁序 / 死锁检查

`compile()` 内**不会**触发其他函数的 `ready()`：

- 调用点绑定走 `funcTable.get`，只取 / 建空壳，不编译（递归、互递归因此不会形成 `once` 环）。
- 内联器对被调函数调用 `buildLayout(callee)`，不经 `callee.once`；且只内联「单块、纯标量、无调用」叶子，
  叶子不可能反向依赖调用方。
- 全仓非测试代码里 `ready()` 的调用点只有 `call.go`（`getFrameFromPool` / `callCF` / `enterFrame`）、
  `compile.go`（`compileProgram` 的单线程遍历、手工帧补齐）与 `layoutOf`（无非测试调用者），
  都在运行期入口或单线程预编译里，**不在任何 `once` 内部**。
- 因此不存在「goroutine A 持 `A.once` 等 `B.once`、goroutine B 持 `B.once` 等 `A.once`」的锁序环。

## 3. 首次 `-count=3` 暴露的两处既有测试隔离问题（与本变更的运行期代码无关，已修）

| 位置 | 现象 | 原因 | 证据 | 处理 |
| --- | --- | --- | --- | --- |
| `importer`：`TestImporter_Import` / `TestImporter_Package` / `TestGlobalFunctions` | `package test/math already registered` 等 | 测试向**进程级全局注册表**（不可注销）注册固定包名，`-count=2` 起第二轮必然重复注册 | `importer/` 生产代码在 git 中无任何改动；`go test -count=2 ./importer` 在本变更前后同样失败 | 测试内用 `uniqueTestPath`（原子计数后缀）生成唯一路径（`importer_test.go`、`registry_test.go`） |
| `internal/interp`：`TestAll` / `func Global` | `expected {0,4,5,true} got {0,3,5,true}`（第 3 轮为 5 vs 3） | `testdata/basic.go` 的原生孪生 `S2++` 修改**测试二进制内的包级变量**，每轮 +1；解释器侧每轮重新 `BuildProgram`，始终为 3。期望值随轮数增长，不是解释器状态泄漏 | `-count=1` 全绿；`-count=3 -skip '^TestAll$'` 全绿 | `testCase` 入口把 `testdata.S1/S2/S3` 复位为初始值（`testdata_test.go`） |

两处修复都只改测试文件，不碰生产代码，也不改变任何用例的期望语义。

## 4. 新增并发矩阵测试覆盖

`TestConcurrentSharedCompiledArtifacts`（12 协程 × 15 轮，3 个不同 `Host`，同一份缓存命中的源码）：

- 热循环 + 叶子内联（`mix`）、闭包（`bump`）、递归（`fib`）、全局标量 / 切片读写、`sdk.Query` 宿主调用同在一个源码里，
  使步骤闭包、内联体、调用点绑定、`scriptClosure` 都被多协程并发读取；
- 每次结果与原生孪生逐值比较（`acc`、`calls`、`fib`），断言 `len(hist)==1`、`scale==3`（全局不跨请求泄漏）、
  `who == "row-"+该 Host 的项目`（Host 不串项目）；
- 每 4 轮穿插一次 15ms 超时的死循环 `Spin`（同一份编译产物），断言返回错误且在 5s 内结束；
- 风暴结束后同源码再跑一次，结果仍正确（取消后复用）。

已有覆盖（未重复）：`TestRunJSONCacheForkIsolation`（并发 fork globals）、`TestCharCancelThenReuse`、
`TestCancelPollsAllLoopShapes`、`TestHostSDKCacheIsolation`（顺序）、`TestClosureConcurrentUse`。

## 5. 遗留 / 风险（不阻塞 4.7）

- `typeCache` 是全局、以 `go/types` 指针为键、无界增长的缓存：不是竞争，但在长期运行的服务里会随源码数量增长
  （既有问题；编译期 `programRegistry` 泄漏已在基线阶段修复，`typeCache` 未处理）。任务 5.2 会把 `zero()` 的每次
  `typeChange` 改为按站点 / 按函数一次解析，顺带减少对它的依赖；彻底有界化需要单独评估，列入最终 `report.md` 的遗留项。
- 编译期 panic 记入 `cf.err` 后每次调用原样再抛（既有语义，保持不变）。
