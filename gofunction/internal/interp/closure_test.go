// 文件说明：closure_test.go — 脚本闭包值（scriptClosure）的行为测试
//
// 用法
//
//	go test ./internal/interp -run 'TestClosure' -v
//	go test -race ./internal/interp -run 'TestClosure'
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 4.3（闭包直调 + reflect 包装懒创建）
//	         │ 同一闭包值既要能被脚本内直调，也要能交给宿主函数 / 接口 / 容器 / 协程使用
//	         ▼
//	[本文件] gofunction/internal/interp/closure_test.go
//	         │ 依赖
//	         ▼
//	[同包] closure.go（scriptClosure）、compilecall.go（动态调用点）、program.go（BuildProgram / Run）
//
// 主要符号
//
//	TestClosureCrossesHostBoundary / TestClosureInContainersAndInterfaces
//	TestClosureNilCallIsError / TestClosureConcurrentUse / TestClosureDeepRecursionIsError

package interp

import (
	"strings"
	"sync"
	"testing"
)

func closureRun(t *testing.T, src, fn string, args ...any) (any, error) {
	t.Helper()
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatalf("编译失败: %v", err)
	}
	return p.Run(benchSeqID, fn, args...)
}

// 闭包交给宿主函数（需要 reflect 包装）后仍能正确回调脚本并读写捕获变量。
func TestClosureCrossesHostBoundary(t *testing.T) {
	src := `package main
import "sort"
func f() int {
	calls := 0
	xs := []int{3, 1, 2, 9, 7, 5}
	sort.Slice(xs, func(i, j int) bool { calls++; return xs[i] > xs[j] })
	if calls < 5 {
		return -1
	}
	return xs[0]*10 + xs[5]
}`
	got, err := closureRun(t, src, "f")
	if err != nil {
		t.Fatal(err)
	}
	if got != 91 {
		t.Fatalf("得到 %v", got)
	}
}

// 闭包存进 map / 切片 / 接口再取出调用，以及与 nil 比较。
func TestClosureInContainersAndInterfaces(t *testing.T) {
	src := `package main
func f() int {
	ops := map[string]func(int, int) int{
		"add": func(a, b int) int { return a + b },
		"mul": func(a, b int) int { return a * b },
	}
	list := []func(int) int{func(x int) int { return x + 1 }, func(x int) int { return x * 10 }}
	var any1 interface{} = ops["mul"]
	fn, ok := any1.(func(int, int) int)
	if !ok || fn == nil {
		return -1
	}
	var none func()
	if none != nil {
		return -2
	}
	return ops["add"](1, 2) + list[0](list[1](3)) + fn(4, 5)
}`
	got, err := closureRun(t, src, "f")
	if err != nil {
		t.Fatal(err)
	}
	// 3 + (3*10)+1 + 20 = 54
	if got != 54 {
		t.Fatalf("得到 %v", got)
	}
}

// 调用 nil 函数值必须是可恢复的错误，而不是进程崩溃。
func TestClosureNilCallIsError(t *testing.T) {
	src := `package main
func f() int {
	var g func() int
	return g()
}`
	_, err := closureRun(t, src, "f")
	if err == nil {
		t.Fatal("调用 nil 函数应返回错误")
	}
}

// 同一份编译产物里的闭包被多个 Run 并发使用：reflect 包装只创建一次，且无数据竞争（配合 -race）。
func TestClosureConcurrentUse(t *testing.T) {
	src := `package main
import "sort"
func f(n int) int {
	base := n
	add := func(x int) int { return x + base }
	xs := []int{5, 4, 3, 2, 1}
	sort.Slice(xs, func(i, j int) bool { return add(xs[i]) < add(xs[j]) })
	return add(xs[0]) * 100
}`
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				got, err := p.Run(benchSeqID, "f", g)
				if err != nil || got != (1+g)*100 {
					t.Errorf("g=%d: got=%v err=%v", g, got, err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

// 闭包自递归失控：与普通递归一样返回深度超限错误，不崩溃进程。
func TestClosureDeepRecursionIsError(t *testing.T) {
	src := `package main
func f() int {
	var g func(int) int
	g = func(n int) int { return g(n+1) + 1 }
	return g(0)
}`
	_, err := closureRun(t, src, "f")
	if err == nil || !strings.Contains(err.Error(), "depth") && !strings.Contains(err.Error(), "深度") && !strings.Contains(err.Error(), "stack") {
		t.Fatalf("期望深度超限错误，得到 %v", err)
	}
}
