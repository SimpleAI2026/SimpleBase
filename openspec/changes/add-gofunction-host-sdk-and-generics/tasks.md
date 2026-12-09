# Tasks

## 1. 泛型基础（先做，改动小且能立刻验证）

- [x] 1.1 `internal/interp/program.go`：`BuildProgram` 与 `compileOnly` 的 `mode` 追加 `ssa.InstantiateGenerics`。
- [x] 1.2 回归确认：`go test ./...` 全绿；`internal/interp` 既有快照/计数型断言（`bench`、`cheap_test.go`）无回归；记录 `internal/interp` 用时变化。
- [x] 1.3 新增 `internal/interp/generics_test.go`：表驱动，逐条锁定 §0.1 的九种场景（显式实例化、结构体字段、`~` 约束、接口约束方法、泛型方法、双实例化、map 值类型、递归、别名）。`~` 约束与双实例化在修复前必须失败、修复后通过。
- [x] 1.4 复核 `ValidateHTTPFuncs` 对泛型源码的过滤：`fn.Object() == nil` 是否把实例化函数当普通成员；若会误报，改为按 `fn.Type().(*types.Signature)` 判定并加用例。

## 2. 脚本自定义结构体的反射布局

- [x] 2.1 `internal/interp/type.go` 的 `*types.Struct` 分支：未导出字段生成稳定的导出化合成名（`f<i>_<name>`），保持索引不变。
- [x] 2.2 复核按名取字段的路径：`eval.go` 的 `compileField`/`compileFieldAddr` 必须按索引；`value/external.go` 的 `MethodByName` 只对宿主类型生效。加一条回归用例：`type stack struct{ items []int }` + 指针接收者方法。
- [x] 2.3 未导出字段 + `json` tag 的用例：`type resp struct{ total int \`json:"total"\` }`，断言 `encoding/json` 编解码按 tag 工作。
- [x] 2.4 泛型实例化后具体结构体的接口断言用例：`any → Pair[string,int]`，comma-ok 两分支。

## 3. 宿主 SDK 绑定

- [x] 3.1 `gofunction/host/host.go`：定义 `Host` 接口、`Rows` 类型与错误哨兵（`ErrHostUnavailable`、`ErrForbidden`）。
- [x] 3.2 `gofunction/internal/interp`：`Context` 增加 `Host any`；`RunJSONWithOptions` + `Options{Host}`；`callExternal` 前做首参注入（按 `reflect.Type` 缓存探测结果，未命中走原分支）。
- [x] 3.3 `gofunction/packages`：新增 `simplebase/sdk` 静态注册，代理函数首形参为 `host.Host`；`import "simplebase/sdk"` 能被 `autoImport` 识别（包名 `sdk`）。
- [x] 3.4 `gofunction` 对外门面：`RunJSONWithOptions`、`Options`、`host` 类型别名；`RunJSON` 保持不变（内部转调，Host 为 nil）。
- [x] 3.5 单元测试（`gofunction` 内）：用 host 桩断言参数透传、错误透传、host 未注入时 `ErrHostUnavailable`；同一源码两次不同 host 的隔离用例。

## 4. 宿主侧实现与装配

- [x] 4.1 `internal/app/gofunction_host.go`：`projectHost` 实现 `host.Host`；SQL 经 `godatabase/sqlguard.Validate` + lease 执行；KV 与对象存储接既有进程内服务。
- [x] 4.2 `internal/functionrun`：`Request` 增加 `Permissions []auth.Permission`；`Runner` 增加 `HostFactory`；`Run` 调 `gofunction.RunJSONWithOptions`。
- [x] 4.3 `internal/app/assemble_api.go` 装配 `HostFactory`；cron（`cron_runner.go`）与 trigger 路径传系统主体对应权限。
- [x] 4.4 `internal/api/functionhttp` 的 `/go`、`test` 路径从 principal 取权限传入；只读 Key 调写入口必须失败。
- [x] 4.5 集成测试：`functionrun` 层用真实 sqlite 库验证读/写/越权/多语句/跨项目；缓存命中隔离（同源码两项目）。

## 5. testdata 场景

- [x] 5.1 `testdata/generics.go`：九个 `(__testSet)` 用例（对应 1.3），走双执行对照。
- [x] 5.2 `testdata/sdk.go`：`SDKQuery`、`SDKExec`、`SDKKV`、`SDKObject`、`SDKUnavailable`；由 `TestTestdataScripts` 注入 host 桩执行。
- [x] 5.3 `testdata/sqlguard.go`：`RejectMultiStatement`、`RejectNUL`、`RejectWriteOnReadOnly`，断言错误可定位。
- [x] 5.4 `testdata/limits.go`：`TimeoutInterrupt`、`PrintOutputCap`、`ConcurrencySlot`，与 GF-RUN-01..04 对齐。
- [x] 5.5 `internal/interp/testdata_test.go` 的 `TestTestdataScripts` 表新增 `sdk`、`sqlguard`、`limits` 条目。

## 6. 文档与验收

- [x] 6.1 `gofunction/README.md`：「脚本语言能力」补泛型；「限制」删除泛型相关条目并新增「未导出字段按索引访问」说明；新增「数据 SDK」一节（方法、权限、边界）。
- [x] 6.2 `docs/automation/gofunction.md` 与 `gofunction-invoke.md`：分别写标准库子集与数据 SDK，说明权限与不可用能力。
- [x] 6.3 `openspec validate add-gofunction-host-sdk-and-generics --strict` 通过。
- [x] 6.4 最终验证：`(cd gofunction && go build ./... && go vet ./... && go test ./...)`、根模块 `go build ./... && go vet ./... && go test ./internal/app ./internal/functionrun ./internal/api/functionhttp`、架构门禁 `go test ./internal/app -run TestArchitectureGate`。
