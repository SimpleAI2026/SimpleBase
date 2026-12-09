# Design

## 0. 实测基线（2026-12-04，本机）

### 0.1 泛型：现在哪里坏了

`internal/interp/program.go` 的 `ssautil.BuildPackage` 使用 `ssa.SanityCheckFunctions | ssa.BareInits`，**没有** `ssa.InstantiateGenerics`。SSA 因此保留类型参数，`typeChange` 把 `T` 折叠成 `interface{}`。逐个场景实测（`BuildProgram` + `Program.Run`）：

| 场景 | 未开启 InstantiateGenerics | 开启后 |
| --- | --- | --- |
| `Map[T,R]` 显式实例化 `Map[int,string]` | 通过 | 通过 |
| 泛型结构体 `Pair[K,V]` 字段访问 | 通过 | 通过 |
| 约束 `~int \| ~float64` 的 `Sum[T]` | **静默返回 nil** | `6` |
| 约束接口 `Stringer` 上 `v.String()` | panic `method String not found` | `"ok"` |
| 泛型方法 `Box[T].Get()` | panic `StructOf: field "v" is unexported` | 同左（未导出字段问题） |
| 同名泛型两次实例化（`Get[int]` + `Get[string]`） | panic `Convert: struct{V int} → struct{V interface{}}` | `2` |
| 泛型 `map[K][]V` 累加 | 通过 | 通过 |
| 泛型递归 `Reduce[T]` | 通过 | 通过 |
| 泛型别名 `type List[T] = []T` | 通过 | 通过 |

结论：**开启 `InstantiateGenerics` 修掉四类中的三类**（约束方法调用、多实例化、`~` 约束的静默错误值）。剩下的未导出字段问题与泛型无关——非泛型脚本结构体同样复现：

```
type stack struct{ items []int }   // 非泛型
→ recover: panic: reflect.StructOf: field "items" is unexported but missing PkgPath
```

补 `PkgPath` 后错误前进一步：

```
→ panic: reflect: unknown method using value obtained using unexported field
```

即：`reflect.StructOf` 造出的类型带 PkgPath，但 `reflect.Value.MethodByName` 只放行「当前包」的未导出成员，而 interp 永远是外部包。**这条路走不通**，见 §2.2。

### 0.2 宿主能力：现在缺什么

- `importer.Registry` 是进程级全局表且默认禁止重复注册（`registry.go:100`）。`NewImporter` 直接拿 `GlobalRegistry`，没有「按 Program 叠加」的入口 → 无法为单次调用注入带项目/权限的绑定。
- `callExternal` 只接受 `(fn reflect.Value, args []value.Value)`，没有 frame/context 参数 → 宿主函数拿不到本次调用的请求上下文与凭证。
- `RunJSON` 走 `programCache`（`jsonrun.go:230`），命中后 `fork()` 共享 `importer` → **任何写进 importer 的绑定都会被下一个请求复用**，直接串项目。
- 云函数执行入口（`functionrun.Runner.Run`）当前只传 `ProjectID/FuncFile/FuncExport/Input/Channel`，没有权限位。

## 1. 宿主 SDK 绑定

### 1.1 形态

脚本侧的 API 面（`simplebase/sdk`）：

```go
import "simplebase/sdk"

func Handler(req Req) Resp {
    rows, err := sdk.Query("SELECT id FROM tasks WHERE done = ?", false)
    n, _ := sdk.Exec("UPDATE tasks SET done = 1 WHERE id = ?", rows[0]["id"])
    _ = sdk.KVSet("last_run", "ok", 3600)
    _, _ = sdk.PutObject("reports/"+req.Day+".json", body, "application/json")
    return Resp{Rows: n}
}
```

约束：

- **只操作本项目**。绑定的项目 ID 来自本次调用，脚本传不进第二个项目；跨项目调用 MUST 返回错误。
- **与 HTTP 同源**。`Query/Exec` 经 `godatabase/sqlguard` 与 `godatabase` lease 执行，MUST NOT 绕过只读通道限制；KV 与对象存储走进程内既有服务，MUST NOT 重新发 HTTP。
- **MUST NOT 携带密钥**。绑定内部只持有 lease 与主体标识，MUST NOT 把 API Key、JWT 原文暴露给脚本（脚本可以 `print` 任何值，`print` 走 `Context.writeOutput`，最终可能进日志）。
- **默认拒绝**。调用方没有 `database:read` / `database:write` 时对应方法返回错误，不降级为系统权限。定时任务与触发器使用各自系统主体（`system:cron`、`system:trigger`），按现有规则授予项目内读写。

### 1.2 注入路径（关键：绕开编译缓存）

不能用「每次调用注册一个包」：`programCache` 的 `fork()` 共享 importer，注册进去的绑定会被后续请求复用（串项目）。方案是**静态注册 + 运行期取值**：

1. `gofunction` 新增 `host` 子包，只定义接口：

```go
package host

type Rows []map[string]any

// Host 由宿主实现；每次调用一个实例。
type Host interface {
    ProjectID() string
    Query(ctx context.Context, sql string, args []any) (Rows, error)
    Exec(ctx context.Context, sql string, args []any) (int64, error)
    KVGet(ctx context.Context, key string) (string, bool, error)
    KVSet(ctx context.Context, key, value string, ttlSeconds int) error
    PutObject(ctx context.Context, key string, data []byte, contentType string) error
    GetObject(ctx context.Context, key string) ([]byte, error)
}
```

2. `packages` 静态注册 `simplebase/sdk` 的一组**代理函数**，首个形参类型为 `host.Host`：

```go
funcObj("Query", func(h host.Host, sql string, args []any) (host.Rows, error) { ... })
```

3. `interp` 在 `callExternal` 前做一次「首参注入」：若目标函数的第 0 个形参实现 `host.Host`，则由当前 frame 的 `Context` 取出本次调用的 host 值填入，脚本可见的参数从第 1 个开始。签名探测结果按 `reflect.Type` 缓存，热路径零额外分配。

4. 本次调用的 host 值挂在 `interp.Context` 上（新增 `Context.Host any`），由 `RunJSONWithOptions` 写入：

```go
func RunJSONWithOptions(ctx context.Context, seqid, fname, source, funcName string, body []byte, opts Options) ([]byte, error)

type Options struct { Host host.Host }
```

因为 host 存在 `Context`（每次 Run 新建）而非 `Program`/`importer`，编译缓存命中路径天然隔离：`fork()` 只共享不可变产物。

5. 装配落在 `internal/app`（新文件 `assemble_gofunction_host.go`）：构造一个实现 `host.Host` 的 `projectHost`，内部持有 `godatabase` lease（读走只读句柄、写走可写句柄）与 `objectstore`/`kv` 适配器。`internal/functionrun.Runner` 增加 `HostFactory` 字段，`Request` 增加 `Permissions []auth.Permission`；cron/trigger 路径传 `auth.ActorCron` / `auth.ActorTrigger` 对应的最小权限集合。

> 依赖方向：`gofunction` 只 import `gofunction/host`，实现留在根模块，`TestArchitectureGate` 的 `archNestedModules["gofunction"]` 无需放宽。

### 1.3 备选（若首参注入不可接受）

给 `host` 加一个包级 `Install(factory)`，每次 Run 前写入 goroutine-local 的 `sync.Map[seqid]Host`。缺点：需要额外一次登记/清理、并发生命周期难保证。仅作为退路，不首选。

## 2. 泛型

### 2.1 编译期：开启 `InstantiateGenerics`

`internal/interp/program.go` 两处 `mode`（`BuildProgram` 与 `compileOnly`）改为：

```go
mode := ssa.SanityCheckFunctions | ssa.BareInits | ssa.InstantiateGenerics
```

代价与风险：

- SSA 产物变大（每个实例化一份函数体）。实测 `go test ./...` 全绿，`internal/interp` 11.5s（基线同量级）。
- `programCache` 的 key 是 `sha256(fname + source)`，实例化后的产物仍只依赖源码，缓存语义不变。
- `ValidateHTTPFuncs` 里 `fn.Object() == nil` 的过滤要复核：实例化函数在 Members 里是否以 `foo[int]` 名字出现，会不会被误判为「导出函数签名不合规」。实测 `ValidateHTTPFuncs` 对泛型源码未报错，但需要在 §2.3 的校验改动里显式加一条用例锁住。

### 2.2 运行期：脚本自定义类型不要走 `reflect.StructOf` 的未导出字段

结论（§0.1 实测）：`StructOf` + `PkgPath` 之后仍然在 `MethodByName` 处被反射拒绝，**这条路无法修好**。可选方案：

| 方案 | 做法 | 代价 |
| --- | --- | --- |
| A（推荐） | 脚本定义的结构体一律用**导出化字段名**布局 `StructOf`（未导出 `items` → `f0_items`），字段访问本就按索引（`compileField`/`FieldAddr` 用 `index`），语义不变 | 需要确认没有按名取字段的路径（`eval.go` 的 `*ssa.Field` 用 `Field` 索引，符合） |
| B | 脚本类型改用解释器自己的 `structValue`（字段名→值 map），不再借 reflect 结构体 | 改动面大：`typeChange`、`Field/FieldAddr`、`Convert`、接口装箱全部要跟着改 |
| C | 保存时就拒绝含未导出字段的类型 | 太严：脚本里 `type stack struct{ items []int }` 是自然写法，且当前大量内部辅助类型都会踩 |

按 A 落地：在 `typeChange` 的 `*types.Struct` 分支里，对未导出字段生成合成导出名（保持索引稳定），并在 `*ssa.Field`/`FieldAddr` 执行处断言「按索引而非按名」——`eval.go:compileField` 已是索引路径，加一条回归用例即可。

同时给 `typeAssert`/`ChangeInterface` 补一条用例：泛型实例化后的具体结构体在接口里的断言（`any → Pair[string,int]`）。

### 2.3 校验：把问题提前到保存

`ValidateHTTPFuncs` 目前靠 `safeTypeChange` recover 把 `typeChange` 的 panic 变成错误。开启实例化后，泛型实例化的类型参数是具体的，`safeTypeChange` 能真正判定「能不能用」。新增规则：

- 入参/返回为**含类型参数的命名类型**（`Stack[T]` 之类未被实例化）→ 报错「泛型类型必须实例化，例如 `Stack[int]`」。
- 入参/返回为实例化后的具体类型 → 通过，且在 `FuncInfo.ParamType` 里输出具体形态，便于前端显示。

## 3. testdata 扩展

沿用既有的「双执行对照」约定：`testdata/*.go` 里写成 `func (__testSet) Xxx() interface{}`，`testCase` 把 `func (__testSet)` 替换成 `func ` 后由解释器跑一遍、再反射调原生方法跑一遍，`reflect.DeepEqual` 比对。新增文件与用例：

| 文件 | 用例 | 观察点 |
| --- | --- | --- |
| `generics.go` | `GenericMap`、`GenericReduce`、`GenericConstraintSum`、`GenericTwoInstances`、`GenericInterfaceConstraint`、`GenericRecursive`、`GenericAlias`、`GenericStructFields`、`GenericMethod`（用导出字段版本） | 与原生结果逐项相等；覆盖 `~` 约束、接口约束、两次实例化、别名 |
| `sdk.go` | `SDKQuery`（桩 host 返回固定行）、`SDKExec`、`SDKKV`、`SDKObject`、`SDKCrossProjectDenied`、`SDKReadOnlyDenied` | 用测试内 host 桩注入，断言参数透传与错误语义 |
| `sqlguard.go` | `RejectMultiStatement`、`RejectWriteOnReadPath`、`RejectNUL` | 绑定层拒绝，错误可定位 |
| `limits.go` | `ConcurrencySlot`、`TimeoutInterrupt`、`PrintOutputCap` | 与既有 GF-RUN-01/02/03/04 一致 |

`testdata/sdk.go` 与 `generics.go` 需要 `TestTestdataScripts` 里新增对应条目（脚本级，不走 `__testSet` 对照，因为宿主桩只在测试进程里存在）。`generics.go` 走对照，`sdk.go` 走脚本级用例。

## 4. 兼容性

- `Run`、`BuildProgram`、`RunJSON`、`ParseFuncList` 的签名全部不变；新增 `RunJSONWithOptions`、`Options`、`host` 包。
- `programCache` key 不变，但在 §2.1 改动后旧缓存条目（进程内）行为仍正确，因为缓存只在进程生命周期内存在。
- 开启 `InstantiateGenerics` 后，同一份源码的 SSA 结构变化 → `internal/interp` 的既有快照/计数型测试（如 `bench` 的 allocs 断言）需要复跑确认；实测 `go test ./...` 通过，`bench_report.md` 的分配数需重新采集。

## 5. 风险

| 风险 | 处理 |
| --- | --- |
| 首参注入改变 `callExternal` 热路径 | 类型探测结果按 `reflect.Type` 缓存；无 `host.Host` 首参时走原分支，加基准对比 |
| 缓存命中导致绑定串项目 | host 只存在 `Context`；加一条回归用例：同一段源码、两次不同项目调用，断言各自只看到自己的数据 |
| 导出化字段名与 JSON 标签冲突 | 只改 `StructOf` 的字段名，不改 `types.Struct` 的 tag/源名；`encoding/json` 走 tag，不受影响。加用例锁住「未导出字段 + json tag」 |
| 泛型实例化撑大 SSA | 观察 `programCache` 内存；`SetProgramCacheLimit` 已经是逃生口，必要时在文档里下调默认值 |
