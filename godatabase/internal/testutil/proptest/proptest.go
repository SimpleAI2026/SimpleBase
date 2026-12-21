// 文件说明：proptest.go — 零依赖、确定性、可收缩的属性测试框架
//
// 用法
//
//	Check(t, seed, cases, prop)；CheckWithShrink 额外输出最小反例；RunModel 驱动状态序列。
//
// 调用架构：各包测试 → 本包 → 仅 Go 标准库。
//
// 主要符号：Rand、Gen、Check、CheckWithShrink、IntShrink、SequenceShrink、SliceShrink、Model、RunModel。
package proptest

import (
	"fmt"
	"hash/fnv"
	"os"
	"reflect"
	"strconv"
	"testing"
)

type Rand struct {
	state uint64
	value any
}

func NewRand(seed uint64) *Rand { return &Rand{state: seed} }

func (r *Rand) Uint64() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *Rand) Intn(n int) int {
	if n <= 0 {
		panic("proptest: Intn bound must be positive")
	}
	return int(r.Uint64() % uint64(n))
}

func (r *Rand) Value() any { return r.value }

type Gen[T any] func(*Rand) T

func IntRange(lo, hi int) Gen[int] {
	if hi < lo {
		panic("proptest: empty integer range")
	}
	return func(r *Rand) int {
		span := uint64(hi) - uint64(lo) + 1
		if span == 0 {
			return int(r.Uint64())
		}
		return int(uint64(lo) + r.Uint64()%span)
	}
}

func OneOf[T any](gens ...Gen[T]) Gen[T] {
	if len(gens) == 0 {
		panic("proptest: OneOf requires a generator")
	}
	return func(r *Rand) T { return gens[r.Intn(len(gens))](r) }
}

func Slice[T any](elem Gen[T], maxLen int) Gen[[]T] {
	if maxLen < 0 {
		panic("proptest: negative slice length")
	}
	return func(r *Rand) []T {
		out := make([]T, IntRange(0, maxLen)(r))
		for i := range out {
			out[i] = elem(r)
		}
		return out
	}
}

func Map[A, B any](g Gen[A], f func(A) B) Gen[B] {
	return func(r *Rand) B { return f(g(r)) }
}

type Prop func(t *testing.T, r *Rand) bool

type checkFailure struct {
	seed  uint64
	caseN int
	value any
}

func resolveSeed(t *testing.T, seed uint64) uint64 {
	t.Helper()
	if text, ok := os.LookupEnv("PROPTEST_SEED"); ok {
		value, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			t.Fatalf("PROPTEST_SEED=%q 不是 uint64: %v", text, err)
		}
		return value
	}
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s/proptest-v1/%d", t.Name(), seed)
	return h.Sum64()
}

func runCheck(t *testing.T, seed uint64, cases int, p Prop) *checkFailure {
	t.Helper()
	seed = resolveSeed(t, seed)
	if cases <= 0 {
		cases = DefaultCases
	}
	for i := 0; i < cases; i++ {
		caseSeed := seed + uint64(i)*0x9e3779b97f4a7c15
		if !p(t, NewRand(caseSeed)) {
			return &checkFailure{seed: seed, caseN: i}
		}
	}
	return nil
}

func Check(t *testing.T, seed uint64, cases int, p Prop) {
	t.Helper()
	if failure := runCheck(t, seed, cases, p); failure != nil {
		t.Fatalf("属性失败：case=%d PROPTEST_SEED=%d（PROPTEST_SEED=%d go test -run %s 可复现）",
			failure.caseN, failure.seed, failure.seed, t.Name())
	}
}

type Shrinker interface {
	Generate(*Rand) any
	Shrink(any) []any
}

func CheckWithShrink(t *testing.T, seed uint64, cases int, s Shrinker, p Prop) {
	t.Helper()
	if failure := runCheckWithShrink(t, seed, cases, s, p); failure != nil {
		t.Fatalf("属性失败：case=%d 最小反例=%#v PROPTEST_SEED=%d（PROPTEST_SEED=%d go test -run %s 可复现）",
			failure.caseN, failure.value, failure.seed, failure.seed, t.Name())
	}
}

func runCheckWithShrink(t *testing.T, seed uint64, cases int, s Shrinker, p Prop) *checkFailure {
	t.Helper()
	seed = resolveSeed(t, seed)
	if cases <= 0 {
		cases = DefaultCases
	}
	for i := 0; i < cases; i++ {
		caseSeed := seed + uint64(i)*0x9e3779b97f4a7c15
		r := NewRand(caseSeed)
		r.value = s.Generate(r)
		if !p(t, r) {
			value := minimize(t, caseSeed, s, r.value, p)
			return &checkFailure{seed: seed, caseN: i, value: value}
		}
	}
	return nil
}

func minimize(t *testing.T, seed uint64, s Shrinker, value any, p Prop) any {
	t.Helper()
	var history []any
	for {
		history = append(history, value)
		accepted := false
		for _, candidate := range s.Shrink(value) {
			seen := false
			for _, previous := range history {
				if reflect.DeepEqual(previous, candidate) {
					seen = true
					break
				}
			}
			if seen {
				continue
			}
			r := NewRand(seed)
			r.value = candidate
			if !p(t, r) {
				value = candidate
				accepted = true
				break
			}
		}
		if !accepted {
			return value
		}
	}
}

type IntShrink struct {
	Lo int
	Hi int
}

func (s IntShrink) Generate(r *Rand) any { return IntRange(s.Lo, s.Hi)(r) }

func (s IntShrink) Shrink(value any) []any {
	n := value.(int)
	if n == 0 {
		return nil
	}
	negative := n < 0
	magnitude := uint64(n)
	if negative {
		magnitude = uint64(-(n + 1)) + 1
	}
	fromMagnitude := func(m uint64) int {
		if m == 0 {
			return 0
		}
		if negative {
			return -int(m-1) - 1
		}
		return int(m)
	}
	candidates := []any{0}
	if half := magnitude / 2; half > 0 {
		candidates = append(candidates, fromMagnitude(half))
	}
	if previous := magnitude - 1; previous > 0 {
		candidate := fromMagnitude(previous)
		if !reflect.DeepEqual(candidate, candidates[len(candidates)-1]) {
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

type SequenceShrink[T any] struct {
	Elem   Gen[T]
	MaxLen int
}

func (s SequenceShrink[T]) Generate(r *Rand) any { return Slice(s.Elem, s.MaxLen)(r) }

func (s SequenceShrink[T]) Shrink(value any) []any {
	return sequenceCandidates(value.([]T))
}

func sequenceCandidates[T any](values []T) []any {
	if len(values) == 0 {
		return nil
	}
	candidates := []any{[]T{}}
	for width := len(values) / 2; width > 0; width /= 2 {
		for start := 0; start+width <= len(values); start++ {
			candidate := make([]T, 0, len(values)-width)
			candidate = append(candidate, values[:start]...)
			candidate = append(candidate, values[start+width:]...)
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

type SliceShrink[T any] struct {
	Elem   Gen[T]
	MaxLen int
}

func (s SliceShrink[T]) Generate(r *Rand) any { return Slice(s.Elem, s.MaxLen)(r) }

func (s SliceShrink[T]) Shrink(value any) []any {
	values := value.([]T)
	unique := make([]T, 0, len(values))
	for _, item := range values {
		seen := false
		for _, previous := range unique {
			if reflect.DeepEqual(previous, item) {
				seen = true
				break
			}
		}
		if !seen {
			unique = append(unique, item)
		}
	}
	candidates := sequenceCandidates(values)
	if len(unique) < len(values) {
		candidates = append([]any{unique}, candidates...)
	}
	return candidates
}

type Model[S, C any] struct {
	Init       S
	Step       func(S, C) (S, error)
	Ops        Gen[C]
	Invariants []func(S) error
}

func RunModel[S, C any](t *testing.T, m Model[S, C], steps int) {
	t.Helper()
	Check(t, 0, DefaultCases, func(t *testing.T, r *Rand) bool {
		state := m.Init
		for i := 0; i < steps; i++ {
			command := m.Ops(r)
			next, err := m.Step(state, command)
			if err != nil {
				t.Logf("步骤 %d 命令 %#v: %v", i, command, err)
				return false
			}
			for _, invariant := range m.Invariants {
				if err := invariant(next); err != nil {
					t.Logf("步骤 %d 命令 %#v 后不变量失败: %v", i, command, err)
					return false
				}
			}
			state = next
		}
		return true
	})
}
