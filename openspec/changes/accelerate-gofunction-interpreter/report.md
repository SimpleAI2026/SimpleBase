# 终验报告：accelerate-gofunction-interpreter

日期：2026-12-20　环境：macOS / Apple M4 Pro（arm64，14 核），go 1.26.1，基线提交 `442158160170c1686de3f82291a0959369215679`
数据：`perf-baseline/final.txt`（原始输出 `perf-baseline/final/`），与冻结基线同机、同口径（`gofunction/bench/run_baseline.sh`，每项 5 次取中位数）。

## 1. 结论

- **分层门禁 `--gate final`：PASS。** 每一层都过线，没有任何一层是靠放宽条件通过的。
- **「提升 10 倍」只在 Tier A（标量热循环与小函数）上达成**：几何平均 13.97x，最低一项 10.57x。其余负载在 4~8 倍：
  递归 / 分派 5.89x、容器 / 字符串 / 宿主调用 5.17x、`RunJSON` 命中 5.79x，文本处理端到端（`ScriptText`）只有 2.09x。
  10 倍本来就是分层门禁而非对所有负载的承诺（见 `proposal.md`），但如果期望是「任何脚本都快 10 倍」，这个目标**没有达成**——是否接受由你决定。
- 与原生 Go 的差距：fib(22) 解释执行 1,598,025 ns vs 原生 37,314 ns，约 **43 倍**（改造前约 190 倍）。
- 改造过程中顺带发现并修了 7 个旧引擎的缺陷（6 个正确性问题 + 1 处内存泄漏），另有 2 个**没修**（见 §5），其中一个会让整个服务进程崩溃。

## 2. 实测（改造前 → 改造后）

| 层 | 基准 | 基线 ns/op | 改造后 ns/op | 提速 | 门禁 | allocs 前→后 |
| --- | --- | --- | --- | --- | --- | --- |
| A | ExecArithLoop | 148,423 | 12,783 | 11.61x | 每项 ≥6x | 1,829→15 |
| A | ExecCall100 | 17,961 | 1,699 | 10.57x | 每项 ≥6x | 25→15 |
| A | ExecFloatLoop | 284,835 | 15,377 | 18.52x | 每项 ≥6x | 10,007→15 |
| A | ExecGcdLoop | 193,983 | 11,320 | 17.14x | 每项 ≥6x | 1,212→13 |
| A | ExecNestedLoop | 216,788 | 15,900 | 13.63x | 每项 ≥6x | 2,769→15 |
| A | **几何平均** | | | **13.97x** | ≥10x | |
| B | ExecClosure100 | 44,752 | 5,537 | 8.08x | 每项 ≥3x | 647→21 |
| B | ExecFib18 | 1,001,362 | 239,275 | 4.18x | 每项 ≥3x | 7→13 |
| B | ExecMethod100 | 33,104 | 5,487 | 6.03x | 每项 ≥3x | 629→15 |
| B | **几何平均** | | | **5.89x** | ≥4x | |
| C | ExecExternal100 | 34,923 | 5,396 | 6.47x | 每项 ≥2x | 608→214 |
| C | ExecMap100 | 33,323 | 7,043 | 4.73x | 每项 ≥2x | 330→27 |
| C | ExecSlice100 | 98,124 | 17,753 | 5.53x | 每项 ≥2x | 2,438→718 |
| C | ExecString100 | 35,485 | 8,424 | 4.21x | 每项 ≥2x | 705→312 |
| C | **几何平均** | | | **5.17x** | ≥3x | |
| D | RunJSONCacheHit | 19,360 | 3,341 | 5.79x | ≥2x | 377→34 |
| D | RunJSONCacheMiss | 55,038 | 41,102 | 1.34x（耗时 −25.3%） | 劣化 ≤20% | 1,138→872 |
| D | BuildProgram | 26,926 | 27,972 | 0.96x（耗时 +3.9%） | 劣化 ≤20% | 623→671 |
| — | ScriptFib22 / RunJSONFib22 | 7,219,210 / 7,019,737 | 1,598,025 / 1,606,324 | 4.52x / 4.37x | | |
| — | ScriptJSON / ScriptText | 58,629 / 161,494 | 10,096 / 77,323 | 5.81x / 2.09x | | |

各阶段的 Tier A 几何平均：阶段二 13.79x → 阶段三 14.66x → 终验 13.97x。终验时机器 load 约 5.5（阶段三 4.9），整体比阶段三低 3~5%，在噪声内，没有回退。
含 60 个函数的较大源码另测 `BuildProgram`：中位数 5.20 → 5.43 ms（+4.4%），分配 +7%，在 20% 预算内，因此没有引入惰性编译。
噪声：`BuildProgram` / `RunJSONCacheMiss` 每次迭代都重新编译，极差天然超过 10%（基线自身 12.6% / 15.3%），按中位数判定；Exec 组无噪声警告。

阶段二 spike 的 go/no-go：`ArithLoop` 当时 7.25x（< 8x 线），按约定停下交给你，你选了继续；4.2 融合完成后复核已到 11.8x。

## 3. 对照 `specs/automation/spec.md`

| 要求 / 场景 | 结论 | 依据 |
| --- | --- | --- |
| 语义保持：对拍集与原生一致、窄整数回绕、浮点与转换、命名类型 | 满足 | `TestAll`（`gofunction/testdata` 对拍集无任何改动，`testdata_test.go` 仅新增 3 行全局变量复位，用例数不减）、`diff_*_test.go`（`TestDiffNative*` 含变异自检）、`TestDiffContainers` / `TestDiffRange` / `TestDiffHostCalls` |
| 语义保持：运行时错误以 error 返回且**文案不变** | **基本满足，有 2 处有意偏差**（§4） | `TestGolden`：95 条金标由旧引擎生成，93 条逐字一致，2 条偏差 + 2 条旧缺陷修正登记在 `goldenDeviations` |
| 取消、超时、深度：紧循环取消、无限递归、取消后不污染 | 满足 | `TestRunJSON_ParentCancelStopsExecution`（阈值未放宽）、`TestCancelPollsAllLoopShapes` / `…CallEntry` / `…NotSwallowedByRecover`、`TestStackDepthErrorNotRecoverable` / `…RecoverRewindsTop` / `…HostCallbackRecursion` |
| 共享编译产物不可变、调用间隔离 | 满足 | `race_matrix_test.go: TestConcurrentSharedCompiledArtifacts`、`cachetest_test.go`、`perf-baseline/race-review.md`；`go test -race -count=3 ./...` 0 DATA RACE |
| 标量热路径稳态零分配 | 满足 | `alloc_test.go: TestScalarLoopAllocsIndependentOfN`（分配与 n 无关且 ≤16）、`TestScalarRecursionAllocsBounded`（fib(18) ≤16）；非 `-race` 下断言 |
| 性能门禁（A / B / C / 端到端 / 可复现 / 未达标如实记录） | 满足（见 §2） | `compare.py --gate final`；本报告 §1 如实写明只有 Tier A 达 10x |
| 公共 API 与宿主扩展点兼容 | 满足 | `facade_test.go`、`testdata/hostfn.go` / `stdlib.go`、`packages` / `importer` 包测试；`gofunction/go.mod` 无改动，仍只依赖 `golang.org/x/tools` 与 `json-iterator`，**未使用 `unsafe`** |

## 4. 行为变化（需要你知晓；除 §4.3 外都是修正缺陷）

1. **脚本无限递归**：改造前拖垮整个进程（Go 运行时栈溢出是不可恢复的 fatal，任何一个云函数都能让服务宕机）；现在在 50,000 层返回 `script call stack depth exceeded (limit 50000)`，经宿主回调的嵌套另设 5,000 层上限。
2. **取消、超时、深度超限对脚本不可恢复**：脚本的 `recover` 拿不到它们，展开时也不执行脚本的 `defer`（`TestCancelNotSwallowedByRecover`、`TestStackDepthErrorNotRecoverable`）。在 `RunJSON` 层面新旧引擎对「带 `recover` 的死循环被取消」都返回 `context canceled`（我用同一脚本在两棵树上实测过，各约 100 ms 返回）；旧引擎在脚本内部（`defer` 是否执行、`recover` 能否拿到）的表现我没有逐项特征化，所以这里只陈述新的保证，不断言旧行为。
3. **与「文案不变」字面不一致的两处**（都在 nil 指针解引用，金标 `err-nil-pointer-deref` / `err-nil-pointer-use`）：
   - `return *p`（p 为 nil）：旧引擎**静默返回 nil**（等于函数返回了错误类型的值）；现在报 `reflect: call of reflect.Value.Int on zero Value`，与旧引擎「取到后再使用」时的文案相同。
   - `x := *p; return x + 1`：旧引擎在使用点（加法，列 46）报错；现在在读取点（`*p`，列 33）报错。**行号与文案不变，列号更早**。
   这是融合标量读取的自然结果，我认为是改进，但它确实不是逐字相同；如果你要求连列号也不变，需要让读取推迟到使用点，代价是放弃这条融合。
4. `for range` 字符串的键是字节偏移（与 Go 一致；旧版本误给 rune 序号）；`for range` map 不再产出遍历期间、在被访问之前已删除的键（Go 语义）。
5. 闭包直接调用时 `caller` 取实际调用帧；融合后的 Load / Store panic 位置保持同一行、同一文案。

## 5. 改造中发现的既有缺陷

已修复（均有回归用例，`baseline.md` §缺陷表与差分集登记）：
1. 移位计数 ≥ 位宽或为负（负数现在 panic `negative shift amount`）。
2. `recover()` 在没有 panic 时返回非 nil。
3. `a[0], a[1] = a[1], a[0]` 因读取别名得到错误结果（金标 `val-swap-and-rotate`）。
4. 循环里的 Phi 换位 / 轮转（`a, b = b, a`）出错。
5. `for range` 字符串的键错用 rune 序号。
6. `for range` map 产出遍历中已删除的键。
7. 编译期 `programRegistry` 永久持有每个 `Program` 与整套 SSA（`BuildProgram` 持续泄漏；任务 2.1 删除，2,000 次编译后堆增长 54 MB → 约 0）。

**未修复，建议另开变更**：
1. **自引用结构体使整个进程崩溃**：`type N struct{ V int; Next *N }` 这类脚本类型在 `typeChange` 里无限递归，触发 Go 运行时 fatal（stack overflow），无法被 `recover`。新旧引擎行为相同；做金标时撞上的，因此该用例没有收录进金标。任何云函数都能借此让服务宕机，和无限递归是同一类风险，优先级不低。
2. **`typeCache` 无上限**：以 `go/types` 类型对象为键、只增不删的进程级表，类型种类很多的脚本流下会持续增长（本变更的探针上不构成主要泄漏，未做移除实验）。

## 6. 偏离设计与没做的

- **偏离 D8**（`design.md` 末尾有「实施偏离记录」，`tasks.md` 5.1 / 5.2 标题已改为实际范围）：没有独立的 `strs []string` 寄存器类（改为针对性的字符串快路径）；没有按元素类型的类型化切片访问（改为去掉重复开销）；对象表示仍是 reflect。
- `append(s, x)` 的变参临时数组（`new [1]T` + `IndexAddr` + `Store` + `Slice`）未融合——这是 `Slice100` 剩余 718 次分配的主要来源。
- 多块叶函数未内联（只内联单块纯标量叶函数，≤24 条指令）；`Fib18` 因此只有 4.18x。
- `RunJSON` 命中路径剩余的 34 个分配里，`Context` 取消机制（`WithDeadlineCause` / `AfterFunc` / 定时器，约 1/5）、`encoding/json` 编解码、`fork` + `replayInit` 是结构性成本；改取消机制会影响取消语义，本轮不动。
- **旧引擎没有整体删除**：`visitInstr` / `run*` 仍是未知指令回落与大量 `compile*` 不规则情形的慢路径（保证「慢路径 = 旧语义」），`runFrame` 供手工构造帧的测试用。只删了确认无引用且 0% 覆盖的部分（见 `perf-baseline/coverage.md`），覆盖率 83.0% → 87.0%（`internal/interp`），非测试代码 9,780 → 9,338 行。

## 7. 验证矩阵（任务 7.3）

| 项 | 结果 |
| --- | --- |
| `(cd gofunction && go test ./... -short -count=1)` / `go test -race -count=1 ./...` / `go vet ./...` / `gofmt -l .` | 全绿 / 为空 |
| 根模块 `CGO_ENABLED=1 go test ./internal/functionrun/ ./internal/api/functionhttp/ ./internal/app/`，含 `TestArchitectureGate` | 通过 |
| `./scripts/test.sh` | `all tests passed` |
| `scripts/examples-verify/verify.sh --ports 18090,18091` | **拆批跑 0 FAIL**：`--only shop,iot-telemetry,ops-assistant,community` → 2 PASS + 2 PARTIAL（LLM 等无 profile 时 SKIP，属预期，退出码 0）；`--only jd,wechat,x-feeds` → 3 PASS。**默认一次跑 7 站时最后三站 FAIL**：同一实例累计登录触发 `POST /v1/auth/login` 限流（HTTP 429），失败点在登录接口、与 `gofunction` 无关，但这条默认命令目前并不稳定 |
| `gofunction/go.mod` / `go.sum` | 无改动；根 `go.mod` / `go.sum` 的 `coder/acp-go-sdk` 改动在本会话开始前就存在（`gocloudagent` 的 ACP 内核替换），不是本变更引入 |
| `openspec validate accelerate-gofunction-interpreter --strict` | 通过 |

## 8. 需要你决定的事

1. **是否接受未达「全面 10 倍」**：Tier A 达标并超线；其余层 4~8 倍，`ScriptText` 2.09x。若要继续逼近，剩余收益最大的是：`append` 变参临时数组融合（Slice）、多块叶函数内联（Fib / 递归）、`RunJSON` 命中路径的取消机制成本。
2. **`optimize-perf-halve-codebase-and-verify-invariants` 的任务 5.6**：本变更取代了它（`proposal.md` 已说明），我**没有改动那个变更**；需要你确认是关闭它的 5.6、还是改写它的范围。
3. **是否另开变更**：自引用结构体崩溃（§5 未修 1，建议优先）、`typeCache` 上限、`verify.sh` 默认 7 站的登录限流。
4. **§4.3 的列号提前**是否接受。
5. 接受后执行 `openspec archive accelerate-gofunction-interpreter`（delta 合入 `specs/automation`）。本变更的所有改动**都还在工作区，没有提交也没有推送**。
