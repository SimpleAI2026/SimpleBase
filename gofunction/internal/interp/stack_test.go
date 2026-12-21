// 文件说明：stack_test.go — 帧栈（stack.go）的行为测试
//
// 用法
//
//	覆盖：调用深度超限返回 error 且进程存活、脚本不能 recover 深度错误、
//	recover 后栈顶回退并可继续调用、宿主回调 / go 协程中的无限递归、
//	深递归跨 slab 块增长、栈归池后无残留引用
//
// 调用架构
//
//	[本文件] stack_test.go → RunJSON / BuildProgram（同包）→ stack.go
//
// 主要符号
//
//	TestStackDepthErrorNotRecoverable / TestStackRecoverRewindsTop / TestStackHostCallbackRecursion
//	TestStackGoroutineInfiniteRecursion / TestStackChunkGrowth / TestStackReleaseClearsSlots

package interp

import (
	"context"
	"strings"
	"testing"
)

// 脚本里的 defer+recover 不能吞掉深度超限：它对应 Go 的栈溢出 fatal，
// 语义上等价于进程级致命错误，只能由 Run 入口转成 error。
func TestStackDepthErrorNotRecoverable(t *testing.T) {
	src := `package main
var swallowed int
func inf(n int) int {
	defer func() { if recover() != nil { swallowed++ } }()
	return inf(n+1) + 1
}
func F(x int) int { return inf(0) }
func G(x int) int { return x + 1 }
`
	_, err := RunJSON(context.Background(), "sd1", "sd.go", src, "F", []byte(`0`))
	if err == nil || !strings.Contains(err.Error(), "depth exceeded") {
		t.Fatalf("want depth exceeded error, got %v", err)
	}
	got, err := RunJSON(context.Background(), "sd1", "sd.go", src, "G", []byte(`41`))
	if err != nil || string(got) != "42" {
		t.Fatalf("后续调用: got=%s err=%v", got, err)
	}
}

// recover 之后栈顶回退到恢复帧：之后继续调用不会越过旧栈顶，结果正确。
func TestStackRecoverRewindsTop(t *testing.T) {
	src := `package main
func boom(n int) int {
	if n == 0 { panic("x") }
	return boom(n-1) + 1
}
func safe(n int) (r int) {
	defer func() { if recover() != nil { r = -1 } }()
	return boom(n)
}
func fib(n int) int {
	if n < 2 { return n }
	return fib(n-1) + fib(n-2)
}
func F(x int) int {
	s := 0
	for i := 0; i < 50; i++ {
		s += safe(200) // 每次 panic 跳过 200 个死帧
		s += fib(10)   // recover 后紧接着在同一栈上继续深调用
	}
	return s
}
`
	got, err := RunJSON(context.Background(), "sr1", "sr.go", src, "F", []byte(`0`))
	if err != nil {
		t.Fatal(err)
	}
	// 50 * (-1 + 55)
	if string(got) != "2700" {
		t.Fatalf("got %s, want 2700", got)
	}
}

// 经宿主回调（sort.Slice 的 less）无限递归：深度计数在新栈上清零，
// 靠 Context 的在途回调计数兜底，必须返回 error 而不是崩进程。
func TestStackHostCallbackRecursion(t *testing.T) {
	src := `package main
import "sort"
func rec(n int) int {
	xs := []int{2, 1}
	sort.Slice(xs, func(i, j int) bool { rec(n + 1); return xs[i] < xs[j] })
	return n
}
func F(x int) int { return rec(0) }
func G(x int) int { return x * 2 }
`
	_, err := RunJSON(context.Background(), "sh1", "sh.go", src, "F", []byte(`0`))
	if err == nil {
		t.Fatal("经宿主回调的无限递归应返回错误")
	}
	got, err := RunJSON(context.Background(), "sh1", "sh.go", src, "G", []byte(`21`))
	if err != nil || string(got) != "42" {
		t.Fatalf("后续调用: got=%s err=%v", got, err)
	}
}

// go 协程中的无限递归：协程自带栈，超限终结该协程（输出 goroutine panic），
// 进程存活，主协程照常返回（Run 会等待协程结束后再返回结果）。深度错误不执行
// 脚本 defer，所以这里不依赖 defer 通知主协程。
func TestStackGoroutineInfiniteRecursion(t *testing.T) {
	src := `package main
func inf(n int) int { return inf(n+1) + 1 }
func F(x int) int {
	go func() { inf(0) }()
	return x + 1
}
`
	got, err := RunJSON(context.Background(), "sg1", "sg.go", src, "F", []byte(`41`))
	if err != nil || string(got) != "42" {
		t.Fatalf("got=%s err=%v", got, err)
	}
}

// 深度远超单块 slab 容量（首块 4096 槽，每层 ≥3 槽）：跨块增长与回收正确。
func TestStackChunkGrowth(t *testing.T) {
	src := `package main
func sum(n int) int {
	if n == 0 { return 0 }
	a, b, c := n, n*2, n*3
	return sum(n-1) + a + b - c + n
}
func F(x int) int { return sum(x) }
`
	got, err := RunJSON(context.Background(), "sc1", "sc.go", src, "F", []byte(`20000`))
	if err != nil {
		t.Fatal(err)
	}
	// 每层贡献 n + 2n - 3n + n = n  → n(n+1)/2
	if string(got) != "200010000" {
		t.Fatalf("got %s, want 200010000", got)
	}
}

// 归还到池的栈不应残留对象引用：reset 后已用槽位全部为零值。
func TestStackReleaseClearsSlots(t *testing.T) {
	src := `package main
func mk(n int) []int { return make([]int, n) }
func F(x int) int { return len(mk(x)) }
`
	p, err := BuildProgram("sx", "sx.go", src)
	if err != nil {
		t.Fatal(err)
	}
	st := newExecStack()
	caller := &frame{program: p, context: newCallContext(), seqid: "sx", stack: st}
	cf := p.funcOf(p.mainPkg.Func("mk"))
	cf.ready()
	fr := st.push(caller, cf)
	for i := range fr.env {
		fr.env[i] = intValue(7)
	}
	// 模拟 panic 传播：不 pop，直接 reset
	st.reset()
	for c := range st.objs.chunks {
		for i, v := range st.objs.chunks[c] {
			if v != nil {
				t.Fatalf("chunk %d slot %d 未清零", c, i)
			}
		}
	}
	if st.depth != 0 || st.objs.top != (slabMark{}) || st.regs.top != (slabMark{}) {
		t.Fatalf("栈顶未复位: depth=%d objs=%v regs=%v", st.depth, st.objs.top, st.regs.top)
	}
}
