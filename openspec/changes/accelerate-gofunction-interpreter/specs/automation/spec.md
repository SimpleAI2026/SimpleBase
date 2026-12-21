# Spec Delta

## ADDED Requirements

### Requirement: 解释器优化保持脚本可观察语义

云函数解释器的任何性能优化 MUST NOT 改变脚本的可观察行为：返回值、`print` 输出、panic 与运行时错误的类型和文案、整数按类型宽度回绕、命名类型与方法分派、`defer` / `recover` / `go` / `select` 语义，以及宿主函数调用（定参、变参、宿主绑定首参）的结果。

#### Scenario: 对拍集与原生 Go 结果一致
- **WHEN** 运行 `gofunction/testdata` 对拍集，对每个导出函数比较解释器结果与同名原生 Go 方法的结果
- **THEN** 全部结果 `reflect.DeepEqual` 相等，对拍集用例数不减少

#### Scenario: 窄整数与无符号整数回绕
- **WHEN** 脚本对 `int8`、`int16`、`int32`、`uint8`、`uint16`、`uint32` 做加、减、乘、取负、左移、按位非，并覆盖最小值除以 `-1` 与位移位数不小于类型位宽的情形
- **THEN** 每个结果与原生 Go 的回绕结果逐位一致

#### Scenario: 浮点与转换
- **WHEN** 脚本对 `float32` 做连续运算，并在整型与浮点之间转换，输入含 NaN、±Inf、-0；浮点转整数且值超出目标范围时，Go 语言规范将结果定义为实现相关，不在本场景范围内
- **THEN** `float32` 每步运算后舍入到单精度，范围内的转换结果与原生 Go 一致

#### Scenario: 运行时错误以 error 返回且文案不变
- **WHEN** 脚本发生整数除零、切片越界、nil map 写入或 nil 指针解引用
- **THEN** 调用返回 error 而不是使进程崩溃，错误文案与优化前一致；脚本内 `recover()` 取到的是同一个 runtime error 值

#### Scenario: 命名类型保持
- **WHEN** 脚本对 `type Celsius float64` 之类的命名类型做运算、调用其方法，并把结果经 JSON 编码返回
- **THEN** 方法分派与 JSON 输出与优化前一致

### Requirement: 取消、超时与递归深度保持受控

优化后的执行路径 MUST 在每次循环回边与每次脚本函数调用处响应父 ctx 取消与内部 10 秒截止，脚本无限循环不得使调用无法返回。脚本递归超过解释器栈上限时 MUST 以可恢复错误返回，不得使进程崩溃或影响同进程其他调用。

#### Scenario: 紧循环响应取消
- **WHEN** 脚本执行单基本块的死循环（例如 `for {}`），调用方取消父 ctx
- **THEN** 调用返回取消错误，耗时不超过现有 `TestRunJSON_ParentCancelStopsExecution` 的阈值，该阈值不得放宽

#### Scenario: 无限递归
- **WHEN** 脚本无终止条件地递归调用自身
- **THEN** 调用返回指明栈深度超限的 error，进程继续存活，随后另一次正常调用返回正确结果

#### Scenario: 取消后不污染后续调用
- **WHEN** 一次调用在取消或栈深度超限后结束，随后在同一进程内再次执行同一脚本
- **THEN** 后续调用的结果与全新进程中一致

### Requirement: 共享编译产物不可变且调用间隔离

`RunJSON` 编译缓存命中时多个并发调用共享编译产物。优化引入的任何缓存、特化与调用点绑定 MUST 在编译完成后只读；每次调用的可变状态（寄存器、栈、Host 绑定、全局变量、输出缓冲）MUST 属于该次调用。

#### Scenario: 并发调用不串 Host
- **WHEN** 多个并发调用对同一源码使用不同的 Host 绑定，并在 `-race` 下执行
- **THEN** 每个调用只访问自己的 Host，且没有数据竞争报告

#### Scenario: 全局变量按调用隔离
- **WHEN** 同一源码的两次并发调用各自修改包级变量
- **THEN** 两次调用互不可见对方的修改，包级 `init` 对每次调用重放一次

### Requirement: 标量热路径稳态零分配

仅含布尔、整数、浮点运算与脚本函数调用的热路径，稳态执行 MUST NOT 产生随迭代次数或调用次数增长的堆分配。

#### Scenario: 循环分配与迭代次数无关
- **WHEN** 用 `testing.AllocsPerRun` 分别以 n=1,000 与 n=100,000 执行 `ArithLoop` 脚本
- **THEN** 两次的每次执行分配数相等，且均不超过 16

#### Scenario: 递归调用分配有界
- **WHEN** 执行递归深度为 18 的 `fib` 脚本
- **THEN** 每次执行的分配数不超过 16

### Requirement: 解释执行性能门禁

解释器 MUST 在固定基准套件上相对冻结基线达到分级加速比。基线与结果 MUST 可由仓库命令在同机复现，未达标 MUST 如实记录；不得以放宽基准、缩小输入或更换基线的方式宣称达成。

#### Scenario: 标量热循环与小函数（头条门禁）
- **WHEN** 对 Tier A 基准（`ExecArithLoop`、`ExecCall100` 及新增的 `GcdLoop`、`NestedLoop`、`FloatLoop`）与冻结基线比较中位数
- **THEN** 几何平均加速比不低于 10x，且每一项不低于 6x

#### Scenario: 递归与分派
- **WHEN** 对 Tier B 基准（`ExecFib18`、`ExecMethod100`、`ExecClosure100`）与冻结基线比较
- **THEN** 每一项不低于 3x，几何平均不低于 4x

#### Scenario: 内建容器、字符串与宿主调用
- **WHEN** 对 Tier C 基准（`ExecSlice100`、`ExecMap100`、`ExecString100`、`ExecExternal100`）与冻结基线比较
- **THEN** 每一项不低于 2x，几何平均不低于 3x

#### Scenario: 端到端
- **WHEN** 比较 `RunJSONCacheHit` 与 `RunJSONCacheMiss`、`BuildProgram`
- **THEN** `RunJSONCacheHit` 不低于 2x，`RunJSONCacheMiss` 与 `BuildProgram` 的耗时劣化不超过 20%

#### Scenario: 结果可复现
- **WHEN** 在冻结基线所用的机器与 Go 版本上按文档命令重跑基准（每项至少 5 次取中位数）
- **THEN** 同一代码两次运行的中位数偏差不超过 10%，比较脚本对同一份输出自比较得 1.00x 并以 0 退出

#### Scenario: 未达标如实记录
- **WHEN** 某一层未达门禁
- **THEN** 验收报告列出实测倍数与缺口，该层不得被宣称达成，是否接受由用户决定

### Requirement: 公共 API 与宿主扩展点保持兼容

优化 MUST NOT 改变 `gofunction` 门面导出、`RunJSON` 与 `RunJSONWithOptions` 的签名与错误哨兵、`importer` 注册方式、`host.Host` 注入语义与 `simplebase/sdk` 行为；`value` 与 `internal/interp` 的内部类型可重构。

#### Scenario: 门面契约不变
- **WHEN** 不修改 `facade_test.go` 与 `sdk_binding_test.go`，在 `gofunction` 模块内运行 `go test ./... -short`
- **THEN** 全部通过

#### Scenario: 宿主函数与绑定不变
- **WHEN** 运行 `testdata/hostfn.go`、`testdata/sdk.go` 对应的用例，以及根模块的 `internal/functionrun` 与 `internal/api/functionhttp` 测试
- **THEN** 全部通过，无需修改这些调用方
