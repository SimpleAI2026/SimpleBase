// 文件说明：generics.go — gofunction/testdata 中泛型相关的双执行对照用例
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestAll'
//
// 调用架构
//
//	[上游] 仅测试引用：gofunction/internal/interp
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/testdata/generics.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] main.go, basic.go 等
//
// 主要符号
//
//	type Number interface{…}
//	type Stringer interface{…}
//	type Pair[K any, V any] struct{…}
//	type Box[T any] struct{…}
//	type List[T any]
//	func gMap[T any, R any](xs []T, f func(T) R) []R
//	func gSum[T Number](xs []T) T
//	func gShow[T Stringer](v T) string
//	func gGet[T any](b Box[T]) T
//	func gLen[T any](l List[T]) int
//	func (__testSet) GenericMap() interface{}
//	func (__testSet) GenericStruct() interface{}
//	... 另有 7 个 __testSet 方法

package testdata

import "fmt"

// Number 近似类型约束：覆盖 ~int / ~float64。
type Number interface{ ~int | ~float64 }

// Stringer 接口约束：覆盖约束方法调用。
type Stringer interface{ String() string }

// Pair 泛型结构体：两个字段使用不同类型参数。
type Pair[K any, V any] struct {
	Key K
	Val V
}

// Box 单类型参数结构体：用于两次实例化的对照。
type Box[T any] struct{ V T }

// List 泛型别名。
type List[T any] = []T

// Map 通用映射。
func gMap[T any, R any](xs []T, f func(T) R) []R {
	out := make([]R, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// Sum 对数值切片求和。
func gSum[T Number](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	return s
}

// Show 调用约束接口的方法。
func gShow[T Stringer](v T) string { return v.String() }

// Get 取出 Box 的值。
func gGet[T any](b Box[T]) T { return b.V }

// Len 返回别名切片长度。
func gLen[T any](l List[T]) int { return len(l) }

func gGroup[K comparable, V any](xs []V, key func(V) K) map[K][]V {
	m := make(map[K][]V)
	for _, v := range xs {
		k := key(v)
		m[k] = append(m[k], v)
	}
	return m
}

// Reduce 递归归约。
func gReduce[T any](xs []T, init T, f func(T, T) T) T {
	if len(xs) == 0 {
		return init
	}
	return gReduce(xs[1:], f(init, xs[0]), f)
}

type namedValue struct{ N string }

func (n namedValue) String() string { return n.N }

func (__testSet) GenericMap() interface{} {
	return gMap([]int{1, 2, 3}, func(v int) string { return fmt.Sprint(v * 2) })
}

func (__testSet) GenericStruct() interface{} {
	p := Pair[string, int]{Key: "a", Val: 7}
	return fmt.Sprint(p.Key, p.Val)
}

func (__testSet) GenericConstraintSum() interface{} {
	return fmt.Sprint(gSum([]int{1, 2, 3}), gSum([]float64{1.5, 2.5}))
}

func (__testSet) GenericInterfaceConstraint() interface{} {
	return gShow(namedValue{N: "ok"})
}

func (__testSet) GenericTwoInstances() interface{} {
	a := gGet(Box[int]{V: 1})
	b := gGet(Box[string]{V: "s"})
	return fmt.Sprint(a, len(b))
}

func (__testSet) GenericAlias() interface{} {
	return gLen([]string{"a", "b"})
}

func (__testSet) GenericMapValues() interface{} {
	m := gGroup([]int{1, 2, 3, 4}, func(v int) bool { return v%2 == 0 })
	return len(m[true]) + len(m[false])
}

func (__testSet) GenericRecursive() interface{} {
	return gReduce([]int{1, 2, 3, 4}, 0, func(a, b int) int { return a + b })
}

func (__testSet) GenericMethod() interface{} {
	s := &stack[int]{}
	s.push(1)
	s.push(2)
	s.push(3)
	return s.pop()
}

// stack 含未导出字段的泛型结构体：验证字段按索引访问不受反射导出限制。
type stack[T any] struct{ items []T }

func (s *stack[T]) push(v T) { s.items = append(s.items, v) }

func (s *stack[T]) pop() T {
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v
}
