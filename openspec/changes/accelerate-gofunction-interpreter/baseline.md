# 基线（冻结）

本文件记录 `accelerate-gofunction-interpreter` 的性能基线、复现方法与实施前发现的既有问题。所有门禁加速比以本基线为分母，**不得更换**。

## 1. 环境

| 项 | 值 |
| --- | --- |
| 日期 | 2026-12-20 |
| 机器 | Apple M4 Pro，14 核，Darwin 27.2.0 arm64 |
| Go | go1.26.1 darwin/arm64 |
| 提交 | `442158160170c1686de3f82291a0959369215679`（`gofunction/` 下有未提交改动：仅 gofmt 整理的 `sdk_binding_test.go` 与本变更新增的基准/脚本） |
| 原始数据 | `perf-baseline/{interp-exec,interp-build,bench-run,bench-miss}.txt`，环境见 `perf-baseline/env.txt` |

## 2. 复现

```bash
# 在仓库任意位置执行；约 6 分钟，期间机器应保持安静（不要同时编译或跑测试）
gofunction/bench/run_baseline.sh <输出目录>
python3 gofunction/bench/compare.py --base perf-baseline/*.txt --new <输出目录>/*.txt --gate none
python3 gofunction/bench/compare.py --check-noise <输出目录>/interp-exec.txt
```

口径（`run_baseline.sh` 固化）：

| 组 | 基准 | 参数 | 为什么 |
| --- | --- | --- | --- |
| `interp-exec` | 12 个 `Exec*`（Tier A/B/C） | `-count=5 -benchtime=2s` | 每个只编译一次、只测执行 |
| `interp-build` | `BuildProgram` | `-count=8 -benchtime=15000x` | 每次迭代都编译，固定迭代数以限制 §4 所述泄漏占用的内存 |
| `bench-run` | `Script*` / `RunJSON*` / `Native*` | `-count=5 -benchtime=2s` | 进程级对照 |
| `bench-miss` | `RunJSONCacheMiss` | `-count=8 -benchtime=10000x` | 同 `BuildProgram` |

四组各用**独立进程**。每个基准取各次运行 ns/op 的**中位数**。

## 3. 冻结数据

| 基准 | 层 | 中位数 ns/op | allocs/op | 5 次极差 |
| --- | --- | ---: | ---: | ---: |
| `ExecArithLoop` | A | 148,423 | 1,829 | 2.3% |
| `ExecCall100` | A | 17,961 | 25 | 2.2% |
| `ExecFloatLoop` | A | 284,835 | 10,007 | 2.8% |
| `ExecGcdLoop` | A | 193,983 | 1,212 | 2.9% |
| `ExecNestedLoop` | A | 216,788 | 2,769 | 1.5% |
| `ExecClosure100` | B | 44,752 | 647 | 2.0% |
| `ExecFib18` | B | 1,001,362 | 7 | 1.8% |
| `ExecMethod100` | B | 33,104 | 629 | 2.6% |
| `ExecExternal100` | C | 34,923 | 608 | 2.5% |
| `ExecMap100` | C | 33,323 | 330 | 2.0% |
| `ExecSlice100` | C | 98,124 | 2,438 | 1.9% |
| `ExecString100` | C | 35,485 | 705 | 2.9% |
| `BuildProgram` | D | 26,925 | 623 | 12.6% |
| `RunJSONCacheHit` | D | 19,360 | 377 | 1.2% |
| `RunJSONCacheMiss` | D | 55,038 | 1,138 | 15.3% |
| `NativeFib22` | — | 37,981 | 0 | 2.3% |
| `RunJSONFib22` | — | 7,019,737 | 32 | 2.0% |
| `ScriptFib22` | — | 7,219,210 | 21 | 4.2% |
| `ScriptJSON` | — | 58,629 | 1,621 | 9.5% |
| `ScriptText` | — | 161,494 | 4,259 | 1.4% |

（`NativeJSON` / `NativeText` 等纯原生对照见原始文件。）

`ExecFib18` 对原生约 **190x**（`NativeFib18` 约 5.4 µs）。

### 可复现性验证

同机、同代码立刻重跑一遍（`perf-baseline/rerun/`），逐项中位数偏差：除纯原生的 `NativeJSON`（130–143 ns，不在门禁内，10.0%）外，**所有进入门禁的基准最大偏差 5%**（`BuildProgram`），Tier A/B/C 全部在 5% 以内。满足「同机重跑偏差 ≤10%」。

`BuildProgram` 与 `RunJSONCacheMiss` 的 5 次/8 次极差为 12–15%（超过 10% 的极差口径），但中位数稳定；这两项每次都重新编译，受 §4 的泄漏和 GC 影响更大。门禁用中位数，因此不影响判定；`compare.py` 会对它们给出噪声警告，属于预期。

## 4. 实施前发现的既有问题

### 4.1 编译产物被进程级全局表永久持有（泄漏）

**现象**：每次 `BuildProgram` + `Run` 后约 **27 KB 无法被 GC 回收**。探针（执行 5,000 次 `Run(src)`，每轮后强制 GC）：堆 1.5 MB → 136 → 260 → 396 → 503 MB，线性增长。对已编译 `Program` 反复 `Run`（60,000 次）堆不增长，所以泄漏只发生在**编译期**。

**原因**（读代码得出，未做移除实验）：

- `compile.go` 的 `programRegistry map[*ssa.Package]*Program`，注释自称「只增不删」，每个编译出的 `Program` 与整套 SSA 都被永久持有；
- `type.go` 的 `typeCache map[types.Type]reflect.Type`，键是 `go/types` 的类型对象，同样无上限。

**影响**：生产的 `RunJSON` 编译缓存只有 128 项，但每次缓存未命中编译出的 SSA 都会被这两张表留住；带 import 的脚本每次编译约 175 KB 分配。此外 `BenchmarkRunEndToEnd`/`ExecutorExecute`/`PoolParallelExecute`（每次迭代都编译）在 `-count=5` 下实测把测试进程推到 **13.5 GB RSS**，因此它们**不进入本变更的门禁**，只在 `-count=1` 下作参考。

**处理（任务 2.1 实测）**：任务 2.1 把 `compileEnv`（函数表 / 当前函数 / 布局）显式传入编译期，`layoutOfInstr` / `programOf` / `lookupProgram` 随之删除，**`programRegistry` 已整体删除**。同一探针（`TestBuildProgramDoesNotRetainPrograms`，2,000 次 `BuildProgram`+`Run`，GC 后堆增长）实测增长约 0 MB（此前约 54 MB）；回归测试用「人为把 Program 挂到全局切片」的变异验证过灵敏度（变异后增长 34 MB，测试失败；还原后通过）。

`typeCache` 未做移除实验：删除 `programRegistry` 后探针已降到噪声以内，说明在该探针脚本上 `typeCache` 不构成主要泄漏；但它以 `go/types` 类型对象为键、无上限，**对类型种类很多的脚本流仍可能增长**，本变更不处理，最终报告中作为遗留项交由用户决定。

### 4.2 其余既有缺陷见 §5

任务 1.4 的差分集在冻结基线之后实测确认了 3 个现有引擎与原生 Go 不一致的问题，详见 §5。

## 5. 差分集发现的既有偏差

差分集：`internal/interp/diff_native_test.go`（算术/比较/移位/一元/转换逐运算符对照，约 13.6 万例，含固定种子的 11,959 例随机对照；原生一侧用泛型实现，保证与编译器行为一致）与 `diff_programs_test.go`（35 个带循环/闭包/递归/指针的程序级对照）。变异自检：把 `convIntTyped` 的 int8 回绕故意改错，`TestDiffNativeArith`、`TestDiffNativeRandom`、`TestDiffPrograms` 全部变红，还原后恢复全绿。

| # | 偏差 | 状态 | 说明 |
| --- | --- | --- | --- |
| 1 | 移位计数 ≥ 64 与负计数 | **已修复** | `compilefast.go`、`binopShiftFast`、通用 `binop` 三处各自实现且对计数做 `& 63`，导致 `x << 64` 得 `x`、负计数不 panic。统一为 `shiftInt` / `shiftUint`（`eval.go`），让 Go 自身处理 ≥位宽与负计数。 |
| 2 | `recover()` 在无 panic 时误判非 nil | **已修复** | `recover` 返回无效 `reflect.Value`，脚本里 `if e := recover(); e != nil` 为真，`(r int) + defer/recover` 的函数在**没有 panic 时也返回 recover 分支的值**。改为返回类型为 `interface{}` 的 nil（`call.go`）。 |
| 3 | 解引用（Load）返回指向原内存的视图而非拷贝 | **已修复（2026-12-20，标量与非标量均已覆盖）** | 最小复现：`a := []int{1,2}; a[0], a[1] = a[1], a[0]` 得到 `[2 2]`；冒泡排序等依赖元素交换的脚本结果错误。同样影响 `*p, *q = *q, *p`。**这是生产中现存的正确性缺陷**。不在旧引擎里修，是因为给每次加载加一次分配会让冻结基线失真。修复分两部分：标量结果落寄存器，加载即拷贝（任务 3.1 起自然生效）；非标量（string / struct / array / slice 等）由 `compileUnOp` 的 `loadCopy` 显式拷贝（代价是每次非标量解引用一次分配，任务 5 的字符串 / 切片快路径再优化）。原 3 个已知偏差用例已转入 `TestDiffPrograms`，另补 `swap-strings-in-slice`、`swap-struct-elements-in-slice`、`swap-array-values-in-slice` 等 7 个交换形态用例。 |
| 4 | 浮点→整数且值越界（含 NaN/Inf）的转换 | **不对拍** | Go 语言规范明确该结果为实现相关，不同架构不同；旧引擎经 `reflect` 转换，结果与 arm64 原生不同（如 `int8(float32(1e10))` 原生 -1、旧引擎 0）。用开关 `strictFloatToIntOutOfRange` 控制，任务 4.2 用原生转换实现后置为 true。 |
| 5 | 同块内 Phi 互相引用（循环里的交换 / 轮转）读到新值 | **已修复（2026-12-20，单独修复，未等任务 4.2）** | 阶段一 spike 评审时发现（`spike-report.md` §6）：`a, b = b, a` 在循环里 n=1 得 `22`（原生 `21`），`a, b, c = c, a, b` n=3 得 `333`（原生 `123`）。**静默返回错误结果**，引入寄存器之前就存在（`compilePhi` 顺序写回）。`fib` 式 `a, b = b, a+b` 不触发。修复方式：块首 Phi 组存在「后一个 Phi 引用前面的 Phi」依赖时，编译为一次并行搬运（先按入边读出全部源值，再统一写回；`compile.go` 的 `compileParallelPhis`），无依赖的块保持逐条路径。`phi-swap-in-loop` / `phi-rotate3-in-loop` 已转入 `TestDiffPrograms`，另补字符串、混合表示类、嵌套循环、float、4 元轮转共 5 个用例。 |

差分集同时**确认与原生一致**（作为回归护栏）：全部整数宽度的 `+ - * / % & | ^ &^`、取负、按位非、六种比较，`float32/float64` 算术与比较（含 NaN、±0、±Inf），移位（计数 0–200，含有符号计数），整型/浮点互转（定义范围内），除零 panic 文案，短路求值副作用，闭包捕获，多返回值，命名返回值，互递归，方法与字段，字符串/rune 遍历，`switch`/`fallthrough`/标签 `break`/`goto`，`defer`+`recover`，泛型，goroutine+channel，函数值，Go 1.22 的每次迭代独立循环变量，结构体与数组的按值拷贝。

## 6. 任务 1.5 特征化结果

测试：`internal/interp/characterize_test.go`。以下行为在改动前就成立，已固化为测试：

| 行为 | 测试 | 现状 |
| --- | --- | --- |
| `go` 语句内递归 | `TestCharGoroutineRecursion` | 正确 |
| 宿主回调脚本函数（`sort.Slice` 的比较函数，函数内修改闭包变量） | `TestCharHostCallbackScriptFunc` | 正确 |
| 闭包在创建者返回后被调用，多个闭包各自独立的捕获变量 | `TestCharClosureEscapesCreator` | 正确 |
| 取消（`for {}`）后用同一源码（命中编译缓存）再次执行，结果正确 | `TestCharCancelThenReuse` | 正确，取消在 100ms 后约 0.1s 内返回 |
| 单块死循环 `for {}` 响应父 ctx 取消 | 既有 `TestRunJSON_ParentCancelStopsExecution` | 正确 |
| 深度 10,000 的有界递归 | `TestCharBoundedDeepRecursion` | 正确；任务 2.3 的深度上限不得低于它 |

### 6.1 递归深度实测（子进程，`GF_CHAR=1 go test -run TestCharRecursionDepthSurvey -v`）

| 深度 | 退出码 | 耗时 | 结果 |
| --- | --- | --- | --- |
| 10,000 | 0 | 24 ms | 正确 |
| 100,000 | 0 | 100 ms | 正确 |
| 500,000 | 0 | 435 ms | 正确 |
| 1,000,000 | **2** | 566 ms | `fatal error: stack overflow`（`goroutine stack exceeds 1000000000-byte limit`） |
| 无限递归 | **2** | 558 ms | 同上 |

**这是缺陷，不是特性**：Go 运行时的栈溢出是 fatal，不可 `recover`，会让**整个 SimpleBase 服务进程退出**，而不只是这一次函数调用失败。`gofunction` 在服务进程内执行，因此任何一个带无限递归的云函数（无论是笔误还是恶意）都能让服务宕机。每次脚本调用约占 1–2 KB Go 栈。

任务 2.3 引入栈深度上限后，`TestCharInfiniteRecursionReturnsError` 才启用（目前由常量 `recursionLimitImplemented` 跳过）。深度上限的取值需要兼顾：不能误伤合理递归（实测 10 万深仍正常），也不能让并发的失控调用耗尽内存（每层约 1.5 KB Go 栈，上限 N 的单次失控调用约占 N × 1.5 KB）。初定 50,000（单次失控调用约 75 MB 栈），实施时再按内存数据确认。
