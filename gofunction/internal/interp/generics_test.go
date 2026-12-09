// 文件说明：generics_test.go — gofunction/internal/interp 泛型支持的回归测试
//
// 用法
//
//	go test ./gofunction/internal/interp -run TestGenerics
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/generics_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] program.go, type.go, call.go
//
// 主要符号
//
//	TestGenerics(t *testing.T)

package interp

import (
	"reflect"
	"testing"
)

// genericsCases 覆盖 design §0.1 实测矩阵：每条给出脚本与期望结果。
// 修复前（未开 InstantiateGenerics）带 constraint / two-instances /
// iface-constraint 的用例会失败或 panic。
func genericsCases() []struct {
	name string
	src  string
	fn   string
	want interface{}
} {
	return []struct {
		name string
		src  string
		fn   string
		want interface{}
	}{
		{
			name: "explicit instantiation",
			src: `package main

func Map[T any, R any](xs []T, f func(T) R) []R {
	out := make([]R, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func Run() interface{} {
	return Map[int, string]([]int{1, 2}, func(v int) string { return "x" })
}
`,
			fn:   "Run",
			want: []string{"x", "x"},
		},
		{
			name: "generic struct fields",
			src: `package main

type Pair[K any, V any] struct {
	Key K
	Val V
}

func Run() interface{} {
	p := Pair[string, int]{Key: "a", Val: 1}
	return p.Key
}
`,
			fn:   "Run",
			want: "a",
		},
		{
			name: "approximate constraint",
			src: `package main

type Number interface{ ~int | ~float64 }

func Sum[T Number](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	return s
}

func Run() interface{} { return Sum([]int{1, 2, 3}) }
`,
			fn:   "Run",
			want: 6,
		},
		{
			name: "interface constraint method",
			src: `package main

type Stringer interface{ String() string }

type Named struct{ N string }

func (n Named) String() string { return n.N }

func Show[T Stringer](v T) string { return v.String() }

func Run() interface{} { return Show(Named{N: "ok"}) }
`,
			fn:   "Run",
			want: "ok",
		},
		{
			name: "two instances of one generic",
			src: `package main

type Box[T any] struct{ V T }

func Get[T any](b Box[T]) T { return b.V }

func Run() interface{} {
	a := Get(Box[int]{V: 1})
	b := Get(Box[string]{V: "s"})
	return a + len(b)
}
`,
			fn:   "Run",
			want: 2,
		},
		{
			name: "map value type",
			src: `package main

func Group[K comparable, V any](xs []V, key func(V) K) map[K][]V {
	m := make(map[K][]V)
	for _, v := range xs {
		k := key(v)
		m[k] = append(m[k], v)
	}
	return m
}

func Run() interface{} {
	m := Group([]int{1, 2, 3, 4}, func(v int) bool { return v%2 == 0 })
	return len(m[true]) + len(m[false])
}
`,
			fn:   "Run",
			want: 4,
		},
		{
			name: "recursive generic",
			src: `package main

func Reduce[T any](xs []T, init T, f func(T, T) T) T {
	if len(xs) == 0 {
		return init
	}
	return Reduce(xs[1:], f(init, xs[0]), f)
}

func Run() interface{} {
	return Reduce([]int{1, 2, 3}, 0, func(a, b int) int { return a + b })
}
`,
			fn:   "Run",
			want: 6,
		},
		{
			name: "generic alias",
			src: `package main

type List[T any] = []T

func Len[T any](l List[T]) int { return len(l) }

func Run() interface{} { return Len([]string{"a", "b"}) }
`,
			fn:   "Run",
			want: 2,
		},
		{
			name: "generic method on unexported field struct",
			src: `package main

type Stack[T any] struct{ items []T }

func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }
func (s *Stack[T]) Pop() T {
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v
}

func Run() interface{} {
	s := &Stack[int]{}
	s.Push(1)
	s.Push(2)
	return s.Pop()
}
`,
			fn:   "Run",
			want: 2,
		},
		{
			name: "non generic pointer method on unexported field struct",
			src: `package main

type stack struct{ items []int }

func (s *stack) Push(v int) { s.items = append(s.items, v) }
func (s *stack) Pop() int {
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v
}

func Run() interface{} {
	s := &stack{}
	s.Push(1)
	s.Push(2)
	return s.Pop()
}
`,
			fn:   "Run",
			want: 2,
		},
		{
			name: "unexported field with json tag",
			src: `package main

import "encoding/json"

type resp struct {
	total int ` + "`" + `json:"total"` + "`" + `
}

func Run() interface{} {
	b, err := json.Marshal(resp{total: 7})
	if err != nil {
		return err.Error()
	}
	return string(b)
}
`,
			fn:   "Run",
			want: `{"total":7}`,
		},
		{
			name: "type assertion on instantiated struct",
			src: `package main

type Pair[K any, V any] struct {
	Key K
	Val V
}

func Run() interface{} {
	var i interface{} = Pair[string, int]{Key: "k", Val: 3}
	p, ok := i.(Pair[string, int])
	if !ok {
		return "assert failed"
	}
	if _, wrong := i.(Pair[int, int]); wrong {
		return "unexpected assertion"
	}
	return p.Val
}
`,
			fn:   "Run",
			want: 3,
		},
	}
}

func TestGenerics(t *testing.T) {
	for _, tc := range genericsCases() {
		t.Run(tc.name, func(t *testing.T) {
			program, err := BuildProgram("generics", "main", tc.src)
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			got, err := program.Run("generics", tc.fn)
			if err != nil {
				t.Fatalf("run %s: %v", tc.fn, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s = %#v, want %#v", tc.fn, got, tc.want)
			}
		})
	}
}

// TestValidateHTTPFuncsRejectsUninstantiatedGeneric 锁定：导出函数的入参/返回值
// 是未实例化的泛型命名类型时，保存校验必须失败，而不是留到运行期。
func TestValidateHTTPFuncsRejectsUninstantiatedGeneric(t *testing.T) {
	src := `package main

type Box[T any] struct{ V T }

func Handler(req Box) interface{} { return req.V }
`
	_, err := ValidateHTTPFuncs(src)
	if err == nil {
		t.Fatal("expected validation error for uninstantiated generic parameter")
	}
}

// TestValidateHTTPFuncsAcceptsInstantiatedGeneric 锁定：实例化后的具体类型可用。
func TestValidateHTTPFuncsAcceptsInstantiatedGeneric(t *testing.T) {
	src := `package main

type Box[T any] struct{ V T }

func Handler(req Box[int]) interface{} { return req.V }
`
	if _, err := ValidateHTTPFuncs(src); err != nil {
		t.Fatalf("instantiated generic should validate: %v", err)
	}
}
