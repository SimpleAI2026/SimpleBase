# Proposal

## Why

云函数（`gofunction` 解释器）在生产路径 `RunJSON` 上跑的是用户脚本，CPU 密集脚本比原生 Go 慢两个数量级：2026-12-20 同机实测 `ScriptFib22` 6.84 ms 对 `NativeFib22` 36.6 µs（约 **187 倍**），`ExecArithLoop(1000)` 156 µs 且每次执行 **1,829 次堆分配**。云函数有 10 s 截止与全局并发槽位，解释器越慢，同样的并发槽位能服务的请求越少、脚本越容易撞上超时。

此前几轮优化（`bench_report.md` P0–P3、v6.5）已把低垂的果实摘完：frame 池化、槽位化、指令预编译、编译缓存。再往下的成本是结构性的，CPU profile 直接指出了位置：

- **每个标量运算都在装箱**：槽位是 `value.Value` 接口，里面装 24 字节的 `reflect.Value`，超出 ±4096 单例表的整数结果每次都要堆分配（`ArithLoop` 剩余 98% 的分配来自此处），并且每次运算还要调用 `reflect.Type.PkgPath()` 判断是否命名类型（约 9%）。
- **热路径上仍有查表**：`frame.get` 慢路径、布局缓存、函数缓存、常量缓存都是 map / `sync.Map`，`Fib18` 约 17%、`ArithLoop` 约 24% 的 CPU 耗在 map 查找上。
- **宿主调用与容器操作全走 `reflect`**：`External100` 每次调用 6 次分配、`Slice100` 每 100 次 append/读取 2,438 次分配。

在途变更 `optimize-perf-halve-codebase-and-verify-invariants` 的任务 5.6 已为值层重构立项，但目标只有 `Fib18 ≤ 0.7 ms`（≥2.5x），且其依据是「仅替换 Value 为 tagged union，上限 2–3x」。本变更给出一个不同的方案（只把**标量**去装箱，引用类型保持原状）和一个更高、**分级**的目标，并取代该任务。

## What Changes

- **建立可复现的基线与门禁**：补充标量 kernel 基准，冻结基线（原始输出、环境、提交号），提供比较脚本按层判定；没有基线与差分对照之前不动热路径。
- **阶段一（保持值表示）**：调用点编译期预绑定被调函数；类型转换器按类型预解析；用按入口分配的帧栈取代 `sync.Pool` frame；取消检查改为原子标志位，在循环回边与函数调用处轮询。
- **阶段二（核心）**：标量（布尔、整数、浮点）改存无装箱寄存器文件，按静态类型规范化位模式；指令改为按类型特化（泛型生成）并做常见融合（比较+分支、立即数运算、Phi 并行移动）；调用经寄存器直传参数；小的静态叶函数在编译期内联。每条指令保留「装箱兜底」实现，逐类替换，任一时刻全量测试可跑。
- **阶段三（容器/字符串/宿主）**：字符串寄存器类；按静态元素类型特化切片/数组/map 的常见操作；按签名特化常见宿主函数调用，其余回落 `reflect.Call`。
- **RunJSON 命中路径**：剖析并去掉可避免的分配（Context 创建、fork、JSON 编解码）。
- **定义分级验收**（见 `specs` 与 `design.md`）：标量热循环/小函数 **≥10x**（头条门禁）；递归与分派 ≥3x；内建容器/字符串/宿主 ≥2x；RunJSON 命中 ≥2x。这些数字是门禁而非保证，**阶段二 spike 设有 go/no-go 检查点**，未达线即停下与用户重新确认。
- **顺带的行为变化（需明确）**：脚本无限递归目前在代码中没有任何深度上限（grep 无命中，实施任务 1.5 会实测确认），帧栈引入后必须定义上限：超限以可恢复错误返回，而不是拖垮进程。
- 内部 `value` 与 `internal/interp` 类型可重构（根模块对 `gofunction/value` 零引用）；对外门面、`RunJSON*` 签名、错误哨兵、`importer` 注册方式与 `simplebase/sdk` 行为不变，**无对外 BREAKING**。不新增第三方依赖，不引入 `unsafe`（如需，另行评审）。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `automation`：新增云函数解释器的优化约束——语义保持、取消/超时/递归深度受控、共享编译产物不可变、标量热路径稳态零分配、分级性能门禁、公共 API 兼容。现有五条要求不变。

## Impact

- **代码**：`gofunction/internal/interp`（`layout.go`、`compile.go`、`compilefast.go`、`call.go`、`frame.go`、`eval.go`、`instruction.go`、`jsonrun.go`、`program.go`、`runframe.go`）、`gofunction/value`（内部重构）、`gofunction/packages` 与 `importer`（只读取注册函数签名用于特化，注册方式不变）、`gofunction/bench`（基准与比较脚本）。
- **文档**：`gofunction/README.md`（工作原理、限制）、`gofunction/bench_report.md`、`gofunction/bench/README.md`。
- **不变**：HTTP 路由与错误形状、`internal/functionrun` 与 `internal/api/functionhttp` 的调用契约、`go.mod` / `go.sum`、架构门禁（`gofunction` 仍只依赖自身）。
- **与在途变更的关系**：取代 `optimize-perf-halve-codebase-and-verify-invariants` 的任务 5.6；该变更的模块规模预算需与本变更的净增代码协调（见 `design.md` 开放问题）。本变更不改动那个变更的文件，任务 5.6 的标记留待用户确认。
