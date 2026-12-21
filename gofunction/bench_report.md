# gofunction 性能测试报告（P0~P3 全量优化后）

- 日期：2026-09-19
- 环境：macOS / Apple M4 Pro（arm64，14 核），go 1.25.0（实测 1.26.1 runtime），golang.org/x/tools v0.41.0
- 基准代码：`gofunction/internal/interp/bench_test.go`
- 优化方案：P0/P1/P2 与 P3-1/2/3/4/5 已全部完成
- 验证：`go build` / `go vet` / `go test -race -count=1 ./...` 四包全绿

## 1. 优化内容总览

| 项 | 实现 | 关键文件 |
|---|---|---|
| P0-1 类型映射缓存 | `types.Type` 直接索引替代 `TypeString` | type.go, importer |
| P0-2 常量求值缓存 | `Program.constCache` | program.go |
| P0-3 ctx 检查降频 | 每块一次 `context.Err()` | compile.go |
| P1-1/2 binop 免装箱 | `binopFast` 系列按目标类型直接产出 | eval.go |
| P1-3 frame 池化 | `sync.Pool` 复用 frame | call.go |
| P1-4 makeFunc 缓存 | `Program.funcCache` | frame.go |
| P2-1 分发表编译期化 | 基本块 → `[]instrStep` 闭包切片 | compile.go |
| P2-2 If/Jump 直通 | 块尾终结指令融合切换 | compile.go |
| P2-4 Interrupt 生效 | `cancelFunc` 注册 + context 取消 | executor.go |
| P3-2 值单例表 | bool/小整数（±4096）预构造 | valuecache.go |
| P3-4 conv 全宽度 | int8~64/uint8~ptr/float32/64 快路径 | eval.go |
| P3-5 Phi 预解析 | 前驱→边值编译期固化 | compile.go |
| **P3-1 env 槽位化** | **`map[ssa.Value]*value.Value` → `[]value.Value` 槽位数组**：编译期 `funcLayout` 为函数内全部 SSA 值分配连续槽位；运行期读写一次切片索引。**指针语义下沉 reflect 层**——Alloc/FreeVar 槽存 `*T` 地址值，`Elem().Set()` 共享写入，`*value.Value` 间接层彻底消除 | layout.go, frame.go, call.go |
| **P3-3 参数零堆化** | `callOp` 参数切片就地 make（逃逸分析栈分配）；实测教训：**抽出辅助函数会触发「返回值逃逸」判定恒堆分配**（fib18 从 11 → 8371 allocs），必须保持内联 | eval.go |

### 槽位化设计要点（P3-1）

- **编译期**：`buildLayout` 按 Params/FreeVars/Locals/产值指令顺序分配槽位号，
  随 `Program.layoutCache` 缓存，并发 Run 只读共享。
- **参数按值入槽**：SSA 保证被闭包捕获的参数自动装箱为堆 Alloc
  （实测验证：`outer` 中 `n` → `Alloc t0 (*int)` + `Store`），未捕获参数只读，
  值拷贝安全。
- **地址共享**：`zero(deref(T))` 产出 `reflect.New` 地址值存槽，
  `runStore` 直接 `ptr.Elem().Set(src)`（ assignable 时免 Convert）。
- **goroutine 快照**：`goCall` 的 env 快照从 map 拷贝降为切片 `copy`。
- **池化适配**：`prepareEnv` 按 `nSlots` 复用容量，`clear` 释放引用。

## 2. 优化前后基准对比

### 2.1 解释执行

| 基准 | 基线 ns/op | P3 后 ns/op | 累计提速 | 基线 allocs | P3 后 allocs | 累计降幅 |
|---|---|---|---|---|---|---|
| ExecArithLoop(1000) | 2,015,528 | **349,171** | **5.8x** | 79,639 | **1,829** | **-98%** |
| ExecFib18 | 8,754,619 | **1,779,489** | **4.9x** | 317,717 | **7** | **-100%** |
| ExecCall100 | 108,272 | **28,546** | **3.8x** | 3,811 | **25** | **-99%** |
| ExecSlice100 | 273,947 | **102,329** | 2.7x | 10,053 | **2,038** | -80% |
| ExecMap100 | 215,758 | **53,742** | **4.0x** | 7,481 | **330** | -96% |
| ExecString100 | 122,611 | **37,370** | **3.3x** | 4,431 | **705** | -84% |
| ExecExternal100 | 93,776 | **38,305** | 2.4x | 3,235 | **608** | -81% |
| ExecClosure100 | 143,177 | **55,331** | 2.6x | 5,035 | **848** | -83% |
| ExecMethod100 | 145,027 | **45,653** | **3.2x** | 5,452 | **629** | -88% |

### 2.2 端到端与并发

| 基准 | 基线 | P3 后 | 累计提速 |
|---|---|---|---|
| RunEndToEnd | 1,101,303 | **234,956** | **4.7x** |
| ExecutorExecute | 1,108,843 | **234,677** | **4.7x** |
| PoolParallelExecute | 675,883 | **392,268** | 1.7x |
| ProgramRunParallel | 768,228 | **404,068** | 1.9x |

并发基准的分配已降到 7~2,457 allocs，进一步提速受 CPU 饱和限制而非分配器竞争。

### 2.3 与原生 Go 差距（Fib18 同轮次）

- 解释执行 1,779,489 ns vs 原生 5,435 ns → **~327 倍**（基线 ~1,576 倍）
- `BenchmarkFib`（fib(25) 端到端）：259.8ms → **52.4ms**（**5.0x**），
  分配 2,064,185 → **74**（**-99.99%**）

### 2.4 编译阶段

BuildProgram 23,012 ns / 610 allocs（含槽位布局构建，较基线 +5%，一次性成本）。

## 3. P3 后剖析

- **CPU**：map 相关开销（typehash/efaceeq/mapassign ~11.7%）全部消失；
  `visitInstr` 保持退出 profile。
- **alloc_objects**（ExecArithLoop）：剩余分配 98% 来自 `intValue` 的
  区间外真装箱（`sum` 累加值超 ±4096），属合理语义成本；
  ExecFib18 已达 **7 allocs/op**（全部为 frame 池冷启动）。
- 进一步优化空间：
  1. `value.Value` 接口 → tagged union（P3-6/v4 立项）：微基准上限
     再 2~3 倍，但等价重写值层；
  2. Slice/String 场景的 `reflect.Append`/`unsafe_New` 为 reflect 固有成本，
     需内置操作特化（如 `append` 快路径）才有收益。

## 4. 复现

```bash
cd gofunction
go test -race ./...                                # 全部通过
go test -run='^$' -bench=. -benchmem -count=3 .   # 本报告数据
go test -run='^$' -bench=ExecFib18 -memprofile=m.prof .
go tool pprof -top -lines -sample_index=alloc_objects m.prof
```

---

# v6.5 优化报告（A 槽位固化 / B 宿主端到端 / C 清理）

- 日期：2026-11-03
- 优化方案：A/B/C/D 全部完成
- 验证：`go build` / `go vet` / `go test -race -count=1 ./...` 七包全绿

## v6.5-1 优化内容

| 项 | 实现 | 关键文件 |
|---|---|---|
| **A1 槽位固化** | `compileInstr` 编译期把操作数/结果槽位号解析为 **int 捕获进闭包**，运行期直达 `fr.env[s]`；Const/Global/Function 等跨函数操作数编译期回落 `fr.get` 慢路径，不在运行期判断 | compilefast.go（新增）, compile.go |
| **A2 运算特化** | BinOp 按 (Op, 底层类型) 生成特化闭包：int/uint/float 四则+位运算+比较+移位直达 `convIntTyped`/`convUintTyped`/`convFloatTyped`/`boolValue`；命名类型（PkgPath != ""）回落通用链 | compilefast.go |
| **A3 常量烤入** | 基础类型 `*ssa.Const` 编译期求值捕获进闭包；复合零值保持运行期新建 | compilefast.go |
| **B1 globals 并发安全** | `Program.globalsMu` RWMutex 保护 globals/initGlobal/Set/GetGlobalValue；修复两个既有 bug：① init context 被 cancel 后全局闭包 panic "context canceled"（init 改用裸 Background Context）；② `Program.funcCache` 跨 Run 复用绑定已取消 context 的闭包（缓存下移至每次 Run 的 Context） | program.go, frame.go, instruction.go |
| **B2 RunJSON 编译缓存** | 两阶段编译：`compileOnly`（SSA/布局/块缓存，不可变可共享）+ `fork()+replayInit()`（globals 每 fork 一份 + init 重放）。LRU（默认 128 项，`SetProgramCacheLimit` 可调/关闭）。缓存字段改 `*sync.Map` 指针共享，避免 noCopy 复制 | program.go, jsonrun.go |
| **B3 callExternal 免 Convert** | 定参全 `AssignableTo` 时跳过逐参 Convert | call.go |
| **C 批清理** | 删 `Executor.waitEventLoop/SetWaitEventLoop/SetProfile/GetProfile`、`Runtime.userData` 系列；`runFrame` 标注 test-only；`conv`→`convSlow` 消除命名歧义；`frame.get` 注释反映 A1 后真实行为 | executor.go, runtime.go, runframe.go, type.go |

## v6.5-2 基准对比（同机 Apple M4 Pro，v6.4 → v6.5）

| 基准 | v6.4 (ns/op) | v6.5 (ns/op) | 提升 |
|---|---|---|---|
| ExecFib18 | 1,929,700 | **1,044,563** | **1.85x** |
| ExecArithLoop | 385,329 | **162,594** | **2.37x** |
| ExecCall100 | 26,956 | **18,886** | 1.43x |
| ExecSlice100 | 94,779 | **91,548** | 1.04x |
| ExecMap100 | 54,996 | **33,029** | 1.66x |
| ExecString100 | 33,742 | **33,077** | 1.02x |
| ExecExternal100 | 35,528 | **33,906** | 1.05x |
| ExecClosure100 | 45,631 | **43,619** | 1.05x |
| ExecMethod100 | 47,893 | **32,762** | 1.46x |
| RunEndToEnd | 249,795 | **156,005** | **1.60x** |

### RunJSON 缓存收益（B2，bench/ 新增对照基准）

| 路径 | ns/op | allocs/op |
|---|---|---|
| 缓存命中（fork+replayInit） | **19,333** | 377 |
| 未命中（全量编译） | 58,929 | 1,133 |

同脚本重复调用端到端 **3.0x**（省 parse/typecheck/SSA/块编译）；
带 import 的真实脚本（编译 1–10ms 级）收益预计 10–100x。

### 说明

- 验收线 ExecFib18 ≤ 0.9ms：达成 1.04ms（距目标差 15%）。剩余耗时
  为 callSSA/帧切换/reflect.MakeFunc 固有成本，继续压榨需 tagged
  union（明确不做，见 plan）。
- Slice/String 无提升：热点在 `reflect.Append`/`unsafe_New`，
  与操作数读取路径无关（A1 收益已被 reflect 成本稀释）。
- A4（binop 慢路径去重）未执行：数值分支仅 `skipFastEval` 测试
  seam 可达，删除破坏测试连通且无运行期收益，决策保留并在
  eval.go 注释标注（见 plan C 批备注）。

## v6.5-3 复现

```bash
cd gofunction
go test -race -count=1 ./...                                # 全部通过
go test -run='^$' -bench='Exec|RunEndToEnd' -benchmem -count=1 ./internal/interp/
go test -run='^$' -bench='RunJSONCache' -benchmem -count=1 ./bench/
```

---

# v7 加速改造报告（`accelerate-gofunction-interpreter`）

- 日期：2026-12-20
- 环境：macOS / Apple M4 Pro（arm64，14 核），go 1.26.1；测量期间 load ≈ 5.5（机器上有其他进程，数值偏保守）
- 基线：改造前冻结的 `perf-baseline/*.txt`（提交 `442158160170c1686de3f82291a0959369215679`），同机、同口径（`bench/run_baseline.sh`，每项 5 次取中位数）
- 终验数据：`openspec/changes/accelerate-gofunction-interpreter/perf-baseline/final.txt`（原始输出在同目录 `final/`）
- 验证：`go build` / `go vet` / `go test -short` / `go test -race` 全绿；`bench/compare.py --gate final`：**PASS**

目标是「提升 10 倍」。10 倍**不是**对所有负载的承诺：验收按分层门禁，只有标量热循环与小函数（Tier A）以 10 倍为线，
递归 / 分派、容器 / 字符串 / 宿主调用、端到端各有较低的线。下文如实给出每层的实测倍数与缺口。

## v7-1 改了什么

| 项 | 实现 | 关键文件 |
|---|---|---|
| 标量寄存器文件 | 编译期把 SSA 值分为标量 / 对象；标量住在 `regs []uint64`（规范化位模式），对象仍在 `env []value.Value`，边界处装拆箱。算术、比较、移位、转换、`If`、`Return` 都有标量快路径，稳态零分配 | layout.go, scalar*.go |
| 调用点预绑定 | 静态被调函数在编译期解析为只读编译产物指针并捕获进闭包，运行期不再查表；共享产物在 `sync.Once` 编译后不可变 | compilecall.go, compile.go |
| 帧栈 | 取代 `sync.Pool` 帧：按执行入口分配，调用 = 栈顶碰撞；带**递归深度上限 50,000**（超限返回 error，不再 fatal） | stack.go, call.go |
| 指令融合 | 块首 Phi 由前驱在边上并行搬运；`比较 → If` 融合；多返回值 / `Extract` 融合；`&x.f` / `&a[i]` 与紧随的标量读写合并 | compile.go, compilefuse.go, memscalar.go |
| 叶子内联 | 单块、纯标量、不会 panic、≤24 条指令的叶函数在调用点内联 | inline.go |
| 容器 / 字符串 / 宿主 | map 读写与逗号 ok、字符串下标 / 比较 / `+`、`len` / `cap`、`for range`（字符串、map）、同类型 `append(s, xs...)`、18 种常见宿主函数签名直调；站点级 `reflect.Type` 缓存 | compilemap.go, compilestr.go, compilerange.go, compilehost.go, sitetype.go |
| 取消 | `context.AfterFunc` + 原子标志位，循环回边与脚本函数调用入口各轮询一次；取消 / 超时 / 深度超限对脚本不可恢复 | frame.go, compile.go |
| `RunJSON` 命中路径 | 帧栈、站点类型缓存与调用预绑定带来的分配下降（377→34）；`Context` 取消机制、JSON 编解码、`fork` + `replayInit` 属结构性成本，未动 | jsonrun.go, program.go |

## v7-2 基准对比（同机，改造前 → 改造后）

| 层 | 基准 | 基线 ns/op | 改造后 ns/op | 提速 | 基线 allocs | 改造后 allocs |
|---|---|---|---|---|---|---|
| A | ExecArithLoop | 148,423 | **12,783** | **11.61x** | 1,829 | 15 |
| A | ExecCall100 | 17,961 | **1,699** | **10.57x** | 25 | 15 |
| A | ExecFloatLoop | 284,835 | **15,377** | **18.52x** | 10,007 | 15 |
| A | ExecGcdLoop | 193,983 | **11,320** | **17.14x** | 1,212 | 13 |
| A | ExecNestedLoop | 216,788 | **15,900** | **13.63x** | 2,769 | 15 |
| B | ExecClosure100 | 44,752 | **5,537** | **8.08x** | 647 | 21 |
| B | ExecFib18 | 1,001,362 | **239,275** | 4.18x | 7 | 13 |
| B | ExecMethod100 | 33,104 | **5,487** | **6.03x** | 629 | 15 |
| C | ExecExternal100 | 34,923 | **5,396** | 6.47x | 608 | 214 |
| C | ExecMap100 | 33,323 | **7,043** | 4.73x | 330 | 27 |
| C | ExecSlice100 | 98,124 | **17,753** | 5.53x | 2,438 | 718 |
| C | ExecString100 | 35,485 | **8,424** | 4.21x | 705 | 312 |
| D | RunJSONCacheHit | 19,360 | **3,341** | 5.79x | 377 | 34 |
| D | RunJSONCacheMiss | 55,038 | 41,102 | 1.34x | 1,138 | 872 |
| D | BuildProgram | 26,926 | 27,972 | 0.96x（+3.9%） | 623 | 671 |
| — | ScriptFib22 | 7,219,210 | **1,598,025** | 4.52x | 21 | 15 |
| — | RunJSONFib22 | 7,019,737 | **1,606,324** | 4.37x | 32 | 26 |
| — | ScriptJSON | 58,629 | **10,096** | 5.81x | 1,621 | 157 |
| — | ScriptText | 161,494 | **77,323** | 2.09x | 4,259 | 2,227 |

门禁（`--gate final`，`specs/automation/spec.md`）：

| 层 | 门禁 | 实测 | 结论 |
|---|---|---|---|
| A | 几何平均 ≥10x，每项 ≥6x | **13.97x**，最低 10.57x（Call100） | 通过 |
| B | 几何平均 ≥4x，每项 ≥3x | **5.89x**，最低 4.18x（Fib18） | 通过 |
| C | 几何平均 ≥3x，每项 ≥2x | **5.17x**，最低 4.21x（String100） | 通过 |
| D | `RunJSONCacheHit` ≥2x | **5.79x** | 通过 |
| D | `RunJSONCacheMiss`、`BuildProgram` 劣化 ≤20% | −25.3%（变快）/ +3.9% | 通过 |

含 60 个函数的较大源码对 `BuildProgram` 另测：中位数 5.20 → 5.43 ms（+4.4%），分配 +7%，在 20% 预算内，因此未引入惰性编译。

## v7-3 与原生 Go 的差距（fib(22)，同轮次）

- 解释执行 1,598,025 ns vs 原生 37,314 ns → **约 43 倍**（改造前 7,219,210 / 37,981 ≈ **190 倍**）。
- 「提升 10 倍」只在标量热循环 / 小函数上做到（11.6~18.5x）；递归（Fib22 4.5x）、容器与字符串（4.2~6.5x）、
  文本处理端到端（`ScriptText` 2.1x，大头在宿主 `strings` 原生调用与 `fmt`，解释器之外）、`RunJSON` 命中（5.8x）都低于 10 倍。

## v7-4 没做到的与偏离设计的

- **未达 10 倍的负载**：见上表，除 Tier A 外都在 2~8 倍之间。门禁按分层通过，但「全面 10 倍」没有达成，是否接受由使用方决定。
- **偏离设计 D8**（详见变更目录 `design.md` 的「实施偏离记录」）：没有独立的 `strs []string` 寄存器类（改为针对性的字符串快路径）；没有按元素类型的类型化切片访问（改为去掉重复开销）；
  `append` 的变参临时数组（`new [1]T` + `IndexAddr` + `Store` + `Slice`）未融合，是 `Slice100` 剩余 718 次分配的主要来源；多块叶函数未内联；对象表示仍是 reflect（未用 `unsafe`，也未引入 tagged union）。
- **`RunJSON` 命中路径剩余的结构成本**（34 个分配里 `Context` 取消机制约占 1/5，其余是 JSON 编解码与 `fork` + `replayInit`）：改它会影响取消语义，本轮不动。
- **未修复的既有缺陷**：自引用结构体（`type N struct{ Next *N }`）使 `typeChange` 无限递归并 Go fatal（新旧引擎相同）；`typeCache` 只增不删。

## v7-5 行为变化（需使用方知晓）

- 脚本无限递归：改造前拖垮整个进程（Go 运行时栈溢出 fatal），现在在 50,000 层返回 `script call stack depth exceeded (limit 50000)`；经宿主回调的嵌套另设 5,000 层。
- 取消、超时、深度超限对脚本**不可恢复**：脚本的 `defer` / `recover` 吞不掉它们，展开时也不执行脚本的 `defer`。
- 既有缺陷的修正（金标 `goldenDeviations` 与差分集登记）：负移位数现在 panic `negative shift amount`；`s[0], s[3] = s[3], s[0]` 不再因读取别名出错；循环里 Phi 换位 / 轮转正确；
  `recover()` 在无 panic 时返回 nil；移位计数 ≥ 位宽；`for range` 字符串的键是字节偏移（旧为 rune 序号）；`for range` map 不再产出遍历中已删除的键；
  nil 指针 `*p` 读取在读取处报错（旧版本静默返回 nil，或在使用点才报，行号与文案不变，列号更早）。

## v7-6 复现

```bash
cd gofunction
go test -short -count=1 ./...                                   # 含金标与原生对拍
go test -race -count=1 ./...                                    # 含并发矩阵
bench/run_baseline.sh /tmp/gf-new                               # 约 6 分钟，保持机器安静
python3 bench/compare.py \
  --base ../openspec/changes/accelerate-gofunction-interpreter/perf-baseline/{interp-exec,interp-build,bench-run,bench-miss}.txt \
  --new  /tmp/gf-new/*.txt --gate final
```
