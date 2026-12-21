// 文件说明：diff_programs_test.go — 程序级「原生 Go ↔ 解释器」差分对照（循环、闭包、递归、指针、defer 等）
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffPrograms' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 的差分对照护栏（任务 1.4）
//	         │ 每个用例 = 一段脚本 + 它的原生 Go 孪生实现；逐值比较
//	         ▼
//	[本文件] gofunction/internal/interp/diff_programs_test.go
//	         │ 复用 diff_native_test.go 的 diffRunner / sameValue
//	         ▼
//	[同包] program.go
//
// 与 diff_native_test.go 的分工：那边逐运算符覆盖「单个表达式」，这里覆盖「表达式组合成的
// 程序」，重点是 Phi（循环携带值）、窄整数在循环里累计回绕、跨函数调用传递标量、
// 地址逃逸标量、闭包捕获，这些正是阶段二寄存器化最容易出错的路径。
//
// 主要符号
//
//	type progCase struct {…}
//	diffProgramCases()
//	TestDiffPrograms / TestDiffProgramsKnownDeviations

package interp

import (
	"fmt"
	"reflect"
	"testing"
)

// progCase 是一段脚本及其原生期望。
type progCase struct {
	name string
	src  string
	fn   string
	args []any
	want any
	// pan 非空表示原生会 panic，解释器应返回包含该文案的错误。
	pan string
	// deviation 非空表示旧引擎已知与原生不一致，用例在 TestDiffProgramsKnownDeviations 中
	// 只记录不判失败；新引擎落地后须清空此字段，使其进入主测试。
	deviation string
}

// ---------- 原生孪生实现 ----------

func nXorshift(seed uint64, n int) uint64 {
	x := seed
	for i := 0; i < n; i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
	}
	return x
}

func nLCG32(seed uint32, n int) uint32 {
	x := seed
	for i := 0; i < n; i++ {
		x = x*1664525 + 1013904223
	}
	return x
}

func nInt8Wrap(n int) int8 {
	var s int8
	for i := 0; i < n; i++ {
		s += int8(i) * 3
	}
	return s
}

func nFloat32Round(n int) float32 {
	var s float32
	for i := 0; i < n; i++ {
		s = s + float32(float32(i)*0.1)
	}
	return s
}

func nMix(n int) int64 {
	var acc int64
	for i := 0; i < n; i++ {
		a := int8(i * 7)
		b := uint16(a) * 3
		c := float64(b) / 7
		acc += int64(c) + int64(uint8(i))
	}
	return acc
}

func nCollatz(n int64) int {
	steps := 0
	for n != 1 {
		if n%2 == 0 {
			n /= 2
		} else {
			n = 3*n + 1
		}
		steps++
	}
	return steps
}

func nIsqrt(n uint64) uint64 {
	if n < 2 {
		return n
	}
	x := n
	y := (x + 1) / 2
	for y < x {
		x = y
		y = (x + n/x) / 2
	}
	return x
}

func nPopcount(x uint64) int {
	c := 0
	for x != 0 {
		x &= x - 1
		c++
	}
	return c
}

func nFibIter(n int) uint64 {
	a, b := uint64(0), uint64(1)
	for i := 0; i < n; i++ {
		a, b = b, a+b
	}
	return a
}

func nShortCircuit(n int) int {
	count := 0
	inc := func() bool { count++; return count%3 == 0 }
	hits := 0
	for i := 0; i < n; i++ {
		if i%2 == 0 && inc() {
			hits++
		}
		if i%5 == 0 || inc() {
			hits += 10
		}
	}
	return hits*1000 + count
}

func nClosureCounter(n int) int {
	total := 0
	add := func(x int) { total += x }
	mul := func(x int) { total = total * x % 1000003 }
	for i := 1; i <= n; i++ {
		add(i)
		if i%7 == 0 {
			mul(i)
		}
	}
	return total
}

func nDivMod(a, b int) (int, int) { return a / b, a % b }

func nNamedResults(n int) (sum, prod int) {
	prod = 1
	for i := 1; i <= n; i++ {
		sum += i
		prod *= i
	}
	return
}

func nIsEven(n int) bool {
	if n == 0 {
		return true
	}
	return nIsOdd(n - 1)
}

func nIsOdd(n int) bool {
	if n == 0 {
		return false
	}
	return nIsEven(n - 1)
}

func nAckermann(m, n int) int {
	if m == 0 {
		return n + 1
	}
	if n == 0 {
		return nAckermann(m-1, 1)
	}
	return nAckermann(m-1, nAckermann(m, n-1))
}

type nCounter struct {
	N   int
	Sum float64
}

func (c *nCounter) Add(x int) { c.N++; c.Sum += float64(x) / 2 }
func (c nCounter) Mean() float64 {
	if c.N == 0 {
		return 0
	}
	return c.Sum / float64(c.N)
}

func nStructMethods(n int) float64 {
	c := &nCounter{}
	for i := 0; i < n; i++ {
		c.Add(i)
	}
	return c.Mean()
}

func nPointerLoadAlias() int {
	x := 1
	p := &x
	a := x
	*p = 2
	return a*10 + x
}

func nPhiSwap(n int) int {
	a, b := 1, 2
	for i := 0; i < n; i++ {
		a, b = b, a
	}
	return a*10 + b
}

func nPhiRotate(n int) int {
	a, b, c := 1, 2, 3
	for i := 0; i < n; i++ {
		a, b, c = c, a, b
	}
	return a*100 + b*10 + c
}

func nPhiSwapStrings(n int) string {
	a, b := "x", "y"
	for i := 0; i < n; i++ {
		a, b = b, a
	}
	return a + b
}

func nPhiSwapMixed(n int) string {
	i, s, t := 0, "p", "q"
	for i < n {
		s, t = t, s
		i++
	}
	return s + t
}

func nPhiSwapNested(n int) int {
	a, b := 1, 2
	for i := 0; i < n; i++ {
		for j := 0; j < 3; j++ {
			a, b = b, a+0*j
			b, a = a, b
		}
		a, b = b, a
	}
	return a*10 + b
}

func nPhiSwapFloat(n int) float64 {
	x, y := 1.5, 2.5
	for i := 0; i < n; i++ {
		x, y = y, x
	}
	return x*10 + y
}

func nPhiRotate4(n int) int {
	a, b, c, d := 1, 2, 3, 4
	for i := 0; i < n; i++ {
		a, b, c, d = d, a, b, c
	}
	return a*1000 + b*100 + c*10 + d
}

func nPrefixSums(xs []int) int {
	s := make([]int, len(xs))
	acc := 0
	for i, v := range xs {
		acc += v
		s[i] = acc
	}
	return s[len(s)-1] + s[len(s)/2]
}

func nBubbleSort(xs []int) []int {
	out := append([]int(nil), xs...)
	for i := 0; i < len(out); i++ {
		for j := 0; j+1 < len(out)-i; j++ {
			if out[j] > out[j+1] {
				out[j], out[j+1] = out[j+1], out[j]
			}
		}
	}
	return out
}

func nMapCount(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ {
		m[i%7] += i
	}
	s := 0
	for k, v := range m {
		s += k * v
	}
	return s
}

func nStringHash(s string) uint32 {
	var h uint32
	for i := 0; i < len(s); i++ {
		h = h*31 + uint32(s[i])
	}
	return h
}

func nRuneSum(s string) int {
	t := 0
	for _, r := range s {
		t += int(r)
	}
	return t
}

func nSwitchLoop(n int) int {
	t := 0
outer:
	for i := 0; i < n; i++ {
		switch {
		case i%15 == 0:
			t += 15
		case i%5 == 0:
			t += 5
			fallthrough
		case i%3 == 0:
			t += 3
		default:
			if i > 40 {
				break outer
			}
			t++
		}
	}
	return t
}

func nGoto(n int) int {
	i, s := 0, 0
loop:
	if i < n {
		s += i * i
		i++
		goto loop
	}
	return s
}

func nDeferRecover(a, b int) (r int) {
	defer func() {
		if e := recover(); e != nil {
			r = -1
		}
	}()
	return a / b
}

func nGenericSum[T int8 | int | float64](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	return s
}

func nChannelSum(n int) int {
	ch := make(chan int)
	done := make(chan int)
	go func() {
		s := 0
		for v := range ch {
			s += v
		}
		done <- s
	}()
	for i := 0; i < n; i++ {
		ch <- i * i
	}
	close(ch)
	return <-done
}

func nApply(n int) int {
	apply := func(f func(int) int, x int) int { return f(f(x)) }
	t := 0
	for i := 0; i < n; i++ {
		t += apply(func(v int) int { return v*2 + i }, i)
	}
	return t
}

func nLoopVarClosure() int {
	var fs []func() int
	for i := 0; i < 4; i++ {
		fs = append(fs, func() int { return i })
	}
	t := 0
	for _, f := range fs {
		t = t*10 + f()
	}
	return t
}

func nStructCopy() int {
	a := nCounter{N: 1}
	b := a
	b.N = 5
	a.N++
	return a.N*10 + b.N
}

func nArrayCopy() int {
	a := [3]int{1, 2, 3}
	b := a
	b[0] = 100
	a[1] = 50
	return a[0] + a[1] + a[2] + b[0]*1000
}

func nBoolPhi(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		ok := i%2 == 0
		if i%3 == 0 {
			ok = !ok
		}
		if ok && i > 4 {
			c++
		}
	}
	return c
}

func nUintUnderflow(n int) uint32 {
	var x uint32
	for i := 0; i < n; i++ {
		x -= uint32(i) + 1
	}
	return x
}

func nShiftLoop(n int) int64 {
	var h int64 = 1
	for i := 0; i < n; i++ {
		h = h<<uint(i%70) ^ h>>uint(i%9) + int64(i)
	}
	return h
}

func diffProgramCases() []progCase {
	return []progCase{
		{name: "xorshift64", fn: "f", args: []any{uint64(88172645463325252), 1000}, want: nXorshift(88172645463325252, 1000),
			src: `package main
func f(seed uint64, n int) uint64 {
	x := seed
	for i := 0; i < n; i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
	}
	return x
}`},
		{name: "lcg32", fn: "f", args: []any{uint32(12345), 5000}, want: nLCG32(12345, 5000),
			src: `package main
func f(seed uint32, n int) uint32 {
	x := seed
	for i := 0; i < n; i++ { x = x*1664525 + 1013904223 }
	return x
}`},
		{name: "int8-wrap-accumulate", fn: "f", args: []any{1000}, want: nInt8Wrap(1000),
			src: `package main
func f(n int) int8 {
	var s int8
	for i := 0; i < n; i++ { s += int8(i) * 3 }
	return s
}`},
		{name: "float32-round-each-step", fn: "f", args: []any{2000}, want: nFloat32Round(2000),
			src: `package main
func f(n int) float32 {
	var s float32
	for i := 0; i < n; i++ { s = s + float32(float32(i)*0.1) }
	return s
}`},
		{name: "mixed-conversions", fn: "f", args: []any{3000}, want: nMix(3000),
			src: `package main
func f(n int) int64 {
	var acc int64
	for i := 0; i < n; i++ {
		a := int8(i * 7)
		b := uint16(a) * 3
		c := float64(b) / 7
		acc += int64(c) + int64(uint8(i))
	}
	return acc
}`},
		{name: "collatz", fn: "f", args: []any{int64(837799)}, want: nCollatz(837799),
			src: `package main
func f(n int64) int {
	steps := 0
	for n != 1 {
		if n%2 == 0 { n /= 2 } else { n = 3*n + 1 }
		steps++
	}
	return steps
}`},
		{name: "isqrt-newton", fn: "f", args: []any{uint64(1 << 60)}, want: nIsqrt(1 << 60),
			src: `package main
func f(n uint64) uint64 {
	if n < 2 { return n }
	x := n
	y := (x + 1) / 2
	for y < x {
		x = y
		y = (x + n/x) / 2
	}
	return x
}`},
		{name: "popcount", fn: "f", args: []any{uint64(0xF0F0F0F0DEADBEEF)}, want: nPopcount(0xF0F0F0F0DEADBEEF),
			src: `package main
func f(x uint64) int {
	c := 0
	for x != 0 { x &= x - 1; c++ }
	return c
}`},
		{name: "fib-iter-uint64-wrap", fn: "f", args: []any{150}, want: nFibIter(150),
			src: `package main
func f(n int) uint64 {
	a, b := uint64(0), uint64(1)
	for i := 0; i < n; i++ { a, b = b, a+b }
	return a
}`},
		{name: "short-circuit-side-effects", fn: "f", args: []any{50}, want: nShortCircuit(50),
			src: `package main
func f(n int) int {
	count := 0
	inc := func() bool { count++; return count%3 == 0 }
	hits := 0
	for i := 0; i < n; i++ {
		if i%2 == 0 && inc() { hits++ }
		if i%5 == 0 || inc() { hits += 10 }
	}
	return hits*1000 + count
}`},
		{name: "closure-captured-scalars", fn: "f", args: []any{200}, want: nClosureCounter(200),
			src: `package main
func f(n int) int {
	total := 0
	add := func(x int) { total += x }
	mul := func(x int) { total = total * x % 1000003 }
	for i := 1; i <= n; i++ {
		add(i)
		if i%7 == 0 { mul(i) }
	}
	return total
}`},
		{name: "named-results", fn: "f", args: []any{10}, want: func() any { s, p := nNamedResults(10); return []any{s, p} }(),
			src: `package main
func g(n int) (sum, prod int) {
	prod = 1
	for i := 1; i <= n; i++ { sum += i; prod *= i }
	return
}
func f(n int) []any { s, p := g(n); return []any{s, p} }`},
		{name: "multi-return-divmod", fn: "f", args: []any{-17, 5}, want: func() any { q, r := nDivMod(-17, 5); return []any{q, r} }(),
			src: `package main
func dm(a, b int) (int, int) { return a / b, a % b }
func f(a, b int) []any { q, r := dm(a, b); return []any{q, r} }`},
		{name: "mutual-recursion", fn: "f", args: []any{301}, want: nIsEven(301),
			src: `package main
func isEven(n int) bool { if n == 0 { return true }; return isOdd(n - 1) }
func isOdd(n int) bool { if n == 0 { return false }; return isEven(n - 1) }
func f(n int) bool { return isEven(n) }`},
		{name: "ackermann-2-3", fn: "f", args: []any{2, 3}, want: nAckermann(2, 3),
			src: `package main
func f(m, n int) int {
	if m == 0 { return n + 1 }
	if n == 0 { return f(m-1, 1) }
	return f(m-1, f(m, n-1))
}`},
		{name: "struct-methods-and-fields", fn: "f", args: []any{40}, want: nStructMethods(40),
			src: `package main
type Counter struct { N int; Sum float64 }
func (c *Counter) Add(x int) { c.N++; c.Sum += float64(x) / 2 }
func (c Counter) Mean() float64 { if c.N == 0 { return 0 }; return c.Sum / float64(c.N) }
func f(n int) float64 {
	c := &Counter{}
	for i := 0; i < n; i++ { c.Add(i) }
	return c.Mean()
}`},
		{name: "pointer-swap-through-closure", fn: "f", args: nil, want: []any{2, 1},
			src: `package main
func f() []any {
	a, b := 1, 2
	swap := func(p, q *int) { *p, *q = *q, *p }
	swap(&a, &b)
	return []any{a, b}
}`},
		{name: "prefix-sums-slice", fn: "f", args: []any{[]int{3, 1, 4, 1, 5, 9, 2, 6}}, want: nPrefixSums([]int{3, 1, 4, 1, 5, 9, 2, 6}),
			src: `package main
func f(xs []int) int {
	s := make([]int, len(xs))
	acc := 0
	for i, v := range xs { acc += v; s[i] = acc }
	return s[len(s)-1] + s[len(s)/2]
}`},
		{name: "bubble-sort", fn: "f", args: []any{[]int{5, 2, 9, 1, 5, 6, -3, 0}}, want: nBubbleSort([]int{5, 2, 9, 1, 5, 6, -3, 0}),
			src: `package main
func f(xs []int) []int {
	out := append([]int(nil), xs...)
	for i := 0; i < len(out); i++ {
		for j := 0; j+1 < len(out)-i; j++ {
			if out[j] > out[j+1] { out[j], out[j+1] = out[j+1], out[j] }
		}
	}
	return out
}`},
		{name: "map-count", fn: "f", args: []any{100}, want: nMapCount(100),
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i%7] += i }
	s := 0
	for k, v := range m { s += k * v }
	return s
}`},
		{name: "string-hash-bytes", fn: "f", args: []any{"hello, 世界 — gofunction"}, want: nStringHash("hello, 世界 — gofunction"),
			src: `package main
func f(s string) uint32 {
	var h uint32
	for i := 0; i < len(s); i++ { h = h*31 + uint32(s[i]) }
	return h
}`},
		{name: "rune-range-sum", fn: "f", args: []any{"héllo 世界 😀"}, want: nRuneSum("héllo 世界 😀"),
			src: `package main
func f(s string) int {
	t := 0
	for _, r := range s { t += int(r) }
	return t
}`},
		{name: "switch-fallthrough-labeled-break", fn: "f", args: []any{80}, want: nSwitchLoop(80),
			src: `package main
func f(n int) int {
	t := 0
outer:
	for i := 0; i < n; i++ {
		switch {
		case i%15 == 0: t += 15
		case i%5 == 0:
			t += 5
			fallthrough
		case i%3 == 0: t += 3
		default:
			if i > 40 { break outer }
			t++
		}
	}
	return t
}`},
		{name: "goto-loop", fn: "f", args: []any{30}, want: nGoto(30),
			src: `package main
func f(n int) int {
	i, s := 0, 0
loop:
	if i < n { s += i * i; i++; goto loop }
	return s
}`},
		{name: "defer-recover-divzero-ok", fn: "f", args: []any{10, 2}, want: nDeferRecover(10, 2),
			src: `package main
func f(a, b int) (r int) {
	defer func() { if e := recover(); e != nil { r = -1 } }()
	return a / b
}`},
		{name: "defer-recover-divzero-recovered", fn: "f", args: []any{10, 0}, want: nDeferRecover(10, 0),
			src: `package main
func f(a, b int) (r int) {
	defer func() { if e := recover(); e != nil { r = -1 } }()
	return a / b
}`},
		{name: "divzero-unrecovered", fn: "f", args: []any{10, 0}, pan: "integer divide by zero",
			src: `package main
func f(a, b int) int { return a / b }`},
		{name: "generic-sum-int8-wrap", fn: "f", args: []any{[]int8{100, 100, 100}}, want: nGenericSum([]int8{100, 100, 100}),
			src: `package main
func Sum[T int8 | int | float64](xs []T) T {
	var s T
	for _, x := range xs { s += x }
	return s
}
func f(xs []int8) int8 { return Sum(xs) }`},
		{name: "generic-sum-float64", fn: "f", args: []any{[]float64{0.1, 0.2, 0.3}}, want: nGenericSum([]float64{0.1, 0.2, 0.3}),
			src: `package main
func Sum[T int8 | int | float64](xs []T) T {
	var s T
	for _, x := range xs { s += x }
	return s
}
func f(xs []float64) float64 { return Sum(xs) }`},
		{name: "channel-goroutine-sum", fn: "f", args: []any{20}, want: nChannelSum(20),
			src: `package main
func f(n int) int {
	ch := make(chan int)
	done := make(chan int)
	go func() {
		s := 0
		for v := range ch { s += v }
		done <- s
	}()
	for i := 0; i < n; i++ { ch <- i * i }
	close(ch)
	return <-done
}`},
		{name: "function-values-higher-order", fn: "f", args: []any{12}, want: nApply(12),
			src: `package main
func f(n int) int {
	apply := func(g func(int) int, x int) int { return g(g(x)) }
	t := 0
	for i := 0; i < n; i++ { t += apply(func(v int) int { return v*2 + i }, i) }
	return t
}`},
		{name: "bool-phi", fn: "f", args: []any{60}, want: nBoolPhi(60),
			src: `package main
func f(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		ok := i%2 == 0
		if i%3 == 0 { ok = !ok }
		if ok && i > 4 { c++ }
	}
	return c
}`},
		{name: "uint32-underflow-loop", fn: "f", args: []any{100}, want: nUintUnderflow(100),
			src: `package main
func f(n int) uint32 {
	var x uint32
	for i := 0; i < n; i++ { x -= uint32(i) + 1 }
	return x
}`},
		{name: "shift-counts-over-width-loop", fn: "f", args: []any{300}, want: nShiftLoop(300),
			src: `package main
func f(n int) int64 {
	var h int64 = 1
	for i := 0; i < n; i++ { h = h<<uint(i%70) ^ h>>uint(i%9) + int64(i) }
	return h
}`},

		// ---- 值语义：已确认与原生一致，作为回归护栏 ----
		// ---- 已知旧引擎偏差（见 baseline.md §5）----
		{name: "struct-load-through-pointer-is-a-copy", fn: "f", args: nil, want: 19,
			src: `package main
type C struct{ N int }
func f() int {
	a := C{N: 1}
	p := &a
	b := *p
	p.N = 9
	return b.N*10 + a.N
}`},
		{name: "pointer-load-is-a-copy", fn: "f", args: nil, want: nPointerLoadAlias(),
			src: `package main
func f() int {
	x := 1
	p := &x
	a := x
	*p = 2
	return a*10 + x
}`},
		{name: "phi-swap-in-loop", fn: "f", args: []any{3}, want: nPhiSwap(3),
			src: `package main
func f(n int) int {
	a, b := 1, 2
	for i := 0; i < n; i++ {
		a, b = b, a
	}
	return a*10 + b
}`},
		{name: "phi-rotate3-in-loop", fn: "f", args: []any{3}, want: nPhiRotate(3),
			src: `package main
func f(n int) int {
	a, b, c := 1, 2, 3
	for i := 0; i < n; i++ {
		a, b, c = c, a, b
	}
	return a*100 + b*10 + c
}`},
		{name: "phi-swap-strings", fn: "f", args: []any{3}, want: nPhiSwapStrings(3),
			src: `package main
func f(n int) string {
	a, b := "x", "y"
	for i := 0; i < n; i++ {
		a, b = b, a
	}
	return a + b
}`},
		{name: "phi-swap-mixed-classes", fn: "f", args: []any{5}, want: nPhiSwapMixed(5),
			src: `package main
func f(n int) string {
	i, s, t := 0, "p", "q"
	for i < n {
		s, t = t, s
		i++
	}
	return s + t
}`},
		{name: "phi-swap-nested", fn: "f", args: []any{3}, want: nPhiSwapNested(3),
			src: `package main
func f(n int) int {
	a, b := 1, 2
	for i := 0; i < n; i++ {
		for j := 0; j < 3; j++ {
			a, b = b, a+0*j
			b, a = a, b
		}
		a, b = b, a
	}
	return a*10 + b
}`},
		{name: "phi-swap-float", fn: "f", args: []any{3}, want: nPhiSwapFloat(3),
			src: `package main
func f(n int) float64 {
	x, y := 1.5, 2.5
	for i := 0; i < n; i++ {
		x, y = y, x
	}
	return x*10 + y
}`},
		{name: "phi-rotate4-in-loop", fn: "f", args: []any{3}, want: nPhiRotate4(3),
			src: `package main
func f(n int) int {
	a, b, c, d := 1, 2, 3, 4
	for i := 0; i < n; i++ {
		a, b, c, d = d, a, b, c
	}
	return a*1000 + b*100 + c*10 + d
}`},
		{name: "swap-strings-in-slice", fn: "f", args: nil, want: "ba",
			src: `package main
func f() string {
	s := []string{"a", "b"}
	s[0], s[1] = s[1], s[0]
	return s[0] + s[1]
}`},
		{name: "swap-struct-elements-in-slice", fn: "f", args: nil, want: 31,
			src: `package main
type P struct{ X, Y int }
func f() int {
	ps := []P{{1, 2}, {3, 4}}
	ps[0], ps[1] = ps[1], ps[0]
	return ps[0].X*10 + ps[1].X
}`},
		{name: "swap-array-elements", fn: "f", args: nil, want: 321,
			src: `package main
func f() int {
	a := [3]int{1, 2, 3}
	a[0], a[2] = a[2], a[0]
	return a[0]*100 + a[1]*10 + a[2]
}`},
		{name: "swap-struct-fields-via-pointer", fn: "f", args: nil, want: 21,
			src: `package main
type P struct{ X, Y int }
func f() int {
	p := &P{1, 2}
	p.X, p.Y = p.Y, p.X
	return p.X*10 + p.Y
}`},
		{name: "swap-array-values-in-slice", fn: "f", args: nil, want: 31,
			src: `package main
func f() int {
	xs := [][2]int{{1, 2}, {3, 4}}
	xs[0], xs[1] = xs[1], xs[0]
	return xs[0][0]*10 + xs[1][0]
}`},
		{name: "swap-map-values", fn: "f", args: nil, want: 21,
			src: `package main
func f() int {
	m := map[string]int{"a": 1, "b": 2}
	m["a"], m["b"] = m["b"], m["a"]
	return m["a"]*10 + m["b"]
}`},
		{name: "swap-floats-in-slice", fn: "f", args: nil, want: 26.5,
			src: `package main
func f() float64 {
	x := []float64{1.5, 2.5}
	x[0], x[1] = x[1], x[0]
	return x[0]*10 + x[1]
}`},
		{name: "closure-counter-returned", fn: "f", args: nil, want: 3,
			src: `package main
func f() int {
	mk := func() func() int {
		c := 0
		return func() int { c++; return c }
	}
	g := mk()
	g()
	g()
	return g()
}`},
		{name: "closure-recursive-var", fn: "f", args: nil, want: 610,
			src: `package main
func f() int {
	var fib func(int) int
	fib = func(n int) int {
		if n < 2 {
			return n
		}
		return fib(n-1) + fib(n-2)
	}
	return fib(15)
}`},
		{name: "closure-defer-recover", fn: "f", args: nil, want: 7,
			src: `package main
func f() (r int) {
	defer func() {
		if e := recover(); e != nil {
			r = 7
		}
	}()
	var m map[string]int
	m["a"] = 1
	return 1
}`},
		{name: "closure-in-struct-field", fn: "f", args: nil, want: 42,
			src: `package main
type S struct{ F func(int) int }
func f() int {
	s := S{F: func(x int) int { return x * 2 }}
	return s.F(21)
}`},
		{name: "closure-multi-result-float", fn: "f", args: nil, want: 7.0,
			src: `package main
func f() float64 {
	g := func(a, b float64) (float64, int) { return a * b, int(a) }
	x, y := g(1.5, 4)
	return x + float64(y)
}`},
		{name: "closure-passed-as-arg", fn: "f", args: nil, want: 15,
			src: `package main
func apply(f func(int) int, x int) int { return f(x) }
func f() int {
	base := 10
	return apply(func(i int) int { return i + base }, 5)
}`},
		{name: "closure-called-via-goroutine", fn: "f", args: nil, want: 5,
			src: `package main
func f() int {
	done := make(chan int)
	go func() { done <- 5 }()
	return <-done
}`},
		{name: "closure-immediate-scalar", fn: "f", args: nil, want: 12,
			src: `package main
func f() int {
	return func(a int) int { return a * 3 }(4)
}`},
		{name: "closure-string-result", fn: "f", args: nil, want: "ab-cd",
			src: `package main
func f() string {
	join := func(a, b string) string { return a + "-" + b }
	return join("ab", "cd")
}`},
		{name: "method-value-call", fn: "f", args: nil, want: 2,
			src: `package main
type Counter struct{ N int }
func (c *Counter) Inc() { c.N++ }
func f() int {
	c := &Counter{}
	inc := c.Inc
	inc()
	inc()
	return c.N
}`},
		{name: "closure-mutates-captured-after-return", fn: "f", args: nil, want: 6,
			src: `package main
func f() int {
	var fs []func()
	total := 0
	for i := 1; i <= 3; i++ {
		fs = append(fs, func() { total += i })
	}
	for _, g := range fs {
		g()
	}
	return total
}`},
		{name: "generic-scalar-leaf", fn: "f", args: nil, want: 18.5,
			src: `package main
type Num interface{ ~int | ~float64 }
func Add[T Num](a, b T) T { return a + b }
func Max[T Num](a, b T) T {
	if a > b {
		return a
	}
	return b
}
func f() float64 {
	x := Add(1, 2)
	y := Add(1.5, 2.5)
	z := Max(3, 9)
	w := Max(2.5, 0.5)
	return float64(x) + y + float64(z) + w
}`},
		{name: "generic-slice-map", fn: "f", args: nil, want: 14,
			src: `package main
func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}
func Sum[T int | float64](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	return s
}
func f() int {
	sq := Map([]int{1, 2, 3}, func(x int) int { return x * x })
	return Sum(sq)
}`},
		{name: "loopvar-per-iteration-closure", fn: "f", args: nil, want: nLoopVarClosure(),
			src: `package main
func f() int {
	var fs []func() int
	for i := 0; i < 4; i++ { fs = append(fs, func() int { return i }) }
	t := 0
	for _, g := range fs { t = t*10 + g() }
	return t
}`},
		{name: "struct-value-copy", fn: "f", args: nil, want: nStructCopy(),
			src: `package main
type C struct { N int; Sum float64 }
func f() int {
	a := C{N: 1}
	b := a
	b.N = 5
	a.N++
	return a.N*10 + b.N
}`},
		{name: "array-value-copy", fn: "f", args: nil, want: nArrayCopy(),
			src: `package main
func f() int {
	a := [3]int{1, 2, 3}
	b := a
	b[0] = 100
	a[1] = 50
	return a[0] + a[1] + a[2] + b[0]*1000
}`},
	}
}

// normalize 把脚本侧可能出现的 []any 元素类型差异抹平后再 DeepEqual。
func progEqual(got, want any) bool {
	if sameValue(got, want) {
		return true
	}
	return reflect.DeepEqual(got, want)
}

func runProgCase(t *testing.T, d *diffRunner, c progCase) (ok bool, detail string) {
	t.Helper()
	got, err := d.program(c.src).Run(benchSeqID, c.fn, c.args...)
	if c.pan != "" {
		if err == nil {
			return false, fmt.Sprintf("原生 panic %q，解释器返回 %v", c.pan, got)
		}
		if !containsStr(err.Error(), c.pan) {
			return false, fmt.Sprintf("原生 panic %q，解释器错误: %v", c.pan, err)
		}
		return true, ""
	}
	if err != nil {
		return false, fmt.Sprintf("解释器报错: %v（原生 %v）", err, c.want)
	}
	if !progEqual(got, c.want) {
		return false, fmt.Sprintf("解释器 %v (%T) != 原生 %v (%T)", got, got, c.want, c.want)
	}
	return true, ""
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestDiffPrograms(t *testing.T) {
	d := newDiffRunner(t)
	n := 0
	for _, c := range diffProgramCases() {
		if c.deviation != "" {
			continue
		}
		n++
		t.Run(c.name, func(t *testing.T) {
			if ok, detail := runProgCase(t, d, c); !ok {
				t.Error(detail)
			}
		})
	}
	t.Logf("程序级对照 %d 个", n)
}

// TestDiffProgramsKnownDeviations 只记录已知偏差的现状，不判失败；
// 偏差被修复后用例应改为清空 deviation 字段，转入 TestDiffPrograms。
// 若某个「已知偏差」其实已经一致，会提示可以转正。
func TestDiffProgramsKnownDeviations(t *testing.T) {
	d := newDiffRunner(t)
	for _, c := range diffProgramCases() {
		if c.deviation == "" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			ok, detail := runProgCase(t, d, c)
			if ok {
				t.Logf("已与原生一致，可转入 TestDiffPrograms（清空 deviation）。原备注：%s", c.deviation)
				return
			}
			t.Logf("已知偏差仍存在：%s | %s", c.deviation, detail)
		})
	}
}
