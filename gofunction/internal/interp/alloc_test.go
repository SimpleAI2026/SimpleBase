// 文件说明：alloc_test.go — 标量热路径分配数的回归测试
//
// 用法
//
//	TestScalarLoopAllocsIndependentOfN：纯标量循环的每次执行分配数与迭代次数无关
//	TestScalarRecursionAllocsBounded：纯标量递归（fib）的分配数有界
//
// 调用架构
//
//	[本文件] alloc_test.go → BuildProgram / Program.Run（同包）→ scalarops.go 寄存器快路径
//
// 主要符号
//
//	TestScalarLoopAllocsIndependentOfN / TestScalarRecursionAllocsBounded

package interp

import (
	"testing"
)

// 标量全部走寄存器：循环体内不装箱，分配只来自每次 Run 的固定开销
// （Context / 参数装箱 / 结果装箱等），与迭代次数无关。
// 上限 16 来自 spec「标量热路径零分配」场景；n 从 1e3 增到 1e5 分配数不得增长。
func TestScalarLoopAllocsIndependentOfN(t *testing.T) {
	if raceEnabled {
		t.Skip("竞态构建下分配计数不稳定")
	}
	p, err := BuildProgram("al", "al.go", arithSrc)
	if err != nil {
		t.Fatal(err)
	}
	measure := func(n int) float64 {
		return testing.AllocsPerRun(20, func() {
			if _, err := p.Run("al", "sumN", n); err != nil {
				t.Fatal(err)
			}
		})
	}
	small, large := measure(1000), measure(100000)
	t.Logf("allocs/run: n=1000 → %.0f, n=100000 → %.0f", small, large)
	if large > 16 {
		t.Fatalf("n=100000 每次执行分配 %.0f 次，超过 16", large)
	}
	if large > small {
		t.Fatalf("分配数随迭代次数增长：n=1000 → %.0f, n=100000 → %.0f", small, large)
	}
}

func TestScalarRecursionAllocsBounded(t *testing.T) {
	if raceEnabled {
		t.Skip("竞态构建下分配计数不稳定")
	}
	p, err := BuildProgram("al2", "al2.go", fibSrc)
	if err != nil {
		t.Fatal(err)
	}
	got := testing.AllocsPerRun(20, func() {
		if _, err := p.Run("al2", "fib", 18); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("fib(18) allocs/run: %.0f", got)
	if got > 16 {
		t.Fatalf("fib(18) 每次执行分配 %.0f 次，超过 16", got)
	}
}
