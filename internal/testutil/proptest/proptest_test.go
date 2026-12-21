// 文件说明：proptest_test.go — 属性测试框架的种子、生成器、收缩器与模型驱动自测
//
// 用法：go test ./internal/testutil/proptest
//
// 调用架构：本文件 → 同包 proptest.go；仅标准库。
package proptest

import (
	"errors"
	"reflect"
	"testing"
)

func TestRandSeedStable(t *testing.T) {
	a := NewRand(123456)
	b := NewRand(123456)
	left := make([]uint64, 32)
	right := make([]uint64, 32)
	for i := range left {
		left[i] = a.Uint64()
		right[i] = b.Uint64()
	}
	if !reflect.DeepEqual(left, right) {
		t.Fatal("相同种子产生不同序列")
	}
	if NewRand(1).Uint64() == NewRand(2).Uint64() {
		t.Fatal("不同种子产生相同首值")
	}

	r := NewRand(7)
	for i := 0; i < 1000; i++ {
		n := IntRange(-10, 10)(r)
		if n < -10 || n > 10 {
			t.Fatalf("IntRange 越界: %d", n)
		}
	}
	if got := OneOf(IntRange(1, 1), IntRange(2, 2))(r); got != 1 && got != 2 {
		t.Fatalf("OneOf = %d", got)
	}
	if got := Slice(IntRange(0, 1), 8)(r); len(got) > 8 {
		t.Fatalf("Slice 长度 = %d", len(got))
	}
	if got := Map(IntRange(2, 2), func(n int) string { return "x" })(r); got != "x" {
		t.Fatalf("Map = %q", got)
	}
}

func TestCheckSeedStable(t *testing.T) {
	capture := func() []int {
		var values []int
		if failure := runCheck(t, 77, 20, func(_ *testing.T, r *Rand) bool {
			values = append(values, IntRange(0, 1000)(r))
			return true
		}); failure != nil {
			t.Fatalf("纯生成用例不应失败: %+v", failure)
		}
		return values
	}
	if left, right := capture(), capture(); !reflect.DeepEqual(left, right) {
		t.Fatalf("相同输入序列不稳定: %v / %v", left, right)
	}

	t.Setenv("PROPTEST_SEED", "998877")
	if got := resolveSeed(t, 1); got != 998877 {
		t.Fatalf("PROPTEST_SEED 未优先: %d", got)
	}
}

func TestIntegerShrinkMinimal(t *testing.T) {
	failure := runCheckWithShrink(t, 42, 1, IntShrink{Lo: 100, Hi: 100}, func(_ *testing.T, r *Rand) bool {
		return r.Value().(int) < 5
	})
	if failure == nil {
		t.Fatal("预期属性失败")
	}
	if got := failure.value.(int); got != 5 {
		t.Fatalf("最小反例 = %d，want 5", got)
	}
}

func TestSequenceAndSliceShrink(t *testing.T) {
	sequence := SequenceShrink[int]{Elem: IntRange(0, 3), MaxLen: 4}
	value := minimize(t, 9, sequence, []int{0, 1, 2, 0}, func(_ *testing.T, r *Rand) bool {
		values := r.Value().([]int)
		for i := 1; i < len(values); i++ {
			if values[i-1] == 1 && values[i] == 2 {
				return false
			}
		}
		return true
	})
	if !reflect.DeepEqual(value, []int{1, 2}) {
		t.Fatalf("序列最小反例 = %#v，want [1 2]", value)
	}

	slice := SliceShrink[int]{Elem: IntRange(0, 2), MaxLen: 4}
	candidates := slice.Shrink([]int{1, 1, 2, 2})
	if len(candidates) == 0 || !reflect.DeepEqual(candidates[0], []int{1, 2}) {
		t.Fatalf("切片候选未先去重: %#v", candidates)
	}
}

func TestRunModel(t *testing.T) {
	executions := 0
	RunModel(t, Model[int, int]{
		Init: 0,
		Ops:  IntRange(0, 3),
		Step: func(state, command int) (int, error) {
			executions++
			if command < 0 {
				return state, errors.New("negative command")
			}
			return state + command, nil
		},
		Invariants: []func(int) error{func(state int) error {
			if state < 0 {
				return errors.New("negative state")
			}
			return nil
		}},
	}, 12)
	if executions != DefaultCases*12 {
		t.Fatalf("模型步骤 = %d，want %d", executions, DefaultCases*12)
	}
}

func TestProptestFast(t *testing.T) {
	Check(t, 1, 10, func(_ *testing.T, r *Rand) bool {
		value := IntRange(-8, 8)(r)
		return value >= -8 && value <= 8
	})
}
