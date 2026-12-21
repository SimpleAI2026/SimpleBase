# Design

## Context

动机与目标见 `proposal.md`，可验收的行为见 `specs/automation/spec.md`。本节只记录会影响方案选择的现状。

**执行模型**：`go/types` → `x/tools/go/ssa`（默认 lift，非地址逃逸的局部变量已是 SSA 寄存器 + Phi）→ 每个函数一份 `funcLayout`（槽位号）→ 每个基本块编译成 `[]instrStep` 闭包切片 → `runFrameCompiled` 逐块执行。编译产物（SSA、布局、块缓存）在 `RunJSON` 缓存命中时由 `fork` 共享，每次调用的 globals 与 `Context` 独立。

**槽位表示**：`frame.env []value.Value`，`value.Value` 是接口，实现 `RValue{reflect.Value}`（24 字节，装进接口必然堆分配）。±4096 的整数与布尔有单例表，其余一律分配。

**2026-12-20 实测基线**（Apple M4 Pro，go1.26.1，`-count=1`，仅作立项依据；冻结基线见任务 1.2）：

| 基准 | ns/op | allocs/op | 备注 |
| --- | --- | --- | --- |
| `ExecArithLoop`(n=1000) | 156,234 | 1,829 | 约 156 ns/迭代 |
| `ExecFib18` | 996,430 | 7 | 8,361 次调用，约 119 ns/次；原生 5.4 µs |
| `ExecCall100` | 17,504 | 25 | |
| `ExecClosure100` / `ExecMethod100` | 39,808 / 28,959 | 647 / 629 | |
| `ExecSlice100` / `ExecMap100` | 86,429 / 29,946 | 2,438 / 330 | |
| `ExecString100` / `ExecExternal100` | 28,664 / 31,678 | 705 / 608 | |
| `RunJSONCacheHit` / `Miss` | 19,439 / 54,363 | 377 / 1,138 | |
| `ScriptFib22` / `NativeFib22` | 6,843,100 / 36,565 | 21 / 0 | 约 187x |

**CPU profile**（`-benchtime=3s`）：

- `ArithLoop`：`mapaccess2` 23.6%（含 `sync.Map`）、`convIntTyped` 28.5% 累计（其中 `PkgPath` 9.2%、`intValue` 装箱 14.1%）、`mallocgc` 9.8%。
- `Fib18`：`mapaccess2` 17.2%、`frame.get` 14.2%、`sync.Map.Load` 10.9%、`sync.Pool` 与 `madvise` 约 15%。

**既有约束**：根模块对 `gofunction/value` 零引用（`baseline.md` of `optimize-perf-halve-codebase-and-verify-invariants`），值层可自由重构；`gofunction` 生产代码不使用 `unsafe`（仅 `importer/coverage_test.go` 使用）；代码中没有递归深度限制；取消目前在每个基本块调用一次 `context.Err()`。

## Goals / Non-Goals

**Goals:**

- 标量热路径（算术、比较、分支、循环、小函数调用）达到 `specs` 中 Tier A 的 10x 门禁，稳态零分配。
- 递归/分派、容器/字符串/宿主调用取得有依据的保守提升（Tier B/C），并如实报告。
- 每个阶段结束时全量测试可跑、可回退；热路径改动之前先有基线与差分对照。
- 同时让脚本无限递归从「可能拖垮进程」变成「可恢复错误」。

**Non-Goals:**

- 不做 JIT、不生成并 `go build` 代码、不用 `plugin`（违背「不启动子进程、不调用 `go build`」）。
- 不承诺所有负载 10x。`Fib18` 的下限是每次调用的帧建立 + 分派成本，`String100` 的下限是 Go 字符串拼接本身的分配成本；这两类不在 10x 门禁内。
- 不改对外 API、HTTP 路由、错误形状、`go.mod`；不新增依赖；默认不引入 `unsafe`。
- 不扩大语言支持范围（泛型、`select`、`defer` 等行为保持现状，只保证不退化）。
- 不增加生产运行时的引擎开关；回滚靠发布回退。

## Decisions

### D1 分级目标，而不是单一的 10x

**依据**：按成本模型估算（均为**估算**，由阶段二 spike 验证）：

| 场景 | 现状 | 去装箱 + 去查表后的单位成本 | 估算倍数 |
| --- | --- | --- | --- |
| `ArithLoop` 每迭代 | 156 ns | 约 9 次闭包分发 × 1.5–2 ns，融合后更少，≈ 8–15 ns | 10–19x |
| `Call100` 每迭代 | 175 ns | 循环 ≈ 8 ns；`add` 被内联后无调用成本 | 内联后 ≈ 10x+；不内联仅 5x 左右 |
| `Fib18` 每次调用 | 119 ns | 帧压栈 + 约 10 次分发，≈ 30–35 ns | 3–4x |
| `String100` 每次拼接 | 约 280 ns | Go 拼接本身 ≈ 40 ns，仍需分配 | 约 3–7x |

`Fib18` 要到 10x 需要每次调用 ≈ 12 ns，包含一次比较、两次减法、两次调用、一次加法、一次返回，闭包线程化解释器在 Go 里做不到。所以：Tier A（标量热循环 + 可内联小函数）设 10x 头条门禁；Tier B 设 3x/4x；Tier C 设 2x/3x。

**备选**：写一个「全负载 10x」的目标 —— 证据不支持，验收时只能靠挑基准或放宽输入，违反 `specs` 的「不得放宽基准」。已否决。

### D2 标量寄存器文件，而不是整体 tagged-union `Value`

在途变更任务 5.6 的方案是把 `value.Value` 整体改为 tagged union。本变更改为**只让标量脱离 `Value`**：

| 表示类 | 范围 | 存放 | 说明 |
| --- | --- | --- | --- |
| 标量 | bool、全部整型、`uintptr`、`float32/64` | `regs []uint64` | 位模式按**静态类型**规范化：有符号数符号扩展、无符号数零扩展、`float32` 存 `Float32bits`、`float64` 存 `Float64bits`、bool 存 0/1 |
| 其余 | string、指针、切片、map、chan、func、interface、struct、数组、复数 | `objs []value.Value` | 保持现有 `reflect` 表示，阶段三再逐类特化 |

标量的静态类型在 SSA 里已知，因此**不需要运行期 tag**；窄宽度（`int8`…`uint32`）在每次写回时重新规范化，回绕语义由类型决定，不依赖宿主 `int` 宽度。命名类型（`type Celsius float64`）的运算在寄存器里与基础类型一致，只在装箱到 `reflect.Value` 时按静态类型转回命名类型。

**为什么不是全量 tagged union**：`Fib18` 与 `ArithLoop` 的成本几乎全在标量；引用类型需要与 `reflect`、宿主函数、JSON 编码保持互通，全量替换意味着每个边界都要转换，重写面大、回归风险高，而收益主要还是标量那部分。**为什么不是「放大单例表」**：只是把分配推迟，`sum` 这类累加值依然会越界。

**对 `ArithLoop` 的影响**：寄存器写回 `uint64` 即完成，不装箱、不查 `PkgPath`，分配归零。

### D3 帧栈取代 `sync.Pool` frame

每个**执行入口**（顶层 `Run`、`go` 语句启动的协程、宿主回调进入脚本函数的 `MakeFunc` 包装）从池里取一条栈：一块 `[]uint64` 寄存器 slab + 一块 `[]value.Value` 对象 slab。脚本内的调用 = 栈顶指针碰撞 + 实参拷贝，返回时对象 slab 对应区段清零。

- **深度上限**：栈容量固定（初值在实施时由基准与内存预算定），耗尽时抛出可被 `RunWithContext` 捕获的栈深度超限错误。这顺带解决当前无限递归没有上限的问题。
- **panic / recover**：栈顶指针必须回退到执行 `recover` 的帧；回退点只在 `runDefers` 的恢复分支，集中处理。
- **并发**：栈不跨协程共享，`go` 入口各取一条；闭包被其他协程或宿主在返回后调用时，经入口规则取新栈，不会引用已归还的栈。

**备选**：保留 `sync.Pool` + 按帧分配 `env`——`Fib18` profile 显示 pool 与 GC 压力占约 15%，且无法给出深度上限。已否决。

### D4 调用点编译期预绑定

编译块时把静态被调函数解析为 `*compiledFunc`（布局 + 块代码 + 参数寄存器映射）并捕获进闭包，运行期不再经 `layoutOf` / `funcCache` / `externalFunction` / `constCache` 查表。动态调用（闭包值、接口方法、`reflect.MakeFunc` 包装的函数）走边界路径。

**共享安全**：绑定只在 `compileOnly` 阶段写入，之后只读；`fork` 共享的就是这份只读产物。任何「运行期回填」的内联缓存都会成为跨调用共享的可变状态，**禁止**；需要运行期状态的放在 per-call 的 `Context` / 栈里。

### D5 小叶函数内联

编译期对满足条件的静态被调函数做内联：非递归、无 `defer` / `recover` / `go` / `MakeClosure`、SSA 指令数不超过阈值（阈值由 spike 数据定，初定 ≤ 24）、仅一个返回点或可改写为到合流块的跳转。内联后被调函数的参数/结果直接映射到调用方寄存器。主要服务 `Call100` 类场景和方法调用（静态被调）。

**备选**：运行期内联缓存——引入共享可变状态，见 D4。已否决。**风险**：内联改变 panic 调用栈深度，但脚本看不到 Go 栈，`recover` 语义按帧回退点处理即可，需测试覆盖。

### D6 指令融合与取消检查

- 融合：`比较 + If` → 条件跳转；`BinOp(寄存器, 常量)` → 立即数变体；`Phi` → 每条入边预编译的并行移动列表（含环形依赖的临时寄存器处理）。
- **取消检查**：从「每块 `context.Err()`」（`timerCtx` 内部加锁）改为：`Run` 入口用 `context.AfterFunc` 在 ctx 结束时置位原子标志，回边与函数调用入口轮询该标志（≈ 1 ns）。必须保证单块自环（`for {}`）仍有回边检查。`Run` 退出时 `stop()` 注销。

### D7 渐进迁移：装箱兜底 + 差分金标

- **每条 SSA 指令都有装箱兜底实现**：把操作数从寄存器按静态类型装成 `value.Value`、调用现有实现、再把标量结果拆回寄存器。先让所有指令跑兜底、再逐类替换为类型化快路径；任一时刻 `go test` 全绿。
- **旧引擎作为测试预言机**：阶段一至三期间保留旧引擎（仅测试可切换，无生产开关）。差分测试对同一脚本比较「原生 Go / 旧引擎 / 新引擎」。
- **最终清理**：用旧引擎生成金标（输出 JSON、错误文案）存入 `testdata/golden/`，之后删除旧路径（`visitInstr`、`runframe` 遗留主循环、`eval.go` 慢路径等无引用代码），回归防线由金标 + 原生对拍继续承担。
- **类型化指令用泛型生成**（按整型/无符号/浮点宽度实例化），避免每种宽度手写一份，控制净增代码量。

### D8 容器、字符串与宿主调用（阶段三）

- **字符串**：独立寄存器类 `strs []string`，`+`、`len`、比较、索引、切片、`range` 不走 `reflect`。
- **切片/数组/map**：按静态元素类型特化 `Index/IndexAddr/Store/len/cap/append/Slice/Lookup/MapUpdate/Range` 的常见组合（`int`、`string`、`float64`、`bool`、`byte` 及其 `map` 键值组合），其余回落 `reflect`。
- **宿主调用**：注册时已有 `reflect.Value` 函数；编译期按签名匹配少量模式（`func(string) string`、`func(string,string) bool`、`func(int) int`、`func(float64) float64` 等），一次性做类型断言得到强类型函数，运行期直接调用；不匹配的回落 `reflect.Call`。宿主绑定首参、变参路径语义不变。
- **`unsafe`**：默认不用。若阶段三度量证明 `reflect.Value.Index` 类访问是 Tier C 达不到下限的主因，再另行提出方案并经用户批准。

> **实施偏离记录（阶段三，2026-12-20）**：
> - 字符串：**没有**实现独立的 `strs []string` 寄存器类，改为热点定向快路径（`+` / 比较 / `len` / 下标 / `range`，`compilestr.go`、`compilemap.go`、`compilerange.go`）。原因：慢点在「取串与装箱」而非存放位置；`strs` 需要同时改动寄存器分类、Phi 搬运、调用 ABI、内联四处全局约定，风险与代码量都大。Tier C 门禁（见 `perf-baseline/stage3.txt`）不依赖它。
> - 切片 / 数组：未按元素类型特化强类型访问，改为指令站点缓存 `reflect.Type`、下标直读寄存器、`Store` 读取器提到编译期、`Slice` 编译成 step、`append` 走 `AppendSlice`；`reflect.Value.Index` 没有成为瓶颈，因此没有触发 `unsafe` 条款。
> - map / 宿主调用：按本节原设计实施（键值 {`int`,`string`} × {`int`,`string`,`float64`,`bool`}；18 种宿主签名）。
> - 若评审要求按原设计落地 `strs` 或强类型元素访问，应作为新任务另行排期。

### D9 度量与基线

- 基准都在 `go test -bench`，不新增依赖；比较用 python3 标准库脚本（与 `sbdev.py` 同类工具，兼容 macOS/Linux），读两份 `-bench` 输出，取每项中位数，输出分层几何平均与门禁结论。
- 基线与每阶段结果存入本变更目录 `perf-baseline/`（原始输出 + 环境信息 + 提交号），阶段性进度线：阶段一后 `Fib18 ≥ 1.5x`、`ArithLoop ≥ 1.3x`。
- 噪声规则：每项至少 5 次取中位数，同一代码两次运行偏差 ≤ 10%，否则该次数据作废重跑。

## Risks / Trade-offs

- **[10x 未达成]** Tier A 依赖 D2+D4+D5+D6 全部生效 → **阶段二 spike 设 go/no-go**：只实现 `ArithLoop` 与 `Fib18` 需要的指令，要求 `ArithLoop ≥ 8x`、`Fib18 ≥ 2.5x`、分配 ≤ 16；未达线即停止，写 `spike-report.md`，由用户决定降低目标或换方案，不继续全量重写。
- **[语义回归：窄整数、`float32` 舍入、移位、`MinInt/-1`、除零]** 寄存器规范化出错会静默产出错误结果 → 任务 1.4 先建表驱动差分集（覆盖全部宽度与运算），固定种子的确定性随机对照 ≥ 10,000 例；加变异自检（故意改错一种宽度，测试必须变红）。
- **[共享产物上的数据竞争]** 预绑定、特化、内联都写进共享的编译产物 → 只允许编译期写入；`-race` 全量矩阵必跑；评审时逐处检查「运行期是否回写共享结构」。
- **[帧栈与 panic / goroutine / 宿主回调]** 栈顶回退、回调在其他协程或返回后调用 → D3 的入口规则；专项测试：`recover` 后继续调用、`go` 内递归、`sort.Slice` 比较函数回调、闭包逃逸后调用、取消后复用。
- **[编译期变慢]** 布局分类、特化、内联发生在 `compileOnly` → 门禁要求 `RunJSONCacheMiss` / `BuildProgram` 劣化 ≤ 20%；若超标，对未执行的函数改为 `sync.Once` 惰性编译（仍只写一次、之后只读）。
- **[代码规模]** 类型化指令会增加代码；`optimize-perf-halve-codebase-and-verify-invariants` 同时要求缩减规模 → 用泛型生成、阶段结束即删被替代的旧路径、PR 说明净增减；与该变更的预算冲突时见开放问题。
- **[取代在途任务 5.6]** 两个变更都改 `gofunction/value` 与 `compilefast.go`，并行实施会冲突 → 实施前须由用户确认 5.6 的处理，本变更不单方面改动那个变更的文件。
- **[依赖版本]** SSA 行为依赖 `golang.org/x/tools` 当前版本 → 不升级依赖（硬约束 4）。

## Migration Plan

1. 先落基线、基准、差分对照与护栏（任务组 1），该组不改热路径，可独立合入。
2. 按阶段一 → spike → 阶段二 → 阶段三顺序合入；每个阶段结束的合入条件：`gofunction` 内 `go test ./... -short` 与 `-race` 全绿、差分集全绿、对应阶段性进度线达成。
3. 旧引擎在阶段一至三期间保留为测试预言机；最终清理任务生成金标后删除。
4. 回滚：生产无引擎开关，出问题时回退发布（阶段是独立可回退的提交序列）。
5. 验收：对照 `specs` 的门禁用比较脚本出报告；未达标层如实记录。

## Open Questions

- **模块规模预算**：`optimize-perf-halve-codebase-and-verify-invariants` 若对 `gofunction` 设了行数预算，本变更的净增是否豁免？可在阶段二合入前确认，不改变方案。
- **栈容量与内联阈值的初值**：由 spike 与内存预算数据决定，不影响 spec（spec 只要求超限返回可恢复错误）。
- **`Call100` 能否稳定过 6x**：取决于内联覆盖度；spike 后若不足，可调整 D5 的条件，仍属本方案内。
