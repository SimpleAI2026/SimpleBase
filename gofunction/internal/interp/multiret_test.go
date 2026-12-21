// 文件说明：multiret_test.go — 多返回值调用（retDst 直写 + Extract 融合）的行为测试
//
// 用法
//
//	go test ./internal/interp -run 'TestMultiReturn' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 4.3（调用 ABI：多返回值）
//	         │ 调用点解析好各结果落点，被调函数的 Return 直接写进调用方寄存器 / 槽位
//	         ▼
//	[本文件] gofunction/internal/interp/multiret_test.go
//	         │ 依赖
//	         ▼
//	[同包] compilecall.go（tupleTargets / retTarget）、compilefast.go（compileReturn）、call.go（callStaticTuple 等）
//
// 主要符号
//
//	TestMultiReturnShapes / TestMultiReturnPanicAndRecover / TestMultiReturnPanicPosition / TestMultiReturnAllocsBounded

package interp

import (
	"strings"
	"testing"
)

func TestMultiReturnShapes(t *testing.T) {
	d := newDiffRunner(t)
	cases := []struct {
		name string
		src  string
		want any
		args []any
	}{
		{"int-int", `package main
func divmod(a, b int) (int, int) { return a / b, a % b }
func f(a, b int) int {
	q, r := divmod(a, b)
	return q*100 + r
}`, 3*100 + 2, []any{17, 5}},
		{"float-string-mixed", `package main
func mk(x float64) (float64, string, bool) { return x * 2, "v", x > 1 }
func f() string {
	a, s, ok := mk(1.5)
	if ok {
		return s + string(rune('0'+int(a)))
	}
	return "no"
}`, "v3", nil},
		{"unused-results", `package main
func two() (int, int) { return 1, 2 }
func f() int {
	a, _ := two()
	_, b := two()
	return a*10 + b
}`, 12, nil},
		{"named-results-recover", `package main
func g(n int) (r int, ok bool) {
	defer func() {
		if e := recover(); e != nil {
			r, ok = -1, false
		}
	}()
	arr := []int{1, 2, 3}
	return arr[n], true
}
func f() int {
	a, ok1 := g(1)
	b, ok2 := g(9)
	s := a*10 + b
	if ok1 {
		s += 100
	}
	if !ok2 {
		s += 1000
	}
	return s
}`, 1000 + 100 + 20 - 1, nil},
		{"closure-multi", `package main
func f() int {
	pair := func(a int) (int, float64) { return a + 1, float64(a) / 2 }
	x, y := pair(5)
	return x*10 + int(y*2)
}`, 60 + 5, nil},
		{"recursive-pair", `package main
func fibp(n int) (int, int) {
	if n == 0 {
		return 0, 1
	}
	a, b := fibp(n - 1)
	return b, a + b
}
func f() int {
	a, _ := fibp(20)
	return a
}`, 6765, nil},
		{"host-multi", `package main
import "strconv"
func f() int {
	n, err := strconv.Atoi("42")
	if err != nil {
		return -1
	}
	m, err2 := strconv.Atoi("x")
	if err2 == nil {
		return -2
	}
	return n + m
}`, 42, nil},
		{"call-in-args", `package main
func two() (int, int) { return 3, 4 }
func add(a, b int) int { return a + b }
func f() int { return add(two()) }`, 7, nil},
		{"method-multi", `package main
type P struct{ X, Y int }
func (p *P) Swap() (int, int) { return p.Y, p.X }
func f() int {
	p := &P{1, 2}
	a, b := p.Swap()
	return a*10 + b
}`, 21, nil},
		{"error-result", `package main
import "errors"
func try(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("neg")
	}
	return n * 2, nil
}
func f() int {
	a, e1 := try(4)
	_, e2 := try(-1)
	s := a
	if e1 == nil {
		s += 100
	}
	if e2 != nil {
		s += 1000
	}
	return s
}`, 8 + 100 + 1000, nil},
	}
	for _, c := range cases {
		d.check(c.src, "f", c.name, "", c.want, c.args...)
	}
}

// 多返回值被调函数 panic 且未恢复：错误位置仍指向被调函数内出错的那一行。
func TestMultiReturnPanicPosition(t *testing.T) {
	src := "package main\nfunc g(a, b int) (int, int) {\n\treturn a / b, 1\n}\nfunc f(a, b int) int {\n\tx, y := g(a, b)\n\treturn x + y\n}\n"
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Run(benchSeqID, "f", 9, 3); err != nil || got != 4 {
		t.Fatalf("got=%v err=%v", got, err)
	}
	_, err = p.Run(benchSeqID, "f", 1, 0)
	if err == nil || !strings.Contains(err.Error(), "main.go:3:") {
		t.Fatalf("期望错误位置 main.go:3，得到 %v", err)
	}
}

// 多返回值调用在循环里：每次迭代分配数不随 n 增长（结果不再经元组 / 装箱）。
func TestMultiReturnAllocsBounded(t *testing.T) {
	if raceEnabled {
		t.Skip("-race 会改变分配数")
	}
	src := `package main
func dm(a, b int) (int, int) { return a / b, a % b }
func f(n int) int {
	s := 0
	for i := 1; i <= n; i++ {
		q, r := dm(i*7, 3)
		s += q + r
	}
	return s
}`
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		t.Fatal(err)
	}
	run := func(n int) float64 {
		return testing.AllocsPerRun(20, func() {
			if _, err := p.Run(benchSeqID, "f", n); err != nil {
				t.Fatal(err)
			}
		})
	}
	a1, a2 := run(100), run(10000)
	if a2 > a1+2 {
		t.Fatalf("分配数随迭代次数增长: n=100 → %v, n=10000 → %v", a1, a2)
	}
}
