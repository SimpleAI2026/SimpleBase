// 文件说明：inline_test.go — 小叶函数内联（inline.go）的语义与边界测试
//
// 用法
//
//	go test ./internal/interp -run 'TestInline' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 4.5（设计 D5）
//	         │ 内联后的结果必须与原生一致；不满足条件的被调函数必须仍走调用路径并保留原有报错位置
//	         ▼
//	[本文件] gofunction/internal/interp/inline_test.go
//	         │ 依赖
//	         ▼
//	[同包] inline.go、compilecall.go、diff_native_test.go（diffRunner）
//
// 主要符号
//
//	TestInlineMatchesNative / TestInlineNotAppliedKeepsCallPath / TestInlineActuallyInlines

package interp

import (
	"strings"
	"testing"
)

func nInlineHelpers(a, b int, x, y float64, u uint8, i8 int8) float64 {
	add := func(p, q int) int { return p + q }
	sq := func(p int) int { return p * p }
	// 显式舍入：阻止原生编译器把乘加融合成 FMA（解释器逐步舍入）
	mix := func(p int, q float64) float64 { return float64(float64(p)*q) + 1 }
	id := func(p int) int { return p }
	wrap := func(p, q uint8) uint8 { return p*q + 200 }
	neg8 := func(p int8) int8 { return -p - 100 }
	fsub := func(p, q float64) float64 { return p - q*2 }
	s := add(add(a, b), 5) + sq(a-b) + id(b)
	f := mix(s, x) + fsub(x, y)
	return f + float64(wrap(u, 3)) + float64(neg8(i8))
}

func TestInlineMatchesNative(t *testing.T) {
	d := newDiffRunner(t)
	src := `package main
func add(p, q int) int            { return p + q }
func sq(p int) int                { return p * p }
func mix(p int, q float64) float64 { return float64(p)*q + 1 }
func id(p int) int                { return p }
func wrap(p, q uint8) uint8       { return p*q + 200 }
func neg8(p int8) int8            { return -p - 100 }
func fsub(p, q float64) float64   { return p - q*2 }
func f(a, b int, x, y float64, u uint8, i8 int8) float64 {
	s := add(add(a, b), 5) + sq(a-b) + id(b)
	f := mix(s, x) + fsub(x, y)
	return f + float64(wrap(u, 3)) + float64(neg8(i8))
}`
	cases := []struct {
		a, b int
		x, y float64
		u    uint8
		i8   int8
	}{
		{1, 2, 1.5, 2.5, 7, 3},
		{-40, 99, 0.1, -3.25, 255, -128},
		{1 << 40, -(1 << 41), 1e10, 1e-10, 0, 127},
		{0, 0, 0, 0, 100, 0},
	}
	for _, c := range cases {
		want := nInlineHelpers(c.a, c.b, c.x, c.y, c.u, c.i8)
		d.check(src, "f", "inline-helpers", "", want, c.a, c.b, c.x, c.y, c.u, c.i8)
	}
}

// 带除法的被调函数不满足内联条件：仍走调用路径，panic 位置指向被调函数内的那一行。
func TestInlineNotAppliedKeepsCallPath(t *testing.T) {
	src := "package main\nfunc div(a, b int) int {\n\treturn a / b\n}\nfunc f(a, b int) int {\n\treturn div(a, b) + 1\n}\n"
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Run(benchSeqID, "f", 7, 2); err != nil || got != 4 {
		t.Fatalf("got=%v err=%v", got, err)
	}
	_, err = p.Run(benchSeqID, "f", 1, 0)
	if err == nil || !strings.Contains(err.Error(), "main.go:3:") {
		t.Fatalf("期望错误位置在被调函数 main.go:3，得到 %v", err)
	}
}

// 内联真的发生：调用点不再产生帧（深递归 + 内联叶函数不增加调用深度的间接证据：
// 分配数与迭代次数无关，且 Call100 一类循环不进入 callStaticBits）。
func TestInlineActuallyInlines(t *testing.T) {
	src := `package main
func add(a, b int) int { return a + b }
func f(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s = add(s, i)
	}
	return s
}`
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	cf := p.funcOf(p.mainPkg.Func("f"))
	cf.ready()
	if cf.layout.inlBase == 0 || cf.layout.nRegs <= cf.layout.inlBase {
		t.Fatalf("add 应被内联：inlBase=%d nRegs=%d", cf.layout.inlBase, cf.layout.nRegs)
	}
	if got, err := p.Run(benchSeqID, "f", 1000); err != nil || got != 499500 {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

// 含 defer / recover 的被调函数、递归函数都不内联，行为与调用路径一致。
func TestInlineSkipsDeferAndRecursion(t *testing.T) {
	d := newDiffRunner(t)
	src := `package main
func guarded(a int) (r int) {
	defer func() {
		if e := recover(); e != nil {
			r = -a
		}
	}()
	var arr []int
	if a > 5 {
		_ = arr[a]
	}
	return a + 1
}
func fact(n int) int {
	if n <= 1 {
		return 1
	}
	return n * fact(n-1)
}
func f() int { return guarded(3)*1000 + guarded(9) + fact(5) }`
	d.check(src, "f", "defer-recursion", "", 4*1000-9+120)

	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	cf := p.funcOf(p.mainPkg.Func("f"))
	cf.ready()
	if cf.layout.inlBase != 0 {
		t.Fatalf("guarded / fact 不应被内联，inlBase=%d", cf.layout.inlBase)
	}
}
