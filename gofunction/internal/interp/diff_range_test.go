// 文件说明：diff_range_test.go — string / map range 融合的「原生 Go ↔ 解释器」差分对照（任务 5.1/5.3）
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffRange' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 5.1 / 5.3 的验证用例
//	         │ 每个用例 = 一段脚本 + 原生孪生结果；复用 progCase / runProgCase
//	         ▼
//	[本文件] gofunction/internal/interp/diff_range_test.go
//	         │ 依赖
//	         ▼
//	[同包] diff_programs_test.go（progCase、runProgCase）、compilerange.go（被测融合路径）
//
// 覆盖：多字节字符的字节偏移 key（修正了原先的 rune 序号）、非法 UTF-8、空串、
// 只取 key / 只取 value / 都不取、break / continue、嵌套 range、map 聚合（与迭代顺序无关）、
// 迭代期间删除未到达的键（Go：不再产出）、命名 map / 命名元素类型、字符串值的 map。
//
// 主要符号
//
//	diffRangeCases()
//	TestDiffRange(t *testing.T)

package interp

import "testing"

func diffRangeCases() []progCase {
	strSig := func(s string) int {
		t := 0
		for i, r := range s {
			t = t*131 + i*7 + int(r)
		}
		return t
	}
	keysOnly := func(s string) int {
		t := 0
		for i := range s {
			t = t*10 + i
		}
		return t
	}
	runeCount := func(s string) int {
		n := 0
		for range s {
			n++
		}
		return n
	}
	count := func(s string) int {
		n := 0
		for i, r := range s {
			n += i + int(r)/100
		}
		return n
	}
	const strSrc = `package main
func f(s string) int {
	t := 0
	for i, r := range s { t = t*131 + i*7 + int(r) }
	return t
}`
	return []progCase{
		{name: "range-string-ascii", fn: "f", args: []any{"hello"}, want: strSig("hello"), src: strSrc},
		{name: "range-string-multibyte-offsets", fn: "f", args: []any{"héllo, 世界"}, want: strSig("héllo, 世界"), src: strSrc},
		{name: "range-string-invalid-utf8", fn: "f", args: []any{"a\xffb\xc3"}, want: strSig("a\xffb\xc3"), src: strSrc},
		{name: "range-string-empty", fn: "f", args: []any{""}, want: strSig(""), src: strSrc},
		{name: "range-string-keys-only", fn: "f", args: []any{"aé世b"}, want: keysOnly("aé世b"),
			src: `package main
func f(s string) int {
	t := 0
	for i := range s { t = t*10 + i }
	return t
}`},
		{name: "range-string-no-vars", fn: "f", args: []any{"aé世b"}, want: runeCount("aé世b"),
			src: `package main
func f(s string) int {
	n := 0
	for range s { n++ }
	return n
}`},
		{name: "range-string-break-continue", fn: "f", args: []any{"ab,cd,,ef"}, want: 4,
			src: `package main
func f(s string) int {
	n := 0
	for _, r := range s {
		if r == ',' { continue }
		if r == 'e' { break }
		n++
	}
	return n
}`},
		{name: "range-string-nested", fn: "f", args: []any{"abc"}, want: 9,
			src: `package main
func f(s string) int {
	n := 0
	for range s { for range s { n++ } }
	return n
}`},
		{name: "range-string-build-result", fn: "f", args: []any{"héy"}, want: "0h|1é|3y|",
			src: `package main
func f(s string) string {
	out := ""
	for i, r := range s { out += string(rune('0'+i)) + string(r) + "|" }
	return out
}`},
		{name: "range-string-const", fn: "f", args: []any{0}, want: strSig("a世"),
			src: `package main
func f(_ int) int {
	t := 0
	for i, r := range "a世" { t = t*131 + i*7 + int(r) }
	return t
}`},
		{name: "range-string-named-type", fn: "f", args: []any{0}, want: strSig("é世"),
			src: `package main
type S string
func f(_ int) int {
	var s S = "é世"
	t := 0
	for i, r := range s { t = t*131 + i*7 + int(r) }
	return t
}`},
		{name: "range-string-in-func-called-twice", fn: "f", args: []any{0}, want: count("a世") + count("é世"),
			src: `package main
func count(s string) int {
	n := 0
	for i, r := range s { n += i + int(r)/100 }
	return n
}
func f(_ int) int { return count("a世") + count("é世") }`},

		// ---- map ----
		{name: "range-map-sum", fn: "f", args: []any{20}, want: sumMapKV(20),
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i * 3 }
	t := 0
	for k, v := range m { t += k + v }
	return t
}`},
		{name: "range-map-keys-only", fn: "f", args: []any{20}, want: 190,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i }
	t := 0
	for k := range m { t += k }
	return t
}`},
		{name: "range-map-values-only", fn: "f", args: []any{20}, want: 570,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i * 3 }
	t := 0
	for _, v := range m { t += v }
	return t
}`},
		{name: "range-map-no-vars", fn: "f", args: []any{7}, want: 7,
			src: `package main
func f(n int) int {
	m := map[int]bool{}
	for i := 0; i < n; i++ { m[i] = true }
	c := 0
	for range m { c++ }
	return c
}`},
		{name: "range-map-string-keys", fn: "f", args: []any{0}, want: 6 + 6,
			src: `package main
func f(_ int) int {
	m := map[string]int{"a": 1, "bb": 2, "ccc": 3}
	vals, lens := 0, 0
	for k, v := range m { vals += v; lens += len(k) }
	return vals + lens
}`},
		{name: "range-map-empty-and-nil", fn: "f", args: []any{0}, want: 0,
			src: `package main
func f(_ int) int {
	var m map[string]int
	n := 0
	for range m { n++ }
	e := map[int]int{}
	for range e { n++ }
	return n
}`},
		{name: "range-map-float-and-bool-values", fn: "f", args: []any{0}, want: 3.0,
			src: `package main
func f(_ int) float64 {
	m := map[string]float64{"a": 1.5, "b": 1.5}
	b := map[int]bool{1: true, 2: false, 3: true}
	t := 0.0
	for _, v := range m { t += v }
	for _, v := range b { if v { t += 0 } }
	return t
}`},
		{name: "range-map-struct-values", fn: "f", args: []any{0}, want: 10,
			src: `package main
type P struct{ X, Y int }
func f(_ int) int {
	m := map[string]P{"a": {1, 2}, "b": {3, 4}}
	t := 0
	for _, p := range m { t += p.X + p.Y }
	return t
}`},
		{name: "range-map-named-types", fn: "f", args: []any{0}, want: 10,
			src: `package main
type K int
type V int
type M map[K]V
func f(_ int) int {
	m := M{1: 2, 3: 4}
	t := 0
	for k, v := range m { t += int(k) + int(v) }
	return t
}`},
		{name: "range-map-delete-unreached", fn: "f", args: []any{6}, want: 1,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i }
	visited := 0
	for k := range m {
		visited++
		for j := range m { if j != k { delete(m, j) } }
	}
	return visited
}`},
		{name: "range-map-delete-unreached-with-values", fn: "f", args: []any{6}, want: 1,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i + 100 }
	visited := 0
	for k, v := range m {
		if v != k+100 { return -1 }
		visited++
		for j := range m { if j != k { delete(m, j) } }
	}
	return visited
}`},
		{name: "range-map-nested", fn: "f", args: []any{4}, want: 16,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i }
	c := 0
	for range m { for range m { c++ } }
	return c
}`},
		{name: "range-map-break", fn: "f", args: []any{10}, want: 1,
			src: `package main
func f(n int) int {
	m := map[int]int{}
	for i := 0; i < n; i++ { m[i] = i }
	c := 0
	for range m { c++; break }
	return c
}`},
		{name: "range-map-closure-captures-values", fn: "f", args: []any{0}, want: 6,
			src: `package main
func f(_ int) int {
	m := map[int]int{1: 1, 2: 2, 3: 3}
	var fs []func() int
	for _, v := range m { v := v; fs = append(fs, func() int { return v }) }
	t := 0
	for _, g := range fs { t += g() }
	return t
}`},
	}
}

func sumMapKV(n int) int {
	t := 0
	for i := 0; i < n; i++ {
		t += i + i*3
	}
	return t
}

func TestDiffRange(t *testing.T) {
	d := newDiffRunner(t)
	for _, c := range diffRangeCases() {
		t.Run(c.name, func(t *testing.T) {
			if ok, detail := runProgCase(t, d, c); !ok {
				t.Error(detail)
			}
		})
	}
}
