// 文件说明：cancel_flag_test.go — 取消标志（Context.canceled）轮询点的测试
//
// 用法
//
//	覆盖：单块自环 / goto 环 / 嵌套循环 / 无循环递归 / go 协程内死循环 的取消，
//	回边识别（findBackEdges）对不依赖块编号的环都生效
//
// 调用架构
//
//	[本文件] cancel_flag_test.go → RunJSON / BuildProgram（同包）→ compile.go findBackEdges、frame.go pollCancel
//
// 主要符号
//
//	TestCancelPollsAllLoopShapes / TestCancelPollsCallEntry / TestCancelNotSwallowedByRecover
//	TestCancelInGoroutineLoop / TestFindBackEdges

package interp

import (
	"context"
	"testing"
	"time"
)

func cancelWithin(t *testing.T, name, src, fn string, bound time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := RunJSON(ctx, "cf-"+name, name+".go", src, fn, []byte(`1`))
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("%s: 取消后应返回错误", name)
	}
	if elapsed > bound {
		t.Fatalf("%s: 取消未及时生效 elapsed=%v (bound %v) err=%v", name, elapsed, bound, err)
	}
}

// 各种环形状都必须在回边处被取消轮询覆盖。
func TestCancelPollsAllLoopShapes(t *testing.T) {
	cases := map[string]string{
		"selfloop": `package main
func F(x int) int { for { } }`,
		"cond-loop": `package main
func F(x int) int { n := 0; for n >= 0 { n++ ; if n > 1<<40 { n = 0 } }; return n }`,
		"goto-loop": `package main
func F(x int) int {
	n := 0
top:
	n++
	if n > 0 { goto top }
	return n
}`,
		"nested": `package main
func F(x int) int {
	s := 0
	for i := 0; ; i++ {
		for j := 0; j < 1000; j++ { s += j }
		if s < 0 { return s }
	}
}`,
		"continue-label": `package main
func F(x int) int {
	s := 0
outer:
	for {
		for j := 0; j < 10; j++ {
			s++
			if j == 5 { continue outer }
		}
	}
	return s
}`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) { cancelWithin(t, name, src, "F", 2*time.Second) })
	}
}

// 无循环的深递归（每层都只做调用）靠函数调用入口轮询取消。
func TestCancelPollsCallEntry(t *testing.T) {
	src := `package main
func g(n int) int {
	if n == 0 { return 0 }
	return g(n-1) + 1
}
func F(x int) int {
	s := 0
	for s >= 0 { s += g(5000) % 3 }
	return s
}`
	cancelWithin(t, "callentry", src, "F", 2*time.Second)
}

// 脚本的 defer + recover 不能吞掉取消：旧实现里取消是普通 panic，
// `for { func() { defer recover(); for {} }() }` 会把取消吞掉后无限重来。
func TestCancelNotSwallowedByRecover(t *testing.T) {
	src := `package main
func work() {
	defer func() { recover() }()
	for { }
}
func F(x int) int {
	for { work() }
}`
	cancelWithin(t, "swallow", src, "F", 2*time.Second)
}

// go 协程内的死循环：父取消后 Run 不再等待它（waitGoroutines 受 ctx 约束），
// 协程自身也在回边上终止。
func TestCancelInGoroutineLoop(t *testing.T) {
	src := `package main
func F(x int) int {
	go func() { for { } }()
	for { }
}`
	cancelWithin(t, "goloop", src, "F", 2*time.Second)
}

// findBackEdges 的回边判定不依赖块编号：每个环至少有一条边被标记，
// 无环函数一条也没有。
func TestFindBackEdges(t *testing.T) {
	src := `package main
func Loop(n int) int { s := 0; for i := 0; i < n; i++ { s += i }; return s }
func Straight(n int) int { if n > 0 { return n }; return -n }
func Self() { for { } }
`
	p, err := BuildProgram("be", "be.go", src)
	if err != nil {
		t.Fatal(err)
	}
	count := func(name string) int {
		fn := p.mainPkg.Func(name)
		n := 0
		for _, row := range findBackEdges(fn) {
			for _, b := range row {
				if b {
					n++
				}
			}
		}
		return n
	}
	if got := count("Loop"); got != 1 {
		t.Fatalf("Loop 回边数 = %d, want 1", got)
	}
	if got := count("Straight"); got != 0 {
		t.Fatalf("Straight 回边数 = %d, want 0", got)
	}
	if got := count("Self"); got != 1 {
		t.Fatalf("Self 回边数 = %d, want 1", got)
	}
}
