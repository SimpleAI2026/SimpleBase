# 任务 7.1：清理前后的覆盖率

口径：`(cd gofunction && go test -short -count=1 -coverprofile=… [-coverpkg=./...] …)`，同一台机器、同一组测试
（清理后多出的只有金标对拍 `TestGolden`，两侧都已包含，清理前的数值是金标加入之后、删除旧路径之前测的）。

| 范围 | 清理前 | 清理后 |
| --- | --- | --- |
| `internal/interp`（本包测试，本包语句） | 83.0% | **87.0%** |
| 整个 `gofunction` 模块（`-coverpkg=./...`） | 83.6% | **86.9%** |

覆盖率上升是因为删掉的都是 0% 的代码（没有任何测试、也没有任何生产路径执行到它）；没有靠删测试来保数字。

## 删除了什么（非测试代码 9,780 → 9,338 行，−442；测试 −7 行）

| 删除项 | 依据 |
| --- | --- |
| `compile.go`：`compilePhi` / `compilePhiSlow` / `compileScalarPhi` 及 `case *ssa.Phi` | 生产路径恒有布局，块首 Phi 由前驱在边上并行搬运，不生成 step；三者覆盖率 0% |
| `compilefast.go`：`binopSpecialized` | 标量 BinOp 已被 `compileScalarBinOp` 全部接走，覆盖率 0% |
| `compileops.go`：`intArith / uintArith / floatArith / intCmp / uintCmp / floatCmp / intShift / uintShift` 与 `binFast` | 仅被 `binopSpecialized` 使用；保留 `intConverter / uintConverter / floatConverter`（`scalar.go` 在用） |
| `eval.go`：`binopShiftFast` | 移位恒为标量寄存器运算；`binopFast` 遇到移位直接交通用 `binop` |
| `instruction.go`：`runIndex / runField / runNext / runChangeType / runChangeInterface` 及 `visitInstr` 对应 case | `compileInstr` 对这五类指令都有专用编译函数，覆盖率 0%，无其他引用 |
| `layout.go`：`frame.prepareEnv`、`scalar.go`：`scalarType.norm` | `deadcode -test` 报告连测试也不可达 |
| `diff_programs_test.go`：`nPointerSwap` | 无人引用的测试辅助函数（`deadcode -test` 报告） |

## 刻意保留、仍为 0% 的代码（不是遗漏）

- `closure.go` 的 `value.Value` 接口适配方法：满足接口所必需。
- `eval.go` 的 `shiftInt / shiftUint / convTyped`：仍被通用 `binop` / `unop` 链引用，那条链是指针 / 接口 / complex 等
  非标量运算以及无布局手工构造帧的兜底，保留语义完整性；在生产路径上标量移位走寄存器通道，不会执行到这里。
- `scalarops.go` 的 `cmpBool`：布尔比较编译器目前不生成这条路径，保留是为了 `cmpSigned/cmpUnsigned/cmpFloat/cmpBool` 同构。
- `program.go` 的 `RunInParentContext`（公共 API）、`runtime.go` 的 `Runtime.Cleanup`（AGENTS.md 明确的预留空实现）。

## 旧引擎并未整体删除

`visitInstr` 与其余 `run*` 仍被两处引用：`compileInstr` 对未知指令的回落，以及大量 `compile*` 在不规则情形下的慢路径
（例如 `compileLookup` 的反射兜底）；`export_test.go` 的 `runFrame` 供 `call_test.go` / `gaps_test.go` /
`interp_path_test.go` / `runframe_test.go` 这类手工构造帧的测试使用。整体删除需要重写这些慢路径与测试，
超出本变更范围且会削弱「慢路径 = 旧语义」这条等价保证，因此只删除确认无引用、无覆盖的部分。

## 金标

`testdata/golden/golden.json`：95 条（编译期错误 14、运行期错误 35、正常返回 46；另有 14 条带 print 输出，与前三类有交叉），
由**旧引擎树**（`git archive HEAD gofunction`）生成。新引擎与之逐字一致，**4 条有意偏差**登记在
`golden_cases_test.go` 的 `goldenDeviations`（每条写明原因与新引擎期望记录）：

| 用例 | 旧引擎 | 新引擎 | 说明 |
| --- | --- | --- | --- |
| `err-negative-shift` | `1 << -1` 得 MinInt64 | panic `negative shift amount` | 旧引擎缺陷（任务 4.x 已修） |
| `val-swap-and-rotate` | `s[0], s[3] = s[3], s[0]` 得 `[… 4 4]` | `[… 4 1]` | 旧引擎读取别名缺陷（已修） |
| `err-nil-pointer-deref` | `return *p` 静默返回 nil | 报 `reflect.Value.Int on zero Value` | 旧引擎缺陷；报错文案与旧引擎「取到后再使用」一致 |
| `err-nil-pointer-use` | 在使用点（加法，列 46）报错 | 在读取点（`*p`，列 33）报错 | 行号、文案不变，只是更早更准 |

另有一条自引用结构体用例（`type N struct{ Next *N }`）**未收录**：新旧引擎的 `typeChange` 都会无限递归并以 Go 运行时
fatal（stack overflow）杀掉整个进程，无法在进程内断言，列入 `report.md` 的既有缺陷与后续项。
