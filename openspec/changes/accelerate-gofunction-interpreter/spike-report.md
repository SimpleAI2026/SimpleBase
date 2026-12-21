# 任务 3.2 spike 评审报告：标量寄存器引擎的 go / no-go

> 结论：**未达线，按 tasks.md 3.2 停止实施，不进入任务组 4，等待决定。**
> `ExecArithLoop` 7.25x（门槛 8.0x，差 9%），`ExecFib18` 3.76x（门槛 2.5x ✓），两者每次执行分配 15 / 13（门槛 ≤16 ✓）。

## 1. 度量（同机、同口径，对照冻结基线）

原始数据：`perf-baseline/spike/`，门禁输出：`perf-baseline/spike.txt`。环境：Apple M4 Pro，go1.26.1，`bench/run_baseline.sh`（独立进程、`-count=5 -benchtime=2s`）。

| 基准 | 基线 ns/op | spike ns/op | 加速 | allocs 基线 → spike | spike 门槛 |
| --- | ---: | ---: | ---: | ---: | --- |
| ExecArithLoop | 148,423 | 20,462 | **7.25x** | 1,829 → 15 | ≥ 8.0x ✗ ，allocs ≤ 16 ✓ |
| ExecFib18 | 1,001,362 | 266,265 | **3.76x** | 7 → 13 | ≥ 2.5x ✓，allocs ≤ 16 ✓ |
| ExecGcdLoop | 193,983 | 21,889 | 8.86x | 1,212 → 13 | （Tier A 观察项） |
| ExecNestedLoop | 216,788 | 34,396 | 6.30x | 2,769 → 15 | 〃 |
| ExecCall100 | 17,961 | 4,219 | 4.26x | 25 → 15 | 〃 |
| ExecFloatLoop | 284,835 | 81,980 | 3.47x | 10,007 → 2,015 | 〃（含 `Convert`，尚走装箱兜底） |
| ExecClosure100 / Method100 | 44,752 / 33,104 | 37,142 / 22,153 | 1.20x / 1.49x | 不变 | Tier B 观察项（动态调用与方法查找未动） |
| RunJSONCacheHit | 19,360 | 12,080 | 1.60x | 377 → 367 | 终局 ≥ 2x（任务组 6） |
| BuildProgram | 26,926 | 28,262 | 0.95x | 623 → 658 | 终局退化 ≤ 20% ✓ |

分配数与迭代次数无关：`TestScalarLoopAllocsIndependentOfN` 实测 n=1,000 与 n=100,000 均为 15。噪声警告：`ExecMap100` 新结果极差 25.9%（Tier C，不影响本次判定）。

## 2. spike 实际做了什么

按 3.1 的范围，只为 `BinOp / Phi / If / Jump / Call / Return` 写了寄存器快路径，其余指令走「装箱兜底」：

- `scalar.go`：标量类判定（bool / 全部整型 / `uintptr` / `float32/64`）与位模式规范化；每种静态类型一对 `box / unbox`。
- 布局分流（`layout.go`）：标量值进 `regs []uint64`，其余进 `env []value.Value`；标量常量预扫成「常量寄存器」，每次压栈整体拷入。
- 边界装箱：`fr.get` / `fr.set`、`operandGetter`、`callCF` 在标量与对象类之间转换，因此任何**未写快路径**的指令都保持原语义（`Convert`、`Index`、`UnOp`、外部调用等照旧，只是多一次装箱）。
- `scalarops.go`：`BinOp`（算术 / 比较 / 移位）按宽度用泛型实例化；`Return` 单标量走 `rbits` 通道；`Phi` / `If` 直接读写寄存器。
- 静态调用：实参寄存器直拷到被调帧，单标量返回值以位模式回到调用方寄存器，全程不装箱。
- 另外随阶段一落地的基础设施（与 spike 无关但同一分支）：调用点预绑定（`compiledFunc`）、按入口分配的帧栈取代 `sync.Pool`、栈深度上限、`context.AfterFunc` 取消标志。

验证：`go test ./... -short`、`go test -race`、`go vet` 全绿；1.4 差分集（136k 用例）与 1.5 特性化用例全部通过，说明装箱兜底与寄存器快路径对原生 Go 语义一致。

## 3. 为什么差 9%：剩余瓶颈

`ExecArithLoop` 每次迭代约 20.5 ns，一次迭代 9 个指令闭包 + 2 次块切换，即**约 2.3 ns / 次分发**。profile（`ExecArithLoop`）：

| 占比 | 符号 | 含义 |
| ---: | --- | --- |
| 41% | `runFrameCompiled` | 分发循环本身：取闭包、间接调用、返回值 switch、块切换（行级：`range cb.steps` + `st(fr)` 约 70%） |
| 11% / 5% / 3% | `arithSigned` 闭包 | 真正的算术 |
| 8% | `compileScalarPhi` | 两个循环携带变量的 Phi（每次迭代 2 个闭包） |
| 5% | `cmpSigned` | `i < n` |
| 13% | `runtime.madvise` | 运行时后台回收（非 interp 代码） |

`ExecFib18` 每次调用约 32 ns，其中 `execStack.push` + `enterStatic` + `pop` 合计约 36%（压栈要写十几个帧字段、两个 slab 分配、常量寄存器拷贝），分发循环约 25%。

**瓶颈是「每条 SSA 指令一次间接闭包调用」这个执行模型本身**，不是装箱、查表或分配——这三项已经基本清零。进一步提速只能靠减少分发次数或降低每次分发成本。

## 4. 预期的提升空间（估算，未实现、未度量）

设计里 D6 已经列出、但 spike 范围明确不含的三项融合（立即数在任务 4.1，其余在 4.2），按「每次分发 ≈ 2.3 ns」估算 `ArithLoop` 的单次迭代：

| 融合 | 减少的分发 / 迭代 | 说明 |
| --- | ---: | --- |
| `比较 + If` → 条件跳转 | 1 | `i < n` 与分支合并为块终结指令的一部分 |
| `Phi` → 边上并行移动 | 2 | 两个循环 Phi 不再各占一次分发，而在 `Jump` 时一次性搬运（同时修正顺序 Phi 的交换依赖隐患） |
| `BinOp(寄存器, 常量)` 立即数 | 0 | 不减分发，只省一次寄存器读，约 1–2% |

9 → 6 次分发，约 20.5 → 14 ns / 迭代，即约 **10.5x**；`Fib18` 的 `If` 融合同理，另有帧压栈精简的空间。**这是线性外推，不是测量值**；真实收益可能因分支预测、闭包体变大而偏低。

## 5. 需要你决定的事

go / no-go 的判定权在你（tasks.md 3.2）。可选：

1. **按原计划进入任务组 4（推荐）**。缺的 9% 正好落在 4.2 的融合上，spike 已经证明装箱、分配、查表都已清零，且寄存器 / 栈 / 调用 ABI 的基础设施已就位并通过全部差分与竞态测试。风险：10x 终局目标（Tier A 几何平均 ≥10x、单项 ≥6x）仍需 4.2 兑现；`NestedLoop`（6.30x）与 `FloatLoop`（3.47x，卡在 `Convert` 装箱）分别要靠融合与 4.1 的类型化 `Convert` 补齐。
2. **先修订门槛再继续**：承认 spike 只含最小指令集，把 3.2 的 ArithLoop 门槛改为 ≥7x，并在 4.2 完成后用原 ≥8x 复核。需要先走 `openspec-update-change` 改 design / tasks / spec，我不会在没有你确认的情况下改门槛。
3. **到此为止**：保留已有成果（阶段一 + spike：Tier A 3.5–8.9x、`Fib18` 3.8x、标量热路径零分配、无限递归不再杀进程），不再追求 10x，把最终清理与文档收尾。
4. **换执行模型**：把「每指令一个闭包」改为扁平字节码 + 单个大 `switch` 的寄存器 VM（天花板更高、融合更自然，约 1–1.5 ns / 条），但等于重写执行核心，工作量与回归面都明显更大，且 1.4 / 1.5 的测试网要继续兜底。不建议在没有数据时直接选这条。

## 6. 阶段一期间顺带发现、需要在终局报告里单列的事项

（均已在代码里处理或记录，细节见 `baseline.md`）

- **行为变化（有意）**：无限递归现在在 50,000 层返回可恢复错误而不是整个进程 fatal；取消 / 超时与深度超限一样不可被脚本 `recover` 吞掉，且不执行脚本 `defer`（旧实现里取消是普通 panic，`for { func(){ defer recover(); for {} }() }` 可以吞掉取消）。
- **既有缺陷已修**：移位计数 ≥ 位宽或为负时被 `&63` 掩码；无 panic 时 `recover()` 返回无效值导致 `e != nil` 为真；`BuildProgram` 的 `programRegistry` 泄漏（约 27 KB/次，已随 `compileEnv` 重构删除，有回归测试）。
- **既有缺陷未修**：标量 / 结构体经指针「读」得到的是原内存视图（`a[0], a[1] = a[1], a[0]` 得 `[2 2]`，冒泡排序失败），3 个用例在 `TestDiffProgramsKnownDeviations` 里；任务 4.4 的类型化 load 会一并修复。`typeCache` 无上限、以 `go/types` 类型为键，类型种类很多的脚本流可能增长，未处理。
- **既有缺陷（已实测确认，未修）**：`Phi` 按顺序写回，同一块内后一个 `Phi` 引用前一个 `Phi` 时会读到新值。循环里 `a, b = b, a`（n=1）得 `22`，原生为 `21`；`a, b, c = c, a, b`（n=3）得 `333`，原生为 `123`。这是**静默返回错误结果**，与寄存器引擎无关（引入寄存器前的对象类 `Phi` 逻辑相同）；`fib` 式 `a, b = b, a+b` 不触发，因为后一个 `Phi` 引用的是中间值而不是 `Phi`。已作为 `phi-swap-in-loop` / `phi-rotate3-in-loop` 记入 `TestDiffProgramsKnownDeviations`。**已按用户决定单独修复（见 §7）**：含 Phi→Phi 依赖的块在 `compileParallelPhis` 里先读出全部入边值再统一写回，两个用例已转入 `TestDiffPrograms`。

## 7. 决定（用户已答复）

- **go / no-go**：进入任务组 4（选项 1）。终局门禁不变（Tier A 几何平均 ≥10x、单项 ≥6x 等），**4.2 融合完成后必须用 spike 原门槛 ArithLoop ≥8x 复核**；若融合后仍不达线，再次停下。
- **Phi 交换缺陷**：现在单独修复（不等 4.2），并把 `phi-swap-in-loop` / `phi-rotate3-in-loop` 转入 `TestDiffPrograms` 主测试。 **已完成**；同时发现并修掉非标量（string / struct / array）加载的视图别名问题，`TestDiffProgramsKnownDeviations` 现为空。
