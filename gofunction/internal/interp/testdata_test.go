// 文件说明：testdata_test.go — gofunction/internal/interp 的单元测试（TestAll、TestImportGofun 等）
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestAll|TestImportGofun|BenchmarkFib|TestGetGlobalValue'
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/testdata_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] bench_test.go, cachetest_test.go, call.go, call_test.go, cheap_test.go 等 40 个
//
// 主要符号
//
//	const seqid
//	testdataDir() string
//	testCase(t *testing.T, funcName string)
//	TestAll(t *testing.T)
//	TestImportGofun(t *testing.T)
//	BenchmarkFib(b *testing.B)
//	TestGetGlobalValue(t *testing.T)
//	TestRunFunction(t *testing.T)
//	... 另有 2 个顶层符号

package interp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
	"go/ast"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"

	_ "github.com/linkxzhou/SimpleBase/gofunction/packages"
	"github.com/linkxzhou/SimpleBase/gofunction/testdata"

	"golang.org/x/tools/go/ssa"
)

const seqid = "gotest"

// testdataDir 返回模块根下 testdata/ 的绝对路径。
// 实现位于 internal/interp/，样本目录在模块根的 testdata/（相对本文件上溯两级）。
func testdataDir() string {
	_, filename, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filename), "..", "..", "testdata")
}

// testCase 执行测试用例，会通过解释器和原生go分别执行指定名称的函数并比较
// 两者的返回值是否一致，funcName用于指定需要执行的函数名，funcName为空时执行所有函数
func testCase(t *testing.T, funcName string) {
	if funcName != "" {
		debugging = true // 测试单个函数时，打开debug开关，输出执行详情
	}
	// 原生孪生会修改 testdata 的包级变量（Global 的 S2++ 等）；每次进入前复位到
	// 初始值，使期望值与每轮全新构建的解释器一致（否则 -count>1 时期望值逐轮累加）。
	testdata.S1, testdata.S2, testdata.S3 = 0, 2, 0
	dir, err := os.ReadDir(testdataDir())
	if err != nil {
		t.Error(err)
		return
	}

	testSet := reflect.ValueOf(testdata.TestSet)
	for _, file := range dir {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".go") || file.Name() == "main.go" {
			continue
		}

		source, err := os.ReadFile(filepath.Join(testdataDir(), file.Name()))
		if err != nil {
			t.Error(err)
			return
		}
		// Usage samples in testdata/ are package main scripts (often //go:build ignore)
		// loaded by TestTestdataScripts, not dual-executed against testdata.TestSet.
		if !strings.Contains(string(source), `func (__testSet)`) {
			continue
		}
		src := strings.Replace(string(source), `func (__testSet)`, `func `, -1)
		program, err := BuildProgram(seqid, "testSet", src)
		if err != nil {
			t.Errorf("build %s: %v", file.Name(), err)
			continue
		}
		for name, member := range program.mainPkg.Members {
			if _, ok := member.(*ssa.Function); ok {
				if !ast.IsExported(name) || (len(funcName) > 0 && name != funcName) {
					continue
				}
				if testing.Short() && (name == "NilInterface") {
					t.Logf("skip %s in short mode (network)", name)
					continue
				}
				// 只对 __testSet 上的方法做双执行对照；testdata 里的辅助
				// 导出函数（如 Map/Sum）不是用例，零参调用必然报错。
				method := testSet.MethodByName(name)
				if !method.IsValid() {
					continue
				}
				t.Log("test", name)
				result, err := program.Run("", name)
				if err != nil {
					t.Errorf("run func %s: %v", name, err)
					continue
				}
				expected := method.Call(nil)[0].Interface()
				if !reflect.DeepEqual(result, expected) {
					t.Errorf("func %s expected %#v got %#v", name, expected, result)
				}
			}
		}
	}
}

func TestAll(t *testing.T) {
	testCase(t, "")
}

// TestImportGofun 测试将编译成的库导入到其他脚本程序中
func TestImportGofun(t *testing.T) {
	sources := `
package test
	
import "pkg1"
import "pkg2"

var A = "1"
func test() string {
	return A + pkg1.F() + pkg2.S
}
	`

	pkg1 := `
package pkg1
func F() string {
	return "hello"
}
`

	pkg2 := `
package pkg2
const S = "world"
func F() string {
	return "world"
}
`
	p1, err := BuildProgram(seqid, "pkg1", pkg1)
	if err != nil {
		t.Error(err)
		return
	}
	p2, err := BuildProgram(seqid, "pkg2", pkg2)
	if err != nil {
		t.Error(err)
		return
	}

	p, err := BuildProgram(seqid, "main", sources, p1.mainPkg, p2.mainPkg)
	if err != nil {
		t.Error(err)
		return
	}

	out, err := p.Run("", "test")
	if err != nil {
		t.Error(err)
		return
	}
	expected := "1helloworld"
	if !reflect.DeepEqual(out, expected) {
		t.Errorf("Expected %#v got %#v.", expected, out)
	}
}

// BenchmarkFib 递归计算斐波那契数列，测试解释器的执行性能
func BenchmarkFib(b *testing.B) {
	b.StopTimer()
	b.ReportAllocs()
	code := `
package test

func fib(i int) int {
	if i < 2 {
		return i
	}
	return fib(i - 1) + fib(i - 2)
}

func test(i int) int {
	return fib(i)
}
`
	interpreter, err := BuildProgram(seqid, "test", code)
	if err != nil {
		b.Error(err)
		return
	}

	var ret interface{}
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		ret, err = interpreter.Run("", "test", 25)
	}
	b.Log(ret, err)
}

// TestGetGlobalValue 测试获取全局变量的值
func TestGetGlobalValue(t *testing.T) {
	sources := `
package main

var exports = map[string]interface{}{
	"test": 1,
}
	`
	interpreter, err := BuildProgram(seqid, "test", sources)
	if err != nil {
		t.Error(err)
		return
	}
	exports, err := interpreter.GetGlobalValue("exports")
	if err != nil {
		t.Error(err)
		return
	}
	if exports == nil {
		t.Error("exports should not be nil")
		return
	}
	m, ok := exports.(map[string]interface{})
	if !ok {
		t.Errorf("expected map[string]interface{}, got %T", exports)
		return
	}
	if m["test"] != 1 {
		t.Errorf("expected exports[\"test\"] == 1, got %v", m["test"])
	}
}

// TestRunFunction 测试函数执行
func TestRunFunction(t *testing.T) {
	sources := `
package main

func testFunction(req map[string]interface{}) string {
	var i int = 0
	for ; i < 10; i++ {
		println("testFunction ==== ", i)
	}
	println("testFunction ==== ")
	println("req: ", req)
	return "hello world "
}

func testFunction1() string {
	var i int = 0
	for ; i < 10; i++ {
		println("testFunction ==== ", i)
	}
	println("testFunction ==== ")
	return "hello world "
}


var Exports = map[string]interface{}{
	"testFunction": testFunction,
	"testFunction1": testFunction1,
}

var test = testFunction(nil)
var test1 = testFunction1()
	`
	interpreter, err := BuildProgram(seqid, "test", sources)
	if err != nil {
		t.Error(err)
		return
	}
	req := map[string]interface{}{
		"test": 1,
	}
	result, _, err := interpreter.RunWithContext("", "testFunction", req)
	if err != nil {
		t.Error(err)
		return
	}
	if result != "hello world " {
		t.Errorf("expected \"hello world \", got %#v", result)
	}
}

func testdataScript(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(testdataDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func TestTestdataScripts(t *testing.T) {
	tests := []struct {
		name string
		file string
		run  func(t *testing.T, src string)
	}{
		{
			name: "hello",
			file: "hello.go",
			run: func(t *testing.T, src string) {
				got, err := Run("hello-seq", src, "add", 40, 2)
				if err != nil {
					t.Fatal(err)
				}
				if got != 42 {
					t.Fatalf("add(40, 2) = %#v, want 42", got)
				}
			},
		},
		{
			name: "stdlib",
			file: "stdlib.go",
			run: func(t *testing.T, src string) {
				got, err := Run("stdlib-seq", src, "demo", "gofunction")
				if err != nil {
					t.Fatal(err)
				}
				want := `{"msg":"hello GOFUNCTION"}`
				if got != want {
					t.Fatalf("demo = %#v, want %#v", got, want)
				}
			},
		},
		{
			name: "globals",
			file: "globals.go",
			run: func(t *testing.T, src string) {
				prog, err := BuildProgram("globals-seq", "main", src)
				if err != nil {
					t.Fatal(err)
				}
				before, err := prog.GetGlobalValue("N")
				if err != nil {
					t.Fatal(err)
				}
				if before != 1 {
					t.Fatalf("N after init = %#v, want 1", before)
				}
				if err := prog.SetGlobalValue("N", 9); err != nil {
					t.Fatal(err)
				}
				after, err := prog.GetGlobalValue("N")
				if err != nil {
					t.Fatal(err)
				}
				if after != 9 {
					t.Fatalf("N after SetGlobalValue = %#v, want 9", after)
				}
				got, err := prog.Run("globals-seq", "current")
				if err != nil {
					t.Fatal(err)
				}
				if got != 9 {
					t.Fatalf("current() = %#v, want 9", got)
				}
			},
		},
		{
			name: "funclist",
			file: "funclist.go",
			run: func(t *testing.T, src string) {
				exported, err := ParseFuncList(src, false)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(exported, []string{"Exported"}) {
					t.Fatalf("exportedOnly = %v, want [Exported]", exported)
				}
				all, err := ParseFuncList(src, true)
				if err != nil {
					t.Fatal(err)
				}
				want := map[string]bool{"Exported": true, "hidden": true, "Method": true}
				got := map[string]bool{}
				for _, name := range all {
					got[name] = true
				}
				for name := range want {
					if !got[name] {
						t.Fatalf("exportedAll = %v, missing %q", all, name)
					}
				}
			},
		},
		{
			name: "hostfn",
			file: "hostfn.go",
			run: func(t *testing.T, src string) {
				err := importer.RegisterPackage("example.com/host", "host",
					importer.CreateFunction("Add", func(a, b int) int { return a + b }, "a+b"),
					importer.CreateConstant("Label", "host-add", "demo label"),
				)
				if err != nil && !strings.Contains(err.Error(), "already registered") {
					t.Fatal(err)
				}
				got, err := Run("hostfn-seq", src, "demo")
				if err != nil {
					t.Fatal(err)
				}
				if got != 42 {
					t.Fatalf("host.Add(20, 22) = %#v, want 42", got)
				}
			},
		},
		{
			name: "pool",
			file: "pool.go",
			run: func(t *testing.T, src string) {
				pool := NewDefaultExecutorPool()
				pool.SetServiceName("gofunction-testdata")
				defer pool.Close()

				ex, err := pool.GetExecutor()
				if err != nil {
					t.Fatal(err)
				}
				ex.SetSequenceID("pool-1")
				ex.SetExecutionTimeout(-1)
				got, err := ex.Execute("answer", src)
				if err != nil {
					t.Fatal(err)
				}
				if got != 42 {
					t.Fatalf("first Execute = %#v, want 42", got)
				}
				if ex.GetCostTime() < 0 {
					t.Fatal("cost time should be recorded")
				}
				if ex.GetSequenceID() != "pool-1" {
					t.Fatalf("seq = %q, want pool-1", ex.GetSequenceID())
				}
				ex.Close()

				active, idle := pool.GetStats()
				if pool.GetServiceName() != "gofunction-testdata" {
					t.Fatalf("service = %q", pool.GetServiceName())
				}
				if idle < 1 {
					t.Fatalf("after Close: active=%d idle=%d, want idle >= 1", active, idle)
				}

				ex2, err := pool.GetExecutor()
				if err != nil {
					t.Fatal(err)
				}
				got2, err := ex2.Execute("answer", src)
				if err != nil {
					t.Fatal(err)
				}
				if got2 != 42 {
					t.Fatalf("reused Execute = %#v, want 42", got2)
				}
				ex2.Close()
			},
		},
		{
			name: "controlflow",
			file: "controlflow.go",
			run: func(t *testing.T, src string) {
				got, err := Run("cf-seq", src, "classify", 10)
				if err != nil {
					t.Fatal(err)
				}
				want := "medium/even:55/ok"
				if got != want {
					t.Fatalf("classify(10) = %#v, want %#v", got, want)
				}
			},
		},
		{
			name: "http",
			file: "http.go",
			run: func(t *testing.T, src string) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/ping" {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write([]byte("pong"))
				}))
				defer srv.Close()

				got, err := Run("http-seq", src, "fetch", srv.URL+"/ping")
				if err != nil {
					t.Fatal(err)
				}
				if got != "pong" {
					t.Fatalf("fetch = %#v, want %q", got, "pong")
				}
			},
		},
		{
			name: "sdk",
			file: "sdk.go",
			run: func(t *testing.T, src string) {
				h := &testdataHost{}
				call := func(fn, body string) []byte {
					t.Helper()
					out, err := RunJSONWithOptions(context.Background(), "testdata-sdk", "main", src, fn, []byte(body), RunOptions{Host: h})
					if err != nil {
						t.Fatalf("%s: %v", fn, err)
					}
					return out
				}
				if got := call("Query", `{"sql":"SELECT id"}`); !strings.Contains(string(got), "row-1") {
					t.Fatalf("Query = %s", got)
				}
				if got := call("Exec", `{"sql":"UPDATE t SET a=1"}`); !strings.Contains(string(got), "1") {
					t.Fatalf("Exec = %s", got)
				}
				if got := call("KV", `{}`); !strings.Contains(string(got), "v") {
					t.Fatalf("KV = %s", got)
				}
				if got := call("Object", `{}`); !strings.Contains(string(got), "payload") {
					t.Fatalf("Object = %s", got)
				}
				// 未注入绑定：必须是明确的不可用错误，不能返回空值成功
				out, err := RunJSON(context.Background(), "testdata-sdk-nil", "main", src, "Unavailable", []byte(`{}`))
				if err != nil {
					t.Fatalf("Unavailable: %v", err)
				}
				if !strings.Contains(string(out), "unavailable") {
					t.Fatalf("Unavailable = %s", out)
				}
				if len(h.queries) < 2 {
					t.Fatalf("expected queries to reach host, got %v", h.queries)
				}
			},
		},
		{
			name: "sqlguard",
			file: "sqlguard.go",
			run: func(t *testing.T, src string) {
				h := &testdataHost{}
				call := func(fn, body string) string {
					t.Helper()
					out, err := RunJSONWithOptions(context.Background(), "testdata-guard", "main", src, fn, []byte(body), RunOptions{Host: h})
					if err != nil {
						t.Fatalf("%s: %v", fn, err)
					}
					return string(out)
				}
				if got := call("RejectMultiStatement", `{}`); !strings.Contains(got, "rejected") {
					t.Fatalf("RejectMultiStatement = %s", got)
				}
				if got := call("RejectNUL", `{}`); !strings.Contains(got, "rejected") {
					t.Fatalf("RejectNUL = %s", got)
				}
				h.readOnly = true
				if got := call("RejectWriteOnReadOnly", `{}`); !strings.Contains(got, "rejected") {
					t.Fatalf("RejectWriteOnReadOnly = %s", got)
				}
			},
		},
		{
			name: "limits",
			file: "limits.go",
			run: func(t *testing.T, src string) {
				ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
				defer cancel()
				if _, err := RunJSON(ctx, "testdata-limit", "main", src, "TimeoutLoop", []byte(`{}`)); err == nil {
					t.Fatal("TimeoutLoop should not finish within the deadline")
				}
				out, err := RunJSON(context.Background(), "testdata-print", "main", src, "PrintFlood", []byte(`{}`))
				if err != nil {
					t.Fatalf("PrintFlood: %v", err)
				}
				if !strings.Contains(string(out), "done") {
					t.Fatalf("PrintFlood = %s", out)
				}
				program, err := BuildProgram("testdata-output", "main", src)
				if err != nil {
					t.Fatal(err)
				}
				_, callCtx, err := program.RunWithContext("testdata-output", "PrintFlood", map[string]any{})
				if err != nil {
					t.Fatal(err)
				}
				if len(callCtx.Output()) > defaultOutputLimit {
					t.Fatalf("print output = %d bytes, cap = %d", len(callCtx.Output()), defaultOutputLimit)
				}
				out, err = RunJSON(context.Background(), "testdata-slot", "main", src, "ConcurrencySlot", []byte(`{}`))
				if err != nil || !strings.Contains(string(out), "slot") {
					t.Fatalf("ConcurrencySlot = %s, %v", out, err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := testdataScript(t, tt.file)
			tt.run(t, src)
		})
	}
}
