// 文件说明：characterize_test.go — 优化前行为的特征化测试（固化现状，作为后续重构的护栏）
//
// 用法
//
//	go test ./internal/interp -run 'TestChar' -v
//	GF_CHAR=1 go test ./internal/interp -run TestCharRecursionDepthSurvey -v   // 递归深度实测（会起子进程，含会崩溃的无限递归）
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 1.5
//	         │ 把「改动前就成立」的行为固化成测试：goroutine 内递归、宿主回调脚本函数、
//	         │ 闭包在创建者返回后被调用、取消后复用同一脚本、有界深度递归
//	         ▼
//	[本文件] gofunction/internal/interp/characterize_test.go
//	         │ 递归深度实测用子进程（re-exec 测试二进制），避免 Go 运行时 fatal 拖垮测试进程
//	         ▼
//	[同包] jsonrun.go, program.go
//
// 无限递归目前会让 Go 运行时 fatal（见 baseline.md §6），属缺陷而非特性，所以不在这里固化为
// 「预期行为」；任务 2.3 引入栈深度上限后，TestCharInfiniteRecursionReturnsError 才启用。
//
// 主要符号
//
//	TestCharGoroutineRecursion / TestCharHostCallbackScriptFunc / TestCharClosureEscapesCreator
//	TestCharCancelThenReuse / TestCharBoundedDeepRecursion / TestCharInfiniteRecursionReturnsError
//	TestCharRecursionDepthSurvey / TestCharRecursionChild（子进程入口）

package interp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// recursionLimitImplemented 在任务 2.3 引入栈深度上限后改为 true，
// 届时 TestCharInfiniteRecursionReturnsError 开始断言「无限递归返回可恢复错误」。
const recursionLimitImplemented = true

func TestCharGoroutineRecursion(t *testing.T) {
	src := `package main
func fib(n int) int {
	if n < 2 { return n }
	return fib(n-1) + fib(n-2)
}
func F(x int) int {
	ch := make(chan int)
	for i := 0; i < 4; i++ {
		go func(k int) { ch <- fib(10 + k) }(i)
	}
	s := 0
	for i := 0; i < 4; i++ { s += <-ch }
	return s
}`
	got, err := RunJSON(context.Background(), "ch1", "g.go", src, "F", []byte(`0`))
	if err != nil {
		t.Fatal(err)
	}
	// fib(10)+fib(11)+fib(12)+fib(13) = 55+89+144+233
	if string(got) != "521" {
		t.Fatalf("got %s, want 521", got)
	}
}

func TestCharHostCallbackScriptFunc(t *testing.T) {
	src := `package main
import "sort"
func F(x int) []int {
	xs := []int{5, 2, 9, 1, 5, 6, -3, 0}
	calls := 0
	sort.Slice(xs, func(i, j int) bool { calls++; return xs[i] < xs[j] })
	if calls == 0 { return nil }
	return xs
}`
	got, err := RunJSON(context.Background(), "ch2", "cb.go", src, "F", []byte(`0`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[-3,0,1,2,5,5,6,9]" {
		t.Fatalf("sort.Slice with script less returned %s", got)
	}
}

func TestCharClosureEscapesCreator(t *testing.T) {
	src := `package main
func mk() func() int {
	c := 0
	return func() int { c += 2; return c }
}
func F(x int) int {
	f := mk()
	g := mk()
	f(); f(); g()
	return f()*100 + g()
}`
	got, err := RunJSON(context.Background(), "ch3", "cl.go", src, "F", []byte(`0`))
	if err != nil {
		t.Fatal(err)
	}
	// f 调用 3 次得 6，g 调用 2 次得 4
	if string(got) != "604" {
		t.Fatalf("got %s, want 604", got)
	}
}

// 取消后复用同一脚本：同一源码命中编译缓存，被取消的一次不得污染后续调用。
func TestCharCancelThenReuse(t *testing.T) {
	src := `package main
func F(n int) int {
	if n < 0 {
		for { }
	}
	s := 0
	for i := 0; i < n; i++ { s += i }
	return s
}`
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if _, err := RunJSON(ctx, "ch4", "reuse.go", src, "F", []byte(`-1`)); err == nil {
		t.Fatal("expected cancel error")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("cancel took %v", time.Since(start))
	}
	for i := 0; i < 3; i++ {
		got, err := RunJSON(context.Background(), "ch4", "reuse.go", src, "F", []byte(`100`))
		if err != nil {
			t.Fatalf("run %d after cancel: %v", i, err)
		}
		if string(got) != "4950" {
			t.Fatalf("run %d after cancel: got %s, want 4950", i, got)
		}
	}
}

const recursionSrc = `package main
func down(n int) int {
	if n == 0 { return 0 }
	return down(n-1) + 1
}
func F(n int) int { return down(n) }
func Inf(n int) int { return Inf(n+1) + 1 }`

// 有界深度递归必须一直可用：任务 2.3 引入深度上限后，这个深度不得被误伤。
func TestCharBoundedDeepRecursion(t *testing.T) {
	const depth = 10000
	got, err := RunJSON(context.Background(), "ch5", "rec.go", recursionSrc, "F", []byte(strconv.Itoa(depth)))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strconv.Itoa(depth) {
		t.Fatalf("got %s, want %d", got, depth)
	}
}

// 子进程入口：由 TestCharRecursionDepthSurvey / TestCharInfiniteRecursionReturnsError 通过环境变量拉起。
func TestCharRecursionChild(t *testing.T) {
	mode := os.Getenv("GF_CHAR_CHILD")
	if mode == "" {
		t.Skip("仅作为子进程入口使用")
	}
	fn, arg := "F", mode
	if mode == "inf" {
		fn, arg = "Inf", "0"
	}
	got, err := RunJSON(context.Background(), "chc", "rec.go", recursionSrc, fn, []byte(arg))
	if err != nil {
		fmt.Printf("CHILD_RESULT err=%v\n", err)
		return
	}
	fmt.Printf("CHILD_RESULT ok=%s\n", got)
}

// runRecursionChild 在子进程里按给定模式跑递归，返回合并输出与退出码。
func runRecursionChild(t *testing.T, mode string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCharRecursionChild$", "-test.v")
	cmd.Env = append(os.Environ(), "GF_CHAR_CHILD="+mode)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("启动子进程失败: %v", err)
		}
	}
	return string(out), code
}

// TestCharRecursionDepthSurvey 实测不同递归深度下的现状（默认跳过；GF_CHAR=1 时运行并打印）。
func TestCharRecursionDepthSurvey(t *testing.T) {
	if os.Getenv("GF_CHAR") != "1" {
		t.Skip("设置 GF_CHAR=1 运行递归深度实测")
	}
	for _, mode := range []string{"10000", "100000", "500000", "1000000", "inf"} {
		start := time.Now()
		out, code := runRecursionChild(t, mode)
		line := "（无 CHILD_RESULT 行）"
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "CHILD_RESULT") {
				line = l
			}
			if strings.HasPrefix(l, "fatal error:") || strings.HasPrefix(l, "runtime: goroutine stack exceeds") {
				line += " | " + l
			}
		}
		if len(line) > 200 {
			line = line[:200]
		}
		t.Logf("depth=%-8s exit=%d elapsed=%-8v %s", mode, code, time.Since(start).Round(time.Millisecond), line)
	}
}

// TestCharInfiniteRecursionReturnsError 任务 2.3 之后启用：无限递归返回可恢复错误，进程存活，
// 随后同一进程内的正常调用结果正确。
func TestCharInfiniteRecursionReturnsError(t *testing.T) {
	if !recursionLimitImplemented {
		t.Skip("待任务 2.3 引入栈深度上限；当前无限递归会触发 Go 运行时 fatal（baseline.md §6）")
	}
	_, err := RunJSON(context.Background(), "chi", "rec.go", recursionSrc, "Inf", []byte(`0`))
	if err == nil {
		t.Fatal("无限递归应返回错误")
	}
	got, err := RunJSON(context.Background(), "chi", "rec.go", recursionSrc, "F", []byte(`100`))
	if err != nil || string(got) != "100" {
		t.Fatalf("栈深度超限后的正常调用: got=%s err=%v", got, err)
	}
}
