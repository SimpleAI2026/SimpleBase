// 文件说明：golden_cases_test.go — 金标对拍的用例表（任务 7.1）
//
// 用法
//
//	由 golden_test.go 的 TestGolden 使用；新增用例后须在旧引擎树上重新生成金标（见 golden_test.go）。
//
// 调用架构
//
//	[上游] golden_test.go（TestGolden / runGolden）
//	         │ 读取 goldenCases()
//	         ▼
//	[本文件] gofunction/internal/interp/golden_cases_test.go
//
// 用例分组（全部确定性：不依赖时间、map 遍历顺序、goroutine 调度）：
//
//	err-*   运行期错误文案（越界 / nil / 除零 / 类型断言 / panic 各形态 / 通道误用 / re-panic）
//	build-* 编译期错误文案（语法、未定义、类型不符、未使用、缺 return、未知导入）
//	out-*   print / println 输出与 defer / 闭包 / goroutine / select 的可见顺序
//	fmt-*   宿主 fmt 格式化脚本值（结构体 / map / 切片 / 指针 / error / 命名类型）
//	val-*   返回值形态（元组、嵌套容器、泛型、方法值、接口分派）
//
// 刻意不收录：自引用结构体（`type N struct{ Next *N }`）——新旧引擎的 typeChange 都会无限递归并以
// Go 运行时 fatal（stack overflow）杀掉整个进程，无法在进程内断言；这是既有缺陷，见 report.md。
//
// 主要符号
//
//	goldenCases() []goldenCase
//	goldenDeviations map[string]goldenDeviation

package interp

// goldenDeviations 新旧引擎有意不同的用例（原因 + 新引擎期望记录）。
// 每一条都是旧引擎的既有缺陷被修正（见 openspec 变更 accelerate-gofunction-interpreter 的 tasks.md 4.x / report.md），
// 而不是新引擎的「可接受差异」；新增条目必须同样写明是哪个缺陷。
var goldenDeviations = map[string]goldenDeviation{
	"err-negative-shift": {
		reason: "旧引擎对负移位数不报错（结果是 MinInt64）；Go 语义是 panic: negative shift amount",
		want:   goldenRecord{Err: "recover: panic: main.go.go:2:34: runtime error: negative shift amount"},
	},
	"err-nil-pointer-deref": {
		reason: "旧引擎 `return *p`（p 为 nil）静默返回 nil；新引擎在读取处报 reflect 的 zero Value 错误（与旧引擎「取到后再使用」时的文案一致）",
		want:   goldenRecord{Err: "recover: panic: main.go.go:2:35: reflect: call of reflect.Value.Int on zero Value"},
	},
	"err-nil-pointer-use": {
		reason: "旧引擎在 `*p` 之后的使用点（列 46，加法）才报错；新引擎在 `*p` 读取处（列 33）就报错，行号与文案不变，只是更早更准",
		want:   goldenRecord{Err: "recover: panic: main.go.go:2:33: reflect: call of reflect.Value.Int on zero Value"},
	},
	"val-swap-and-rotate": {
		reason: "旧引擎 `s[0], s[3] = s[3], s[0]` 因读取别名得到 [.. 4 4]；Go 语义要求先求值再赋值，正确结果是 [.. 4 1]",
		want:   goldenRecord{Result: "[]int [3 2 1 4 1]"},
	},
}

func goldenCases() []goldenCase {
	return []goldenCase{
		// ---------- 运行期错误 ----------
		{name: "err-slice-index-read", src: gsrc(`func F() int { s := []int{1, 2, 3}; i := 7; return s[i] }`)},
		{name: "err-slice-index-write", src: gsrc(`func F() int { s := []int{1, 2, 3}; i := 7; s[i] = 1; return 0 }`)},
		{name: "err-slice-index-negative", src: gsrc(`func F() int { s := []int{1, 2, 3}; i := -1; return s[i] }`)},
		{name: "err-slice-of-strings-write", src: gsrc(`func F() int { s := []string{"a"}; i := 3; s[i] = "x"; return 0 }`)},
		{name: "err-array-index", src: gsrc(`func F() int { var a [3]int; i := 5; return a[i] }`)},
		{name: "err-array-index-call-result", src: gsrc(`
func mk() [3]int { return [3]int{1, 2, 3} }
func F() int { i := 5; return mk()[i] }`)},
		{name: "err-string-index", src: gsrc(`func F() int { s := "abc"; i := 9; return int(s[i]) }`)},
		{name: "err-slice-bounds-high", src: gsrc(`func F() int { s := []int{1, 2, 3}; h := 9; return len(s[:h]) }`)},
		{name: "err-slice-bounds-order", src: gsrc(`func F() int { s := []int{1, 2, 3}; l, h := 2, 1; return len(s[l:h]) }`)},
		{name: "err-string-slice-bounds", src: gsrc(`func F() int { s := "abc"; h := 9; return len(s[:h]) }`)},
		{name: "err-nil-map-write", src: gsrc(`func F() int { var m map[string]int; m["a"] = 1; return 0 }`)},
		{name: "err-nil-map-write-int-key", src: gsrc(`func F() int { var m map[int]int; m[1] = 1; return 0 }`)},
		{name: "err-divide-by-zero", src: gsrc(`func F() int { a, b := 10, 0; return a / b }`)},
		{name: "err-modulo-by-zero", src: gsrc(`func F() int { a, b := 10, 0; return a % b }`)},
		{name: "err-nil-pointer-field", src: gsrc(`
type P struct{ X int }
func F() int { var p *P; return p.X }`)},
		{name: "err-nil-pointer-field-write", src: gsrc(`
type P struct{ X int }
func F() int { var p *P; p.X = 1; return 0 }`)},
		{name: "err-nil-pointer-deref", src: gsrc(`func F() int { var p *int; return *p }`)},
		{name: "err-nil-pointer-use", src: gsrc(`func F() int { var p *int; x := *p; return x + 1 }`)},
		{name: "err-nil-pointer-store", src: gsrc(`func F() int { var p *int; *p = 3; return 1 }`)},
		{name: "err-type-assert-fail", src: gsrc(`func F() int { var x interface{} = "s"; return x.(int) }`)},
		{name: "err-type-assert-nil", src: gsrc(`func F() int { var x interface{}; return x.(int) }`)},
		{name: "err-type-assert-struct", src: gsrc(`
type A struct{ X int }
type B struct{ X int }
func F() int { var x interface{} = A{1}; return x.(B).X }`)},
		{name: "err-panic-string", src: gsrc(`func F() int { panic("boom") }`)},
		{name: "err-panic-error", src: gsrc(`
import "errors"
func F() int { panic(errors.New("an error")) }`)},
		{name: "err-panic-sprintf", src: gsrc(`
import "fmt"
func F() int { panic(fmt.Sprintf("bad %d", 42)) }`)},
		{name: "err-panic-int", src: gsrc(`func F() int { panic(42) }`)},
		{name: "err-panic-struct", src: gsrc(`
type E struct{ Code int }
func F() int { panic(E{7}) }`)},
		{name: "err-panic-nested-call", src: gsrc(`
func inner(n int) int {
	if n == 0 { panic("deep") }
	return inner(n-1) + 1
}
func F() int { return inner(3) }`)},
		{name: "err-panic-in-closure", src: gsrc(`
func F() int {
	f := func() int { var m map[int]int; m[1] = 2; return 0 }
	return f()
}`)},
		{name: "err-make-negative-len", src: gsrc(`func F() int { n := -1; return len(make([]int, n)) }`)},
		{name: "err-close-closed-chan", src: gsrc(`func F() int { ch := make(chan int); close(ch); close(ch); return 0 }`)},
		{name: "err-send-on-closed-chan", src: gsrc(`func F() int { ch := make(chan int, 1); close(ch); ch <- 1; return 0 }`)},
		{name: "err-close-nil-chan", src: gsrc(`func F() int { var ch chan int; close(ch); return 0 }`)},
		{name: "err-call-nil-func", src: gsrc(`func F() int { var f func() int; return f() }`)},
		{name: "err-negative-shift", src: gsrc(`func F() int { n := -1; return 1 << n }`)},
		{name: "err-repanic-in-defer", src: gsrc(`
import "fmt"
func F() int {
	defer func() { r := recover(); panic(fmt.Sprint("re:", r)) }()
	panic("first")
}`)},
		{name: "err-panic-after-defer-output", src: gsrc(`
func F() int {
	defer println("deferred 1")
	defer func() { println("deferred 2") }()
	var m map[int]int
	m[0] = 1
	return 0
}`)},
		{name: "err-recover-then-return-ok", src: gsrc(`
func F() (r int) {
	defer func() { if e := recover(); e != nil { r = -1 } }()
	var s []int
	return s[3]
}`)},

		// ---------- 编译期错误 ----------
		{name: "build-syntax-error", src: "package main\nfunc F() int { return ( }\n"},
		{name: "build-undefined-variable", src: gsrc(`func F() int { return missing }`)},
		{name: "build-undefined-function", src: gsrc(`func F() int { return nope(1) }`)},
		{name: "build-type-mismatch", src: gsrc(`func F() int { var s string = 1; return len(s) }`)},
		{name: "build-return-type-mismatch", src: gsrc(`func F() int { return "x" }`)},
		{name: "build-unused-variable", src: gsrc(`func F() int { x := 1; return 0 }`)},
		{name: "build-unused-import", src: gsrc(`
import "strings"
func F() int { return 0 }`)},
		{name: "build-missing-return", src: gsrc(`func F() int { if true { return 1 } }`)},
		{name: "build-wrong-arg-count", src: gsrc(`
func g(a, b int) int { return a + b }
func F() int { return g(1) }`)},
		{name: "build-unknown-import", src: gsrc(`
import "no/such/pkg"
func F() int { return 0 }`)},
		{name: "build-assign-to-const", src: gsrc(`
const c = 1
func F() int { c = 2; return c }`)},
		{name: "build-missing-method", src: gsrc(`
type I interface{ M() }
type T struct{}
func F() int { var i I = T{}; _ = i; return 0 }`)},
		{name: "build-redeclared", src: gsrc(`
func F() int { a := 1; a := 2; return a }`)},
		{name: "build-no-main-func-ok", src: gsrc(`func F() int { return 1 }`)},

		// ---------- print / println 与执行顺序 ----------
		{name: "out-print-println-mixed", src: gsrc(`
func F() int {
	print(1, " ", 2.5, " ", "a", " ", true, "\n")
	println(1, 2.5, "a", true)
	println()
	println("x", 'y')
	return 0
}`)},
		{name: "out-println-loop", src: gsrc(`
func F() int {
	for i := 0; i < 5; i++ { println("i =", i, i*i) }
	return 0
}`)},
		{name: "out-defer-lifo", src: gsrc(`
func F() int {
	for i := 0; i < 4; i++ { defer println("defer", i) }
	println("body")
	return 0
}`)},
		{name: "out-defer-modifies-named-result", src: gsrc(`
func F() (r int) {
	defer func() { r *= 2; println("r =", r) }()
	r = 21
	return r
}`)},
		{name: "out-recover-prints", src: gsrc(`
func F() int {
	defer func() { println("recovered:", recover()) }()
	var a []int
	_ = a[2]
	return 0
}`)},
		{name: "out-closure-counter", src: gsrc(`
func counter() func() int { c := 0; return func() int { c++; return c } }
func F() int {
	a, b := counter(), counter()
	println(a(), a(), a(), b(), b())
	return a() + b()
}`)},
		{name: "out-goroutine-channel-order", src: gsrc(`
func F() int {
	ch := make(chan int)
	done := make(chan bool)
	go func() {
		for v := range ch { println("got", v) }
		done <- true
	}()
	for i := 0; i < 4; i++ { ch <- i * 10 }
	close(ch)
	<-done
	return 0
}`)},
		{name: "out-select-default", src: gsrc(`
func F() int {
	ch := make(chan int, 1)
	for i := 0; i < 3; i++ {
		select {
		case ch <- i: println("sent", i)
		default: println("full", i)
		}
	}
	println("recv", <-ch)
	return 0
}`)},
		{name: "out-labeled-loops", src: gsrc(`
func F() int {
	n := 0
outer:
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if j == 2 { continue outer }
			if i == 3 { break outer }
			println(i, j)
			n++
		}
	}
	return n
}`)},
		{name: "out-switch-fallthrough", src: gsrc(`
func F() int {
	for i := 0; i < 4; i++ {
		switch i {
		case 0: println("zero"); fallthrough
		case 1: println("one")
		case 2: println("two")
		default: println("other")
		}
	}
	return 0
}`)},
		{name: "out-goto", src: gsrc(`
func F() int {
	i := 0
loop:
	if i < 3 { println("goto", i); i++; goto loop }
	return i
}`)},
		{name: "out-string-range-bytes", src: gsrc(`
func F() int {
	for i, r := range "aé" { println(i, r) }
	return 0
}`)},
		{name: "out-method-and-interface-dispatch", src: gsrc(`
type Shape interface{ Area() int }
type Sq struct{ S int }
type Rc struct{ W, H int }
func (s Sq) Area() int { return s.S * s.S }
func (r *Rc) Area() int { return r.W * r.H }
func F() int {
	shapes := []Shape{Sq{3}, &Rc{2, 5}}
	t := 0
	for _, s := range shapes { println(s.Area()); t += s.Area() }
	return t
}`)},
		{name: "out-panic-recover-order", src: gsrc(`
func a() { defer println("a defer"); b() }
func b() { defer println("b defer"); panic("p") }
func F() int {
	defer func() { println("recovered", recover()) }()
	a()
	println("unreachable")
	return 0
}`)},

		// ---------- fmt 格式化脚本值 ----------
		{name: "fmt-struct-v-plus-T", src: gsrc(`
import "fmt"
type P struct { X, Y int; Name string }
func F() string {
	p := P{1, 2, "n"}
	return fmt.Sprintf("%v|%+v|%T", p, p, p)
}`)},
		{name: "fmt-pointer-to-struct", src: gsrc(`
import "fmt"
type P struct{ X int }
func F() string { p := &P{5}; return fmt.Sprintf("%v|%+v", p, p) }`)},
		{name: "fmt-map-slice-nested", src: gsrc(`
import "fmt"
func F() string {
	m := map[string][]int{"b": {2}, "a": {1, 1}}
	return fmt.Sprintf("%v|%d|%T", m, len(m), m)
}`)},
		{name: "fmt-verbs-numbers", src: gsrc(`
import "fmt"
func F() string {
	return fmt.Sprintf("%d|%5d|%-5d|%05d|%x|%X|%o|%b|%c|%q|%U", 42, 42, 42, 42, 255, 255, 8, 5, 'A', 'A', 0x1F600)
}`)},
		{name: "fmt-verbs-floats-strings", src: gsrc(`
import "fmt"
func F() string {
	return fmt.Sprintf("%f|%.2f|%8.3f|%e|%g|%s|%q|%10s|%-10s|", 3.14159, 3.14159, 3.14159, 1234.5678, 0.000001234, "hi", "hi", "hi", "hi")
}`)},
		{name: "fmt-bool-nil-error", src: gsrc(`
import ("errors"; "fmt")
func F() string {
	var e error
	var p *int
	return fmt.Sprintf("%v|%v|%v|%v", true, e, p, errors.New("bad"))
}`)},
		{name: "fmt-named-types", src: gsrc(`
import "fmt"
type Celsius float64
type ID int
type Names []string
func F() string {
	return fmt.Sprintf("%v|%v|%v|%T|%T", Celsius(36.6), ID(7), Names{"a", "b"}, Celsius(1), ID(2))
}`)},
		{name: "fmt-array-and-interface-slice", src: gsrc(`
import "fmt"
func F() string {
	a := [3]int{1, 2, 3}
	var is []interface{} = []interface{}{1, "a", 2.5, nil, true}
	return fmt.Sprintf("%v|%v|%d", a, is, len(is))
}`)},
		{name: "fmt-sprint-sprintln", src: gsrc(`
import "fmt"
func F() string { return fmt.Sprint("a", 1, 2, "b", "c", 3.5) + fmt.Sprintln("x", 1) }`)},
		{name: "fmt-errorf-wrap", src: gsrc(`
import ("errors"; "fmt")
func F() string {
	base := errors.New("base")
	e := fmt.Errorf("wrapped: %w", base)
	return fmt.Sprintf("%v|%v", e, errors.Is(e, base))
}`)},

		// ---------- 返回值形态 ----------
		{name: "val-tuple-as-slice", src: gsrc(`
func pair() (int, string) { return 7, "seven" }
func F() []interface{} { a, b := pair(); return []interface{}{a, b, a * 2} }`)},
		{name: "val-nested-containers", src: gsrc(`
func F() map[string][]int {
	m := map[string][]int{}
	for i := 0; i < 5; i++ { k := "odd"; if i%2 == 0 { k = "even" }; m[k] = append(m[k], i) }
	return m
}`)},
		{name: "val-struct-result", src: gsrc(`
type P struct { X, Y int; S string }
func F() P { return P{1, 2, "z"} }`)},
		{name: "val-slice-aliasing-append", src: gsrc(`
func F() []int {
	a := make([]int, 3, 10)
	b := append(a, 1)
	c := append(a, 2)
	return []int{b[3], c[3], len(a), cap(a)}
}`)},
		{name: "val-array-value-copy", src: gsrc(`
func F() []int {
	a := [3]int{1, 2, 3}
	b := a
	b[0] = 100
	return []int{a[0], b[0]}
}`)},
		{name: "val-struct-copy-vs-pointer", src: gsrc(`
type C struct{ N int }
func F() []int {
	a := C{1}
	b := a
	b.N = 2
	p := &a
	p.N = 3
	return []int{a.N, b.N, p.N}
}`)},
		{name: "val-swap-and-rotate", src: gsrc(`
func F() []int {
	a, b, c := 1, 2, 3
	a, b = b, a
	a, b, c = c, a, b
	s := []int{1, 2, 3, 4}
	s[0], s[3] = s[3], s[0]
	return []int{a, b, c, s[0], s[3]}
}`)},
		{name: "val-generic-sum-and-map", src: gsrc(`
type Num interface{ ~int | ~float64 }
func Sum[T Num](xs []T) T { var s T; for _, x := range xs { s += x }; return s }
func Map[T, U any](xs []T, f func(T) U) []U { r := make([]U, 0, len(xs)); for _, x := range xs { r = append(r, f(x)) }; return r }
func F() []interface{} {
	return []interface{}{Sum([]int{1, 2, 3}), Sum([]float64{0.5, 0.25}), Map([]int{1, 2}, func(i int) string { return string(rune('a' + i)) })}
}`)},
		{name: "val-method-value-and-closure", src: gsrc(`
type C struct{ N int }
func (c *C) Inc() int { c.N++; return c.N }
func F() []int {
	c := &C{}
	f := c.Inc
	f(); f()
	return []int{c.N, f()}
}`)},
		{name: "val-variadic-and-defaults", src: gsrc(`
func sum(base int, xs ...int) int { for _, x := range xs { base += x }; return base }
func F() []int { return []int{sum(1), sum(1, 2), sum(1, 2, 3), sum(1, []int{4, 5}...)} }`)},
		{name: "val-const-iota-and-shadow", src: gsrc(`
const ( A = iota; B; C )
type Day int
const ( Mon Day = iota + 1; Tue )
func F() []int {
	x := 1
	{ x := 2; _ = x }
	return []int{A, B, C, int(Mon), int(Tue), x}
}`)},
		{name: "val-integer-wraparound", src: gsrc(`
func F() []interface{} {
	var a int8 = 127
	a++
	var b uint8 = 0
	b--
	var c uint32 = 1 << 31
	c *= 2
	var d int64 = -9223372036854775808
	d--
	return []interface{}{a, b, c, d}
}`)},
		{name: "val-float-edge", src: gsrc(`
import "math"
func F() []interface{} {
	z := 0.0
	return []interface{}{1 / z, -1 / z, math.IsNaN(z / z), float32(0.1) + float32(0.2), 0.1 + 0.2}
}`)},
		{name: "val-string-ops", src: gsrc(`
import "strings"
func F() []interface{} {
	s := "héllo, 世界"
	return []interface{}{len(s), len([]rune(s)), strings.ToUpper(s), s[1:3] == "é", string([]rune(s)[7:]), strings.Repeat("ab", 3)}
}`)},
		{name: "val-map-delete-and-len", src: gsrc(`
func F() []int {
	m := map[int]int{1: 1, 2: 2, 3: 3}
	delete(m, 2)
	delete(m, 99)
	v, ok := m[2]
	_, ok2 := m[3]
	n := 0
	if ok { n++ }
	if ok2 { n += 10 }
	return []int{len(m), v, n}
}`)},
		{name: "val-embedded-struct-promotion", src: gsrc(`
type Base struct{ ID int }
func (b Base) Describe() string { return "base" }
type Derived struct { Base; Name string }
func F() []interface{} {
	d := Derived{Base{7}, "d"}
	return []interface{}{d.ID, d.Describe(), d.Name}
}`)},
		{name: "val-interface-nil-vs-typed-nil", src: gsrc(`
type T struct{}
func F() []bool {
	var p *T
	var i interface{} = p
	var j interface{}
	return []bool{i == nil, j == nil, p == nil}
}`)},
		{name: "val-copy-builtin", src: gsrc(`
func F() []int {
	dst := make([]int, 3)
	n := copy(dst, []int{9, 8, 7, 6})
	m := copy(dst[1:], []int{1})
	return []int{n, m, dst[0], dst[1], dst[2]}
}`)},
		{name: "val-closure-captures-loop-var", src: gsrc(`
func F() []int {
	var fs []func() int
	for i := 0; i < 3; i++ { fs = append(fs, func() int { return i }) }
	r := []int{}
	for _, f := range fs { r = append(r, f()) }
	return r
}`)},
	}
}
