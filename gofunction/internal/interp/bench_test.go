// 文件说明：bench_test.go — gofunction/internal/interp 的单元测试（BenchmarkBuildProgram、BenchmarkBuildProgramWithImports 等）
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'BenchmarkBuildProgram|BenchmarkBuildProgramWithImports|BenchmarkExecArithLoop|BenchmarkExecFib18'
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/bench_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] cachetest_test.go, call.go, call_test.go, cheap_test.go, compile.go 等 40 个
//
// 主要符号
//
//	const benchSeqID
//	const fibSrc
//	const arithSrc
//	const callSrc
//	const sliceSrc
//	const mapSrc
//	const stringSrc
//	const externalSrc
//	... 另有 26 个顶层符号

package interp

// 性能基准测试：覆盖编译、解释执行热路径、外部函数调用与并发场景。
//
// 全量运行：
//	go test -run='^$' -bench=. -benchmem .
// CPU/内存剖析（选单个基准）：
//	go test -run='^$' -bench=BenchmarkExecFib -cpuprofile=cpu.prof -memprofile=mem.prof .
//	go tool pprof -top -nodecount=30 cpu.prof
//	go tool pprof -top -nodecount=20 -sample_index=alloc_space mem.prof

import (
	_ "github.com/linkxzhou/SimpleBase/gofunction/packages"
	"testing"
)

const benchSeqID = "bench"

// ---------- 基准脚本 ----------

// fibSrc 递归函数调用（测 callSSA / 栈帧创建开销）
const fibSrc = `package main
func fib(n int) int {
	if n < 2 { return n }
	return fib(n-1) + fib(n-2)
}`

// arithSrc 算术循环（测 BinOp/If/Jump/Phi 解释开销）
const arithSrc = `package main
func sumN(n int) int {
	sum := 0
	for i := 0; i < n; i++ {
		sum += i*2%97 + 1
	}
	return sum
}`

// callSrc 脚本内平凡函数调用
const callSrc = `package main
func add(a, b int) int { return a + b }
func benchCall(n int) int {
	s := 0
	for i := 0; i < n; i++ { s = add(s, i) }
	return s
}`

// sliceSrc 切片 append / 索引读写
const sliceSrc = `package main
func benchSlice(n int) int {
	s := make([]int, 0, n)
	for i := 0; i < n; i++ { s = append(s, i) }
	sum := 0
	for i := 0; i < n; i++ { sum += s[i] }
	return sum
}`

// mapSrc map 写入与查找
const mapSrc = `package main
func benchMap(n int) int {
	m := make(map[int]int)
	for i := 0; i < n; i++ { m[i] = i * 3 }
	sum := 0
	for i := 0; i < n; i++ { sum += m[i] }
	return sum
}`

// stringSrc 字符串拼接
const stringSrc = `package main
func benchString(n int) string {
	s := ""
	for i := 0; i < n; i++ { s += "ab" }
	return s
}`

// externalSrc 外部（宿主）函数反射调用
const externalSrc = `package main
import "strings"
func benchExternal(n int) string {
	s := "hello"
	for i := 0; i < n; i++ { s = strings.ToUpper(s) }
	return s
}`

// closureSrc 闭包创建与调用（MakeClosure/FreeVar）
const closureSrc = `package main
func benchClosure(n int) int {
	total := 0
	f := func(x int) { total += x }
	for i := 0; i < n; i++ { f(i) }
	return total
}`

// methodSrc 结构体指针方法调用（Store/FieldAddr + 方法分派）。
// 注意：字段必须导出——解释器经 reflect.StructOf 构造结构体类型，
// 未导出字段缺少 PkgPath 会被 reflect 拒绝（引擎已知限制）。
const methodSrc = `package main
type Counter struct{ N int }
func (c *Counter) Inc() { c.N++ }
func benchMethod(n int) int {
	c := &Counter{}
	for i := 0; i < n; i++ { c.Inc() }
	return c.N
}`

// gcdLoopSrc Tier A：循环 + 取模 + Phi 交换（a, b = b, a%b），测并行移动与整数运算。
const gcdLoopSrc = `package main
func gcdLoop(n int) int {
	total := 0
	for i := 1; i <= n; i++ {
		a, b := i*7+13, 91
		for b != 0 {
			a, b = b, a%b
		}
		total += a
	}
	return total
}`

// nestedLoopSrc Tier A：双层循环累加，无切片，测回边与分支开销。
const nestedLoopSrc = `package main
func nestedLoop(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			s += i ^ j
		}
	}
	return s
}`

// floatLoopSrc Tier A：float64 迭代与 int→float 转换。
const floatLoopSrc = `package main
func floatLoop(n int) float64 {
	x := 1.0
	sum := 0.0
	for i := 1; i <= n; i++ {
		x = x*0.999 + 0.001
		sum += x / float64(i)
	}
	return sum
}`

// workSrc 端到端综合场景（编译 + 执行）
const workSrc = `package main
func work() int {
	sum := 0
	for i := 0; i < 1000; i++ { sum += i }
	return sum
}`

// ---------- 辅助 ----------

func mustBuild(b *testing.B, src string) *Program {
	b.Helper()
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		b.Fatal(err)
	}
	return p
}

func runBench(b *testing.B, src, fn string, args ...interface{}) {
	b.Helper()
	p := mustBuild(b, src)
	b.ResetTimer()
	for b.Loop() {
		if _, err := p.Run(benchSeqID, fn, args...); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------- 编译阶段 ----------

func BenchmarkBuildProgram(b *testing.B) {
	for b.Loop() {
		if _, err := BuildProgram(benchSeqID, "main", workSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildProgramWithImports(b *testing.B) {
	for b.Loop() {
		if _, err := BuildProgram(benchSeqID, "main", externalSrc); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------- 解释执行（预编译后仅测执行） ----------
//
// 分层与验收口径见 openspec/changes/accelerate-gofunction-interpreter/specs/automation/spec.md，
// 分层登记在 bench/compare.py：
//	Tier A（标量热循环/小函数）ArithLoop、Call100、GcdLoop、NestedLoop、FloatLoop
//	Tier B（递归与分派）       Fib18、Method100、Closure100
//	Tier C（内建/宿主）        Slice100、Map100、String100、External100
// 基准名不改，避免破坏 bench_report.md 与其他变更对它们的历史引用。

// ---- Tier A ----

func BenchmarkExecArithLoop(b *testing.B) {
	runBench(b, arithSrc, "sumN", 1000)
}

func BenchmarkExecCall100(b *testing.B) {
	runBench(b, callSrc, "benchCall", 100)
}

func BenchmarkExecGcdLoop(b *testing.B) {
	runBench(b, gcdLoopSrc, "gcdLoop", 200)
}

func BenchmarkExecNestedLoop(b *testing.B) {
	runBench(b, nestedLoopSrc, "nestedLoop", 40)
}

func BenchmarkExecFloatLoop(b *testing.B) {
	runBench(b, floatLoopSrc, "floatLoop", 1000)
}

// ---- Tier B ----

func BenchmarkExecFib18(b *testing.B) {
	runBench(b, fibSrc, "fib", 18)
}

// ---- Tier C（Slice/Map/String/External）与 Tier B（Closure/Method）----

func BenchmarkExecSlice100(b *testing.B) {
	runBench(b, sliceSrc, "benchSlice", 100)
}

func BenchmarkExecMap100(b *testing.B) {
	runBench(b, mapSrc, "benchMap", 100)
}

func BenchmarkExecString100(b *testing.B) {
	runBench(b, stringSrc, "benchString", 100)
}

func BenchmarkExecExternal100(b *testing.B) {
	runBench(b, externalSrc, "benchExternal", 100)
}

func BenchmarkExecClosure100(b *testing.B) {
	runBench(b, closureSrc, "benchClosure", 100)
}

func BenchmarkExecMethod100(b *testing.B) {
	runBench(b, methodSrc, "benchMethod", 100)
}

// ---------- 端到端（编译 + 执行） ----------

func BenchmarkRunEndToEnd(b *testing.B) {
	for b.Loop() {
		if _, err := Run(benchSeqID, workSrc, "work"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExecutorExecute(b *testing.B) {
	ex := NewExecutor(nil)
	defer ex.Close()
	for b.Loop() {
		if _, err := ex.Execute("work", workSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPoolParallelExecute(b *testing.B) {
	// MaxActive 需 ≥ 并行度（GOMAXPROCS），否则并发取用会耗尽池
	pool := NewExecutorPool(ExecutorPoolConfig{MaxIdle: 16, MaxActive: 256})
	defer pool.Close()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ex, err := pool.GetExecutor()
			if err != nil {
				b.Error(err)
				return
			}
			if _, err := ex.Execute("work", workSrc); err != nil {
				b.Error(err)
				return
			}
			ex.Close()
		}
	})
}

// 共享同一 Program 的并发解释执行（只读脚本，测解释器线程安全性下的吞吐）
func BenchmarkProgramRunParallel(b *testing.B) {
	p := mustBuild(b, fibSrc)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := p.Run(benchSeqID, "fib", 14); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

// ---------- 原生 Go 基线（对照） ----------

func BenchmarkNativeFib18(b *testing.B) {
	for b.Loop() {
		_ = nativeFib(18)
	}
}

func BenchmarkNativeSumN1000(b *testing.B) {
	for b.Loop() {
		_ = nativeSumN(1000)
	}
}

func BenchmarkNativeCall100(b *testing.B) {
	for b.Loop() {
		_ = nativeBenchCall(100)
	}
}

func nativeFib(n int) int {
	if n < 2 {
		return n
	}
	return nativeFib(n-1) + nativeFib(n-2)
}

func nativeSumN(n int) int {
	sum := 0
	for i := 0; i < n; i++ {
		sum += i*2%97 + 1
	}
	return sum
}

func nativeBenchCall(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s = s + i
	}
	return s
}

// ---------- Tier A 脚本的原生等价实现与正确性校验 ----------

func nativeGcdLoop(n int) int {
	total := 0
	for i := 1; i <= n; i++ {
		a, b := i*7+13, 91
		for b != 0 {
			a, b = b, a%b
		}
		total += a
	}
	return total
}

func nativeNestedLoop(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			s += i ^ j
		}
	}
	return s
}

func nativeFloatLoop(n int) float64 {
	x := 1.0
	sum := 0.0
	for i := 1; i <= n; i++ {
		x = x*0.999 + 0.001
		sum += x / float64(i)
	}
	return sum
}

// TestBenchKernelsMatchNative 保证基准脚本本身语义正确：
// 若解释器结果与原生 Go 不一致，基准测的就是一个错误的程序。
func TestBenchKernelsMatchNative(t *testing.T) {
	cases := []struct {
		name, src, fn string
		arg           int
		want          interface{}
	}{
		{"arith", arithSrc, "sumN", 1000, nativeSumN(1000)},
		{"call", callSrc, "benchCall", 100, nativeBenchCall(100)},
		{"gcd", gcdLoopSrc, "gcdLoop", 200, nativeGcdLoop(200)},
		{"nested", nestedLoopSrc, "nestedLoop", 40, nativeNestedLoop(40)},
		{"float", floatLoopSrc, "floatLoop", 1000, nativeFloatLoop(1000)},
		{"fib", fibSrc, "fib", 18, nativeFib(18)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := BuildProgram(benchSeqID, "main", c.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Run(benchSeqID, c.fn, c.arg)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("%s(%d) = %v (%T), 原生 = %v (%T)", c.fn, c.arg, got, got, c.want, c.want)
			}
		})
	}
}
