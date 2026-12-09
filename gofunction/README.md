# gofunction

基于 SSA + reflect 的 Go 脚本解释器。将一段 Go 源码经 `golang.org/x/tools/go/ssa` 编译为 SSA，再按指令用反射解释执行，从而在**不调用 `go build` / 不启动子进程**的情况下运行用户脚本，并把宿主（host）函数、变量、常量、类型注入脚本环境。

本包是**独立 Go 模块** `github.com/linkxzhou/SimpleBase/gofunction`（Go 1.25，自带 `go.mod` / `go.sum`），不 import 主模块的任何包。主模块通过 `replace github.com/linkxzhou/SimpleBase/gofunction => ./gofunction` 引用，业务代码的 import 路径不变。

## 目录结构

```text
gofunction/
  gofunction.go  jsonrun.go   # 公共 API 门面（类型别名 + 薄转发），宿主只 import 这里
  facade_test.go              # 门面契约测试（转发、别名、错误哨兵同一性）
  internal/interp/            # 解释器实现：SSA 编译、指令执行、槽位布局、执行器池
    program.go call.go eval.go instruction.go compile.go runframe.go frame.go
    layout.go valuecache.go type.go runtime.go executor.go jsonrun.go
    gofunction.go                                                  # Run / ParseFuncList / SetLogger
  importer/                   # 宿主包注册与 go/types Importer（公开扩展点）
  packages/                   # 标准库注册，blank-import 生效（公开扩展点）
  value/                      # 解释器值抽象（主要内部使用）
  testdata/                   # 对拍集与用法样本，由 go test 加载
  bench/                      # 性能对照：进程内基准 + HTTP 压测服务（net/http，无额外依赖）
  cmd/                        # 命令行入口（run / check / list / packages）
```

分层规则：`internal/interp` 不 import 门面；门面只做别名与转发；`importer` / `packages` / `value`
三者互不依赖，也不反向依赖实现。解释器实现全部集中在 `internal/interp` 内——指令执行器
与 `frame` 的未导出字段深度耦合，拆分反而需要导出大量内部符号，因此按「一个包内按文件分职责」
组织（`compile.go` 编译期预编译、`eval.go` 运算、`call.go` 调用、`layout.go` 槽位布局等）。

## 安装与导入

```go
import "github.com/linkxzhou/SimpleBase/gofunction"

// 空白导入，在 init() 中向 importer.GlobalRegistry 注册标准库符号。
// 脚本里要 import fmt / strings / encoding/json 等，必须先 blank-import 本包。
import _ "github.com/linkxzhou/SimpleBase/gofunction/packages"
```

只跑纯语言特性（算术、`if`/`for`、slice/map、channel、闭包等、不 `import` 外部包）时可以不导入 `packages`。只要脚本引用了已注册包（含 `autoImport` 自动补全的包名），就必须 blank-import `packages`（或自行 `importer.RegisterPackage`）。

## 快速开始

```go
package main

import (
	"fmt"
	"log"

	"github.com/linkxzhou/SimpleBase/gofunction"
)

func main() {
	src := `package main
func add(a, b int) int { return a + b }
`
	result, err := gofunction.Run("seq-1", src, "add", 1, 2)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result) // 3
}
```

完整可运行样本见 [`testdata/hello.go`](testdata/hello.go)，由 `go test . -run TestTestdataScripts/hello` 加载执行。

## 命令行（cmd）

```bash
cd gofunction
go run ./cmd run   -f script.go -func Hello -body '{"name":"x"}'   # 不带 -f 时读 stdin
go run ./cmd check -f script.go     # 校验导出函数符合 HTTP+JSON 约定
go run ./cmd list  -f script.go [-all]
go run ./cmd packages               # 已注册的宿主包
go build -o gofunction ./cmd        # 产出二进制
```

`run` 走 `RunJSON`：目标须是包级导出函数，恰好 1 入参 1 返回值；退出码 0 成功、1 执行失败、2 用法错误。

## 工作原理（简图）

```
Run / Executor.Execute
  └─ BuildProgram
       parser.ParseFile → autoImport（按未解析标识符补 import）
       ssautil.BuildPackage（Importer = importer.NewImporter）
       运行包级 init
  └─ Program.Run / RunWithContext
       callSSA → runFrameCompiled（预编译指令闭包，操作数槽位号编译期固化）
       外部函数走 callExternal（reflect.Call 已注册的宿主实现）

RunJSON（生产路径）
  └─ 编译缓存（LRU，默认 128 项，SetProgramCacheLimit 可调/关闭）
       命中：fork 共享不可变产物（SSA/槽位布局/块缓存）
            + replayInit（globals 每 fork 一份 + 包级 init 重放）
       未命中：compileOnly 全量编译后入缓存
  └─ RunInParentContext → 解释执行 → 结果 JSON 编码
```

`seqid` 只是调用方传入的序列号（请求 ID 等），解释器本身不强制格式；空字符串也可以。`BuildProgram` 在 `Executor` 内部若未设置则会生成 `seq-` + 随机 hex。

---

## 公共 API（均来自源码，未编造）

### 编译与执行

| API | 说明 |
| --- | --- |
| `Run(seqid, sourceCode, funcName string, params ...interface{}) (interface{}, error)` | 编译整个源文件并执行名为 `funcName` 的函数。内部即 `BuildProgram` + `Program.Run`。 |
| `BuildProgram(seqid, fname, sourceCode string, packages ...*ssa.Package) (*Program, error)` | 把**单个**源文件编成 `*Program`。`fname` 用作解析文件名（实际为 `fname+".go"`）。可变参数 `packages` 是其它已编译脚本的 `*ssa.Package`（跨 Program 调用），**不是**宿主标准库。 |
| `(*Program).Run(seqid, funcName string, params ...interface{}) (interface{}, error)` | 执行已编译程序中的函数。 |
| `(*Program).RunWithContext(...) (result interface{}, ctx *Context, err error)` | 同上，并返回执行上下文。`print`/`println` 的输出在 `ctx.Output()`。内部 panic 会被 recover 成 `error`。 |
| `(*Program).Package() *ssa.Package` | 取出 SSA 包，可再传给另一次 `BuildProgram(..., pkg)`。 |
| `ParseFuncList(sourceCode string, exportedAll bool) ([]string, error)` | 只做 `go/parser` 扫描，**不编译、不执行**。`exportedAll==false`：仅包级导出函数（跳过方法、`init`、未导出函数）。`exportedAll==true`：所有 `func` 声明（含方法与未导出函数）。 |
| `RunJSON(ctx, seqid, fname, source, funcName string, body []byte) ([]byte, error)` | 生产路径：编译并执行 `funcName`，`body` JSON 解到唯一形参，返回值 JSON 编码。同源码命中内部 LRU 编译缓存（fork + init 重放，语义与全量编译一致）。 |
| `RunJSONWithOptions(ctx, seqid, fname, source, funcName string, body []byte, opts Options) ([]byte, error)` | 与 `RunJSON` 相同，并通过 `Options{Host}` 注入仅本次调用可见的数据绑定；编译缓存不共享 Host。 |
| `SetProgramCacheLimit(n int)` | 调整 RunJSON 编译缓存容量；`n <= 0` 关闭缓存。默认 128。 |

源码必须是合法 Go 文件（含 `package` 子句）。入口函数名必须在编译后的包成员中存在，否则 `Run` 返回 `"function not found"`。未导出函数只要你知道名字也可以 `Run`。

参数 `params` 按函数形参顺序传入，经 `value.ValueOf` 装箱。多返回值会按解释器的元组规则打包后 `Interface()` 还原。

### 全局变量

SSA 全局符号类型为 `*T`（单元指针）。下列方法读写的是**单元里的值**，不是指针本身。

| API | 说明 |
| --- | --- |
| `(*Program).GetGlobalValue(name string) (interface{}, error)` | 读包级变量。不存在则报 `global Value %s not found`。 |
| `(*Program).SetGlobalValue(name string, val interface{}) error` | 写包级变量；类型需可赋值或可转换。 |

样本：[`testdata/globals.go`](testdata/globals.go)（`TestTestdataScripts/globals`）。须在 `BuildProgram`（会跑包级 `init`）之后、`Run` 之前调用 `SetGlobalValue`，后续执行能读到新值。

### 日志与调试输出

| API | 说明 |
| --- | --- |
| `SetLogger(l *slog.Logger)` | 注入内部 `*slog.Logger`（默认 `slog.Default()`）。`l == nil` 时为 no-op。用于 `Executor.Interrupt` 日志、`Runtime.ConsoleLog`、内部 `logDebug`。 |
| `SetDebugOutput(w io.Writer)` | 设置 SSA 转储等调试输出目标（默认 `os.Stderr`）。`w == nil` 时为 no-op。 |

包内还有未导出的 `debugging` 开关：打开时 `RunWithContext` 会把入口函数 SSA 写到 `SetDebugOutput` 的 writer，并在每条指令后打 debug 日志。**公共 API 没有打开该开关的入口**（测试代码在同包内直接赋值）。因此业务代码通常只需 `SetLogger`。

### Context

`Program.RunWithContext` 返回的 `*Context` 嵌入 `context.Context`（默认 10 秒超时），并提供：

- `Output() string`：脚本里 `print` / `println` 写入的缓冲区（上限 1 MiB，超限静默丢弃；脚本 goroutine 并发写安全）。只用 `Run` 时拿不到这块输出。

脚本内 `go` 语句启动的 goroutine 会在返回前等待，最长 `defaultTimeout`（10s）；ctx 取消（含父 ctx 取消）后等待立即结束，不再额外固定等待。

### 父 ctx 与取消语义（RunJSON 生产路径）

`RunJSON(ctx, ...)` 把调用方 ctx 贯穿执行（内部经 `(*Program).RunInParentContext(parent, ...)`）：

- 内部截止时间取「10 秒」与父 ctx 剩余时间的**较小者**；父 ctx 取消时脚本在块边界中断并返回取消错误（非超时错误可区分）。
- goroutine 等待时间纳入同一截止时间，取消后单次调用不会再固定额外等 10s。
- 宿主阻塞调用（如脚本内 `http` 等外部函数阻塞在 IO）**无法强制终止**：中断发生在块边界，宿主调用返回前不会停靠。

### Executor / ExecutorPool

这是可选的对象池封装，核心路径 `Run` / `BuildProgram` **不依赖**它们。

```go
pool := gofunction.NewDefaultExecutorPool() // MaxIdle=10, MaxActive=100, MaxAge=30m
// 或 gofunction.NewExecutorPool(gofunction.ExecutorPoolConfig{...})
defer pool.Close()

ex, err := pool.GetExecutor()
// ...
result, err := ex.Execute("answer", script) // 每次都会 BuildProgram；不接收函数参数
ex.Close() // 放回池中（过期则销毁）
```

| 类型 / API | 说明 |
| --- | --- |
| `ExecutorPoolConfig` | `MaxIdle`、`MaxActive`、`MaxAge time.Duration` |
| `DefaultExecutorPoolConfig` | 见上 |
| `NewExecutorPool` / `NewDefaultExecutorPool` | 建池 |
| `(*ExecutorPool).GetExecutor() (*Executor, error)` | 池关闭 → `ErrPoolClosed`；达到 `MaxActive` → `ErrPoolExhausted` |
| `(*ExecutorPool).Close()` | 关闭池并清理空闲执行器（可重复调用） |
| `(*ExecutorPool).GetStats() (active, idle int)` | 活跃 / 空闲计数 |
| `(*ExecutorPool).SetServiceName` / `GetServiceName` | 调用方标签，解释器不用它 |
| `NewExecutor(pool *ExecutorPool)` | 也可脱离池直接 `NewExecutor(nil)` |
| `(*Executor).Execute(functionName, script string) (interface{}, error)` | 编译并执行**无参**函数（没有 `params`） |
| `(*Executor).Close()` | 有 pool 则 `putExecutor` 或因 `MaxAge` 销毁 |
| `SetSequenceID` / `GetSequenceID` | 传给 `BuildProgram` 的 seqid |
| `SetExecutionTimeout(ms int64)` | `>= 0` 时 `Execute` 会启动 `time.AfterFunc` 调 `Interrupt`；`-1` 表示不启动定时器 |
| `GetCostTime() int64` | 最近一次 `Execute` 耗时（微秒） |
| `Interrupt` / `ClearInterrupt` / `IsInterrupted` | 设置/清除原子标志并打日志。`Interrupt` **不会**取消正在跑的 SSA 循环；循环取消靠 `Context` 超时（且仅在内部 `debugging==false` 时检查） |
| `StartTimeoutTimer` / `StopTimeoutTimer` | 与上面的超时定时器配合 |

下列是**预留空实现**，调用无效果，不要当成已实现功能：

- `(*Executor).Compile(...) error` → 恒 `nil`
- `(*Executor).SetProfile` / `GetProfile` → no-op / `nil`
- `(*Executor).SetWaitEventLoop` → 只存字段，`Execute` 不读取
- `(*Runtime).Cleanup()` → 空函数

`Runtime`（`NewRuntime`、`Initialize`、`Get/SetUserData`、`ConsoleLog`、`Reset`）是 Executor 内部用的运行时对象，也可单独构造；`ConsoleLog` 走 `SetLogger` 的 logger。

样本：[`testdata/pool.go`](testdata/pool.go)（`TestTestdataScripts/pool`）。池本身是宿主 API，脚本只提供无参入口 `answer`。

### 自定义宿主注册（importer）

`BuildProgram` **始终**使用 `importer.NewImporter` → `GlobalRegistry`。没有把自定义 `*Registry` 传进 `BuildProgram` 的参数。因此注入宿主 API 的方式是：在编译**之前**调用全局 `importer.RegisterPackage`。

```go
import "github.com/linkxzhou/SimpleBase/gofunction/importer"

err := importer.RegisterPackage("example.com/host", "host",
	importer.CreateFunction("Add", func(a, b int) int { return a + b }, "a+b"),
	importer.CreateConstant("Version", "v1", ""),
	// importer.CreateVariable(name, valueAddr, reflectType, doc)
	// importer.CreateType(name, reflect.Type, doc)
)
```

脚本：

```go
package main
import "example.com/host"
func demo() int { return host.Add(20, 22) }
```

要点：

- `RegisterPackage(path, name, objects...)`：`path` 对应脚本 `import` 路径，`name` 对应包名。默认不允许重复注册（返回 `package %s already registered`）。
- `CreateFunction` / `CreateVariable` / `CreateConstant` / `CreateType` 分别对应函数、变量（传**地址**）、常量、类型。
- 方法通过 `reflect.Type` 上的 exported method 自动暴露（例如 `base64.StdEncoding.EncodeToString`）。
- 也可先 `BuildProgram` 一个脚本，再把 `p.Package()` 传给另一次 `BuildProgram`，实现脚本间 import（见测试 `TestImportGofun`）。这与宿主 `RegisterPackage` 是两条路径。

相关 API（均在 `gofunction/importer`）：`GetAllPackages`、`GetPackageByName`、`NewRegistry` / `NewRegistryWithConfig`、`GlobalRegistry`、`NewImporter` / `NewImporterWithRegistry`。`NewImporterWithRegistry` 供自定义 `Importer` 使用；**`BuildProgram` 不会调用它**。

`importer` 还提供补全辅助（`GetCompletionItems`、`GetPackageCompletions`、`GetFunctionSignature`、`Keywords`），给编辑器场景用，不参与执行。

样本：[`testdata/hostfn.go`](testdata/hostfn.go)（`TestTestdataScripts/hostfn`）。宿主在测试里 `RegisterPackage`，脚本只 `import` 该 path。

---

## 脚本语言能力

解释器覆盖 `visitInstr` 中的 SSA 指令，对应 Go 子集大致包括：

- 基本类型与运算、指针、类型转换、`make` slice/map/chan
- 泛型函数、泛型结构体与泛型方法，含 `~T` / 接口约束、递归、别名与同一泛型的多组类型实参
- 结构体字段、切片/下标、`range`、`map` 读写与 comma-ok
- `if` / `for` / `switch`、`defer`、闭包（含自由变量）
- `go`、channel send/recv、`select`
- `panic` / `recover`、类型断言、接口
- 内建：`append`、`copy`、`close`、`delete`、`len`、`cap`、`print`、`println`、`panic`、`recover`

`print`/`println` 写入 `Context` 缓冲区，**不会**自动打到宿主 stdout。

`BuildProgram` 的 `autoImport`：若源码里出现未解析标识符，且该名字等于某个已注册包的 **Name**（如 `fmt`），会自动补上对应 `import`。已手写 import 的路径不会重复添加。

---

## 数据 SDK

宿主 blank-import `gofunction/packages` 后，脚本可导入 `simplebase/sdk`。它不是标准库，而是按本次调用注入的项目内数据通道；`RunJSON` 不注入绑定，相关调用返回 `ErrHostUnavailable`，宿主应使用 `RunJSONWithOptions`。

| 方法 | 所需权限 | 说明 |
| --- | --- | --- |
| `ProjectID() string` | 绑定已注入 | 返回本次调用所属项目，不能指定其他项目 |
| `Query(sql string, args []any) ([]map[string]any, error)` | `database:read` | 经 SQL 守卫与只读租约查询；拒绝多语句与 NUL |
| `Exec(sql string, args []any) (int64, error)` | `database:write` | 经 SQL 守卫与写租约执行，返回影响行数 |
| `KVGet(key string) (string, bool, error)` | `database:read` | 读取项目 KV |
| `KVSet(key, value string, ttlSeconds int) error` | `database:write` | 写入项目 KV；正数 TTL 按秒过期，非正数不过期 |
| `GetObject(key string) ([]byte, error)` | `database:read` | 读取项目对象，单次最多 32 MiB |
| `PutObject(key string, data []byte, contentType string) error` | `database:write` | 写入项目对象 |

`database:admin` 隐含读写，`database:write` 不隐含读。权限不足返回 `ErrForbidden`，绑定不可用返回 `ErrHostUnavailable`。绑定不包含 API Key 或 JWT，也不提供文件系统、进程、环境变量或任意网络 API。cron 与 trigger 使用各自系统主体的项目内读写权限；同一源码命中编译缓存时，不同调用的 Host 仍相互隔离。

---

## 限制（按实现，不是完整 Go）

1. **不是** `go build`。不能链接任意 Go 模块，只能调用已注册（或已作为 `*ssa.Package` 传入）的符号。
2. **标准库不是全集**。`packages` 按下面的清单注册符号，不会自动开放整个标准库；`os`、`os/exec`、`net.Dial`、`http.ListenAndServe` 等未开放。调用未注册符号可能在类型检查时失败，或在运行时返回 `no implementation for external function`。
3. **单文件编译**。`BuildProgram` 只 `ParseFile` 一次，没有 `go.mod`、build tag、`//go:embed`、cgo、汇编。
4. **宿主注册走全局表**。`RegisterPackage` 默认不可重复；测试 / 多例程共用进程时要注意路径唯一。
5. **`complex` 常量**：`Importer.newObject` 对 `Complex64/128` 常量有 TODO，暂未生成 const value。
6. **`Executor.Execute` 不能传参**。要传参请用 `Run` / `Program.Run`。
7. **每次 `Execute` 都会重新 `BuildProgram`**。池复用的是 `Executor` 对象，不是编译缓存。
8. **`Interrupt` 不打断 SSA 循环**；真正停靠默认 10s 的 context 超时。`RunJSON` 的停靠点是「父 ctx 取消 / 内部截止」中较早到达的那个（宿主阻塞调用返回前无法停靠）。
9. **外网 HTTP**：`net/http` 的 `Get`/`Post` 等是真的发请求。仓库测试里 `TestHttpRequest` / `TestHttpsRequest` 在 `testing.Short()` 下跳过。`testdata/http.go` 由 `TestTestdataScripts/http` 搭配宿主 `net/http/httptest` 跑，不依赖外网。
10. 未注册 path 仍会被 `Importer.Package` 建成**空** `types.Package`（`MarkComplete`），编译期不一定立刻失败，调用其函数会在运行期 panic 并被 `RunWithContext` 收成 error。
11. `Executor.Compile`、`SetProfile`、`GetProfile`、`SetWaitEventLoop`、`Runtime.Cleanup` 为公开的预留接口（当前空实现，不参与执行）；后续如需弃用将走单独的兼容流程。
12. **脚本结构体的未导出字段按 SSA 索引访问**。反射布局会使用稳定的导出化合成名，不影响源码字段名、字段顺序或 JSON tag；导出 HTTP 函数的 JSON 入参/返回值仍应使用导出字段。

---

## 已注册包清单

宿主 blank-import `gofunction/packages` 后，脚本按原包路径导入即可。下表列出所有默认注册的包和常用符号；完整的显式符号白名单见链接源码，类型的导出方法经反射可用。运行时可用 `importer.GetAllPackages()` 查询注册的路径和符号。

| import path | 常用符号 | 白名单 |
| --- | --- | --- |
| `archive/tar`、`archive/zip` | `NewReader`、`NewWriter`、`Header` / `FileHeader`（仅流式读写） | [`std_archive.go`](packages/std_archive.go) |
| `bufio` | `NewReader`、`NewWriter`、`NewScanner`、`ScanWords` | [`std_stream.go`](packages/std_stream.go) |
| `bytes` | `Buffer`、`NewBufferString`、`NewReader`、`Split`、`Cut` | [`std_http.go`](packages/std_http.go) |
| `compress/gzip`、`compress/zlib` | `NewReader`、`NewWriter`、`NewWriterLevel` | [`std_stream.go`](packages/std_stream.go) |
| `context` | `Context`、`Background`、`WithCancel`、`WithDeadline`、`WithTimeout`、`WithValue` | [`std_util.go`](packages/std_util.go) |
| `crypto/hmac` | `New`、`Equal` | [`std_hash.go`](packages/std_hash.go) |
| `crypto/md5`、`crypto/sha1` | `Sum`、`New`（仅适合兼容现有协议或非安全校验） | [`std_hash.go`](packages/std_hash.go) |
| `crypto/sha256`、`crypto/sha512` | `Sum256` / `Sum512`、`New` | [`std_hash.go`](packages/std_hash.go) |
| `encoding` | `TextMarshaler`、`TextUnmarshaler`、`BinaryMarshaler`、`BinaryUnmarshaler` | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `encoding/ascii85`、`encoding/base32` | `NewEncoder`、`NewDecoder`；Base32 的 `StdEncoding`、`HexEncoding` | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `encoding/asn1` | `Marshal`、`Unmarshal`、`RawValue`、`ObjectIdentifier` | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `encoding/base64` | `StdEncoding`、`RawURLEncoding`、`NewEncoder`、`NewDecoder` | [`std_encoding.go`](packages/std_encoding.go) |
| `encoding/binary` | `Read`、`Write`、`Append`、`Decode`、`Encode`、`BigEndian`、`Uvarint` | [`std_encoding.go`](packages/std_encoding.go) |
| `encoding/csv` | `NewReader`、`NewWriter`、`ParseError`、`ErrFieldCount`、`ErrQuote` | [`std_encoding.go`](packages/std_encoding.go) |
| `encoding/gob` | `NewEncoder`、`NewDecoder`（仅建议处理可信数据） | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `encoding/hex` | `EncodeToString`、`DecodeString`、`NewEncoder`、`NewDecoder` | [`std_encoding.go`](packages/std_encoding.go) |
| `encoding/json` | `Marshal`、`Unmarshal`、`NewDecoder`、`NewEncoder`、`Token`、`Delim`、`SyntaxError`、`UnmarshalTypeError` | [`std_encoding.go`](packages/std_encoding.go) |
| `encoding/pem` | `Block`、`Decode`、`Encode`、`EncodeToMemory` | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `encoding/xml` | `Marshal`、`Unmarshal`、`NewDecoder`、`NewTokenDecoder`、`NewEncoder`、`Token`、`CopyToken`、`SyntaxError` | [`std_encoding.go`](packages/std_encoding.go) |
| `errors` | `New`、`Is`、`As`、`Unwrap`、`Join` | [`std_misc.go`](packages/std_misc.go) |
| `fmt` | `Sprintf`、`Sscanf`、`Fprintf`、`Fscanf`、`Errorf` | [`std_fmt.go`](packages/std_fmt.go) |
| `hash`、`hash/crc32` | `Hash`、`Hash32`；`ChecksumIEEE`、`MakeTable` | [`std_hash.go`](packages/std_hash.go) |
| `html` | `EscapeString`、`UnescapeString` | [`std_text.go`](packages/std_text.go) |
| `io` | `Reader`、`Writer`、`ReadAll`、`Copy`、`LimitReader`、`MultiReader` | [`std_http.go`](packages/std_http.go) |
| `io/ioutil` | `ReadAll`、`ReadFile`、`NopCloser`、`WriteFile`（兼容旧脚本） | [`std_http.go`](packages/std_http.go) |
| `math` | `Sqrt`、`Round`、`Pow`、`Log`、`Pi` | [`std_math.go`](packages/std_math.go) |
| `math/big` | `Int`、`Rat`、`Float`、`NewInt`、`NewRat`、`NewFloat` | [`std_util.go`](packages/std_util.go) |
| `math/rand` | `New`、`NewSource`、`Intn`、`Perm`、`Shuffle`（非密码学随机数） | [`std_util.go`](packages/std_util.go) |
| `mime`、`mime/quotedprintable` | `ParseMediaType`、`FormatMediaType`、`WordDecoder`；`NewReader`、`NewWriter` | [`std_encoding_extra.go`](packages/std_encoding_extra.go) |
| `net/http` | `Get`、`Post`、`NewRequest`、`Client`（已有真实 HTTP 请求能力） | [`std_http.go`](packages/std_http.go) |
| `net/url` | `Parse`、`ParseQuery`、`QueryEscape`、`JoinPath`、`URL`、`Values` | [`std_text.go`](packages/std_text.go) |
| `path`、`path/filepath` | `Base`、`Clean`、`Dir`、`Join`、`Match`（仅路径计算） | [`std_text.go`](packages/std_text.go) |
| `regexp` | `Compile`、`MustCompile`、`MatchString`、`QuoteMeta` | [`std_time.go`](packages/std_time.go) |
| `sort` | `Ints`、`Strings`、`Slice`、`SliceStable`、`Search` | [`std_util.go`](packages/std_util.go) |
| `strconv` | `ParseInt`、`ParseUint`、`FormatUint`、`Quote`、`Unquote` | [`std_misc.go`](packages/std_misc.go) |
| `strings` | `Builder`、`NewReader`、`NewReplacer`、`Fields`、`Cut`、`TrimPrefix` | [`std_strings.go`](packages/std_strings.go) |
| `sync/atomic` | `AddInt32`、`LoadInt64`、`StoreUint64`、`CompareAndSwapInt32` | [`std_http.go`](packages/std_http.go) |
| `time` | `Now`、`Parse`、`ParseDuration`、`UnixMilli`、`RFC3339` | [`std_time.go`](packages/std_time.go) |
| `unicode`、`unicode/utf8` | `IsLetter`、`IsSpace`；`ValidString`、`RuneCountInString`、`DecodeRuneInString` | [`std_text.go`](packages/std_text.go) |
| `github.com/json-iterator/go` | `Get`、`Marshal`、`Unmarshal` | [`std_encoding.go`](packages/std_encoding.go) |

ZIP 和 TAR 仅处理传入的字节流，不开放 `zip.OpenReader` 这类按文件名打开宿主文件的接口。解压不可信数据时，建议用 `io.LimitReader` 限制读取的解压内容大小。Gob 解码仅建议用于可信数据；脚本不能用 `gob.Register` 修改进程级类型表。

新增绑定不开放宿主文件、环境、进程或网络连接 API；既有 `io/ioutil` 和 `net/http` 行为不变。脚本通过 `context.Background()` 创建的上下文独立于云函数调用的父上下文。

---

## 如何测试

在 `gofunction/` 目录（本模块根）执行：

```bash
# 推荐：跳过访问外网的 TestHttpRequest / TestHttpsRequest，以及 testdata 中的 NilInterface
go test ./... -short

# 全量（需要出网；HTTP 用例会请求 qq.com）
go test ./...

go vet ./...
go build ./...
```

> 测试按包分布：门面契约在模块根（`facade_test.go`），解释器行为测试与实现同在
> `internal/interp/`（大量断言依赖未导出的 `frame` / `callSSA` / 指令执行器，
> 必须同包），`importer` / `packages` / `value` 各自带包内测试。

`testdata/` 里有两类源文件：

1. **对拍集**（`basic.go`、`basics.go`、`flowcontrol.go`、`methods.go`、`moretypes.go`，入口 `main.go`）：`TestAll` 用解释器跑导出函数，再与 `testdata.TestSet` 同名方法的原生 Go 结果 `reflect.DeepEqual`。覆盖算术、全局变量、import、方法、控制流等。
2. **用法样本**（`hello.go`、`stdlib.go`、`globals.go`、`funclist.go`、`hostfn.go`、`pool.go`、`controlflow.go`、`http.go`）：`package main` 函数库（`//go:build ignore`，不编进 `testdata` 包），由 `TestTestdataScripts` 通过 `Run` / `BuildProgram` / `ParseFuncList` / `ExecutorPool` 读取执行。它们不是可 `go run` 的独立程序。

覆盖率（与重构 PR 相同的命令）：

```bash
go test ./... -coverprofile=cov.out -short && go tool cover -func=cov.out
```

性能基准（native / 预编译解释 / RunJSON 三路径对照，详见 [`bench/README.md`](bench/README.md)；`bench/` 的 `Benchmark*` 在普通 `go test` 下不会执行）：

```bash
go test -run='^$' -bench=. -benchmem ./bench
go run ./bench     # 起 HTTP 压测服务 127.0.0.1:8091
```

查看用法样本（verbose 会打印子测试名）：

```bash
go test ./internal/interp -run TestTestdataScripts -v -short
```

---

## 用法样本

每个文件都是解释器可编译的 `package main` 函数库，由对应子测试加载。在 `gofunction/` 执行 `go test . -run TestTestdataScripts/<name> -v`。

| 文件 | 子测试 | 演示 |
| --- | --- | --- |
| [`testdata/hello.go`](testdata/hello.go) | `TestTestdataScripts/hello` | `Run` 编译执行 `add` |
| [`testdata/stdlib.go`](testdata/stdlib.go) | `TestTestdataScripts/stdlib` | blank-import `packages`，脚本使用 `fmt` / `strings` / `encoding/json` |
| [`testdata/globals.go`](testdata/globals.go) | `TestTestdataScripts/globals` | `BuildProgram` + `SetGlobalValue` / `GetGlobalValue` |
| [`testdata/funclist.go`](testdata/funclist.go) | `TestTestdataScripts/funclist` | `ParseFuncList`（导出函数 vs 全部函数） |
| [`testdata/hostfn.go`](testdata/hostfn.go) | `TestTestdataScripts/hostfn` | `importer.RegisterPackage` 注入宿主函数 |
| [`testdata/pool.go`](testdata/pool.go) | `TestTestdataScripts/pool` | `ExecutorPool` 取出 / `Execute` / `Close` 归还再取 |
| [`testdata/controlflow.go`](testdata/controlflow.go) | `TestTestdataScripts/controlflow` | `if` / `for` / `switch` / `defer`（与对拍集 `flowcontrol.go` 互补，不合并） |
| [`testdata/http.go`](testdata/http.go) | `TestTestdataScripts/http` | 宿主 `httptest` + 脚本 `http.Get`（不访问公网） |

子包源码：

- [`gofunction/importer`](importer) — 包注册与 `go/types` Importer
- [`gofunction/packages`](packages) — 标准库注册（blank-import）
- [`gofunction/value`](value) — 解释器值抽象
- `gofunction/internal/interp` — 解释器实现（SSA 编译、指令执行、槽位布局、执行器池）

`gofunction/value` 主要给解释器内部使用；宿主集成一般只碰 `gofunction` + `gofunction/importer` + `gofunction/packages`。
`internal/interp` 是内部包，**不要**直接 import——它可能随重构调整；对外契约以本模块根包为准。
