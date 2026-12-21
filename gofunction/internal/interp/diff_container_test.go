// 文件说明：diff_container_test.go — map / 字符串索引快路径的「原生 Go ↔ 解释器」差分对照（任务 5.1/5.3）
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffContainers' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 5.1 / 5.3 的验证用例
//	         │ 每个用例 = 一段脚本 + 它的原生 Go 孪生结果；复用 progCase / runProgCase
//	         ▼
//	[本文件] gofunction/internal/interp/diff_container_test.go
//	         │ 依赖
//	         ▼
//	[同包] diff_programs_test.go（progCase、runProgCase）、compilemap.go（被测快路径）
//
// 覆盖：切片表达式 / append / 非标量元素写入（compilefast.go、compilemap.go、call.go），
// 字符串 + / 六种比较 / len / cap（compilestr.go），键 {int,string} × 值 {int,string,float64,bool} 的 Lookup / comma-ok / MapUpdate，
// 命名键 / 命名值 / 结构体值等必须回落反射路径的组合，nil map 读写（文案不变），
// delete 与覆盖写，字符串下标（范围内与越界）。
//
// 主要符号
//
//	diffContainerCases()
//	TestDiffContainers(t *testing.T)

package interp

import "testing"

func diffContainerCases() []progCase {
	// ---- 原生孪生 ----
	loopInt := func(n int) int {
		m := make(map[int]int)
		for i := 0; i < n; i++ {
			m[i] = i * 3
		}
		s := 0
		for i := 0; i < n+5; i++ {
			s += m[i]
		}
		return s
	}
	wordCount := func(words []string) int {
		m := map[string]int{}
		for _, w := range words {
			m[w]++
		}
		t := 0
		for _, w := range words {
			t = t*31 + m[w]
		}
		return t
	}
	commaOk := func(n int) int {
		m := map[int]string{}
		for i := 0; i < n; i += 2 {
			m[i] = "v"
		}
		hit, miss := 0, 0
		for i := 0; i < n; i++ {
			if v, ok := m[i]; ok && v == "v" {
				hit++
			} else {
				miss++
			}
		}
		return hit*1000 + miss
	}
	cmpMask := func(a, b string) int {
		m := 0
		for i, ok := range []bool{a == b, a != b, a < b, a <= b, a > b, a >= b} {
			if ok {
				m |= 1 << i
			}
		}
		return m
	}
	concatLoop := func(n int) string {
		s := ""
		for i := 0; i < n; i++ {
			s += "ab"
			if i%3 == 0 {
				s = s + "-" + s[:1]
			}
		}
		return s
	}
	growUntil := func(limit string) int {
		s, n := "a", 0
		for s < limit {
			s += "b"
			n++
		}
		return n
	}
	return []progCase{
		// ---- 字符串运算与 len/cap（任务 5.1） ----
		{name: "string-concat-loop", fn: "f", args: []any{9}, want: concatLoop(9),
			src: `package main
func f(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		s += "ab"
		if i%3 == 0 { s = s + "-" + s[:1] }
	}
	return s
}`},
		{name: "string-concat-named-type", fn: "f", args: []any{0}, want: "xy!",
			src: `package main
type S string
func f(_ int) string {
	var a S = "x"
	b := a + S("y")
	return string(b) + "!"
}`},
		{name: "string-concat-empty-and-unicode", fn: "f", args: []any{"世"}, want: "世界" + "" + "世",
			src: `package main
func f(a string) string { return a + "界" + "" + a }`},
		{name: "string-compare-equal", fn: "f", args: []any{"abc", "abc"}, want: cmpMask("abc", "abc"),
			src: cmpMaskSrc},
		{name: "string-compare-less", fn: "f", args: []any{"abc", "abd"}, want: cmpMask("abc", "abd"),
			src: cmpMaskSrc},
		{name: "string-compare-greater-prefix", fn: "f", args: []any{"abcd", "abc"}, want: cmpMask("abcd", "abc"),
			src: cmpMaskSrc},
		{name: "string-compare-empty", fn: "f", args: []any{"", "a"}, want: cmpMask("", "a"),
			src: cmpMaskSrc},
		{name: "string-compare-unicode", fn: "f", args: []any{"世界", "世"}, want: cmpMask("世界", "世"),
			src: cmpMaskSrc},
		{name: "string-compare-loop-cond", fn: "f", args: []any{"abbbbb"}, want: growUntil("abbbbb"),
			src: `package main
func f(limit string) int {
	s, n := "a", 0
	for s < limit { s += "b"; n++ }
	return n
}`},
		{name: "len-cap-all-kinds", fn: "f", args: []any{0}, want: len("héllo") + 3*10 + 9*100 + 2*1000 + 4*10000 + 7*100000 + 0*1000000 + 3*10000000,
			src: `package main
func f(_ int) int {
	s := "héllo"
	sl := []int{1, 2, 3}
	sc := make([]int, 2, 9)
	m := map[string]int{"a": 1, "b": 2}
	ch := make(chan int, 4)
	ch <- 1
	var arr [7]int
	var nilSl []int
	pa := &[3]int{}
	return len(s) + len(sl)*10 + cap(sc)*100 + len(m)*1000 + cap(ch)*10000 + len(arr)*100000 + len(nilSl)*1000000 + len(pa)*10000000
}`},
		{name: "len-in-loop-bound", fn: "f", args: []any{"hello"}, want: len("hello")*100 + 5,
			src: `package main
func f(s string) int {
	c := 0
	for i := 0; i < len(s); i++ { c++ }
	return len(s)*100 + c
}`},
		{name: "map-int-int", fn: "f", args: []any{50}, want: loopInt(50),
			src: `package main
func f(n int) int {
	m := make(map[int]int)
	for i := 0; i < n; i++ { m[i] = i * 3 }
	s := 0
	for i := 0; i < n+5; i++ { s += m[i] }
	return s
}`},
		{name: "map-string-int-wordcount", fn: "f", args: []any{[]string{"a", "b", "a", "c", "b", "a"}},
			want: wordCount([]string{"a", "b", "a", "c", "b", "a"}),
			src: `package main
func f(words []string) int {
	m := map[string]int{}
	for _, w := range words { m[w]++ }
	t := 0
	for _, w := range words { t = t*31 + m[w] }
	return t
}`},
		{name: "map-string-string", fn: "f", args: []any{3}, want: "x1,x2,|",
			src: `package main
func f(n int) string {
	m := map[string]string{"a": "x1", "b": "x2"}
	m["c"] = ""
	return m["a"] + "," + m["b"] + "," + m["c"] + "|" + m["zz"]
}`},
		{name: "map-int-string-commaok", fn: "f", args: []any{10}, want: commaOk(10),
			src: `package main
func f(n int) int {
	m := map[int]string{}
	for i := 0; i < n; i += 2 { m[i] = "v" }
	hit, miss := 0, 0
	for i := 0; i < n; i++ {
		if v, ok := m[i]; ok && v == "v" { hit++ } else { miss++ }
	}
	return hit*1000 + miss
}`},
		{name: "map-string-float64", fn: "f", args: []any{4}, want: 2.5 + 1.0 + 0.0,
			src: `package main
func f(n int) float64 {
	m := map[string]float64{"a": 2.5}
	for i := 0; i < n; i++ { m["b"] += 0.25 }
	return m["a"] + m["b"] + m["none"]
}`},
		{name: "map-int-float64-commaok", fn: "f", args: []any{3}, want: 1.5 + 0,
			src: `package main
func f(k int) float64 {
	m := map[int]float64{1: 1.5}
	v, ok := m[k]
	if ok { return v }
	w, ok2 := m[1]
	if !ok2 { return -1 }
	return w - 0
}`},
		{name: "map-int-bool", fn: "f", args: []any{6}, want: 3,
			src: `package main
func f(n int) int {
	m := map[int]bool{}
	for i := 0; i < n; i++ { m[i] = i%2 == 0 }
	c := 0
	for i := 0; i < n+3; i++ { if m[i] { c++ } }
	return c
}`},
		{name: "map-string-bool-commaok-discard-value", fn: "f", args: []any{0}, want: 2,
			src: `package main
func f(_ int) int {
	m := map[string]bool{"a": false, "b": true}
	c := 0
	if _, ok := m["a"]; ok { c++ }
	if _, ok := m["b"]; ok { c++ }
	if _, ok := m["z"]; ok { c += 100 }
	return c
}`},
		{name: "map-commaok-discard-ok", fn: "f", args: []any{0}, want: 7,
			src: `package main
func f(_ int) int {
	m := map[string]int{"a": 7}
	v, _ := m["a"]
	w, _ := m["none"]
	return v + w
}`},
		{name: "map-overwrite-and-delete", fn: "f", args: []any{0}, want: 20 + 0 + 5,
			src: `package main
func f(_ int) int {
	m := map[int]int{1: 10, 2: 5}
	m[1] = 20
	delete(m, 2)
	v, ok := m[2]
	if ok { return -1 }
	return m[1] + v + 5
}`},
		// ---- 必须回落反射路径的组合（语义不变） ----
		{name: "map-named-key", fn: "f", args: []any{0}, want: 3 + 4,
			src: `package main
type K int
func f(_ int) int {
	m := map[K]int{1: 3}
	m[K(2)] = 4
	return m[1] + m[K(2)] + m[9]
}`},
		{name: "map-named-value", fn: "f", args: []any{0}, want: 5,
			src: `package main
type V int
func f(_ int) int {
	m := map[string]V{"a": 5}
	v, ok := m["a"]
	if !ok { return -1 }
	return int(v)
}`},
		{name: "map-struct-value", fn: "f", args: []any{0}, want: 3 + 0,
			src: `package main
type P struct{ X, Y int }
func f(_ int) int {
	m := map[string]P{"a": {X: 3, Y: 4}}
	p, ok := m["a"]
	q := m["none"]
	if !ok { return -1 }
	return p.X + q.Y
}`},
		{name: "map-int64-key", fn: "f", args: []any{0}, want: 9,
			src: `package main
func f(_ int) int {
	m := map[int64]int{1: 4}
	m[2] = 5
	return m[1] + m[2]
}`},
		{name: "map-interface-value", fn: "f", args: []any{0}, want: 1,
			src: `package main
func f(_ int) int {
	m := map[string]interface{}{"a": 1}
	if v, ok := m["a"]; ok { return v.(int) }
	return 0
}`},
		{name: "map-param-from-host", fn: "f", args: []any{map[string]int{"a": 2, "b": 3}}, want: 5 + 100,
			src: `package main
func f(m map[string]int) int {
	m["c"] = 100
	return m["a"] + m["b"] + m["c"] - 100 + 100*0 + 100
}`},
		{name: "map-in-struct-field", fn: "f", args: []any{0}, want: 12,
			src: `package main
type S struct{ M map[string]int }
func f(_ int) int {
	s := S{M: map[string]int{}}
	s.M["x"] = 5
	s.M["y"] = 7
	return s.M["x"] + s.M["y"]
}`},
		// ---- nil map ----
		{name: "nilmap-read", fn: "f", args: []any{0}, want: 0,
			src: `package main
func f(_ int) int {
	var m map[int]int
	v, ok := m[3]
	if ok { return -1 }
	return m[1] + v
}`},
		{name: "nilmap-write", fn: "f", args: []any{3}, pan: "assignment to entry in nil map",
			src: `package main
func f(k int) int {
	var m map[int]int
	m[k] = 4
	return 0
}`},
		{name: "nilmap-write-string", fn: "f", args: []any{0}, pan: "assignment to entry in nil map",
			src: `package main
func f(_ int) int {
	var m map[string]string
	m["a"] = "b"
	return 0
}`},
		// ---- 字符串下标 ----
		{name: "string-index-sum", fn: "f", args: []any{"hello, 世界"}, want: strIndexSum("hello, 世界"),
			src: `package main
func f(s string) int {
	t := 0
	for i := 0; i < len(s); i++ { t = t*31 + int(s[i]) }
	return t
}`},
		{name: "string-index-const-and-named", fn: "f", args: []any{0}, want: int('b') + int('z'),
			src: `package main
type Str string
func f(_ int) int {
	var n Str = "xyz"
	return int("abc"[1]) + int(n[2])
}`},
		// ---- 数组值下标（ssa.Index：只有不可寻址的数组值，如调用结果，才生成 Index；元素是寄存器标量） ----
		{name: "array-index-int", fn: "f", args: []any{2}, want: 30 + 10,
			src: `package main
func mk() [4]int { return [4]int{10, 20, 30, 40} }
func f(i int) int { return mk()[i] + mk()[0] }`},
		{name: "array-index-float64", fn: "f", args: []any{1}, want: 1.5 + 0.5,
			src: `package main
func mk() [3]float64 { return [3]float64{0.5, 1.5, 2.5} }
func f(i int) float64 { return mk()[i] + mk()[0] }`},
		{name: "array-index-uint8-wrap", fn: "f", args: []any{0}, want: uint8(4), // 250+10 回绕为 4
			src: `package main
func mk() [3]uint8 { return [3]uint8{250, 3, 4} }
func f(i int) uint8 { return mk()[i] + 10 }`},
		{name: "array-index-bool", fn: "f", args: []any{1}, want: true,
			src: `package main
func mk() [3]bool { return [3]bool{false, true, false} }
func f(i int) bool { return mk()[i] }`},
		{name: "array-index-int8-negative", fn: "f", args: []any{0}, want: int8(-10),
			src: `package main
func mk() [2]int8 { return [2]int8{-5, 7} }
func f(i int) int8 { return mk()[i] * 2 }`},
		{name: "array-index-in-loop", fn: "f", args: []any{4}, want: 10 + 20 + 30 + 40,
			src: `package main
func mk() [4]int { return [4]int{10, 20, 30, 40} }
func f(n int) int {
	s := 0
	for i := 0; i < n; i++ { s += mk()[i] }
	return s
}`},
		{name: "array-index-oob", fn: "f", args: []any{5}, pan: "index out of range",
			src: `package main
func mk() [3]int { return [3]int{1, 2, 3} }
func f(i int) int { return mk()[i] }`},
		{name: "string-index-oob", fn: "f", args: []any{7}, pan: "index out of range",
			src: `package main
func f(i int) int { s := "abc"; return int(s[i]) }`},
		{name: "string-index-negative", fn: "f", args: []any{-1}, pan: "index out of range",
			src: `package main
func f(i int) int { s := "abc"; return int(s[i]) }`},
	}
}

// cmpMaskSrc 返回六种比较结果的位掩码，与原生孪生 cmpMask 逐位对应。
const cmpMaskSrc = `package main
func f(a, b string) int {
	m := 0
	if a == b { m |= 1 }
	if a != b { m |= 2 }
	if a < b { m |= 4 }
	if a <= b { m |= 8 }
	if a > b { m |= 16 }
	if a >= b { m |= 32 }
	return m
}`

// diffSliceCases 覆盖 compileSlice / 元素写入（IndexAddr 提升）/ append 快路径（任务 5.2）。
func diffSliceCases() []progCase {
	sliceShape := func(lo, hi int) int {
		s := []int{1, 2, 3, 4, 5}
		t := s[lo:hi]
		return len(t)*10000 + cap(t)*1000 + t[0]*10 + len(s)
	}
	const sliceShapeSrc = `package main
func f(lo, hi int) int {
	s := []int{1, 2, 3, 4, 5}
	t := s[lo:hi]
	return len(t)*10000 + cap(t)*1000 + t[0]*10 + len(s)
}`
	return []progCase{
		{name: "slice-lo-hi", fn: "f", args: []any{1, 4}, want: sliceShape(1, 4), src: sliceShapeSrc},
		{name: "slice-empty-result", fn: "f", args: []any{2, 2}, want: 3*1000 + 5, // s[2:2]：长度 0、容量 3，原切片长度 5
			src: `package main
func f(lo, hi int) int {
	s := []int{1, 2, 3, 4, 5}
	t := s[lo:hi]
	return len(t)*10000 + cap(t)*1000 + len(s)
}`},
		{name: "slice-open-ends", fn: "f", args: []any{0}, want: 2*100 + 2*10 + 5,
			src: `package main
func f(_ int) int {
	s := []int{1, 2, 3, 4, 5}
	a, b, c := s[:2], s[3:], s[:]
	return len(a)*100 + len(b)*10 + len(c)
}`},
		{name: "slice-three-index", fn: "f", args: []any{0}, want: 2*100 + 3*10 + 7,
			src: `package main
func f(_ int) int {
	s := []int{1, 2, 3, 4, 5}
	t := s[1:3:4]
	return len(t)*100 + cap(t)*10 + 7
}`},
		{name: "slice-aliases-backing-array", fn: "f", args: []any{0}, want: 99*10 + 3,
			src: `package main
func f(_ int) int {
	s := []int{1, 2, 3, 4}
	t := s[1:3]
	t[0] = 99
	return s[1]*10 + t[1]
}`},
		{name: "slice-of-string", fn: "f", args: []any{"héllo"}, want: len("héllo"[1:4])*10 + int("héllo"[2:][0]%7),
			src: `package main
func f(s string) int { return len(s[1:4])*10 + int(s[2:][0]%7) }`},
		{name: "slice-uint-and-int8-bounds", fn: "f", args: []any{0}, want: 3,
			src: `package main
func f(_ int) int {
	s := []int{1, 2, 3, 4, 5}
	var lo uint8 = 1
	var hi int8 = 4
	return len(s[lo:hi])
}`},
		{name: "slice-high-beyond-len-within-cap", fn: "f", args: []any{0}, want: 4,
			src: `package main
func f(_ int) int {
	s := make([]int, 2, 6)
	return len(s[:4])
}`},
		{name: "slice-oob-panics", fn: "f", args: []any{9}, pan: "out of",
			src: `package main
func f(h int) int { s := []int{1, 2, 3}; return len(s[:h]) }`},
		// ---- append ----
		{name: "append-single-multi-and-spread", fn: "f", args: []any{0}, want: 1 + 2 + 3 + 4 + 5 + 6 + 7,
			src: `package main
func f(_ int) int {
	s := append([]int(nil), 1)
	s = append(s, 2, 3)
	t := []int{4, 5}
	s = append(s, t...)
	s = append(s, []int{6, 7}...)
	n := 0
	for _, v := range s { n += v }
	return n
}`},
		{name: "append-shares-spare-capacity", fn: "f", args: []any{0}, want: 2*10 + 2,
			src: `package main
func f(_ int) int {
	a := make([]int, 3, 10)
	b := append(a, 1)
	c := append(a, 2)
	return b[3]*10 + c[3]
}`},
		{name: "append-grows-and-copies", fn: "f", args: []any{0}, want: 7,
			src: `package main
func f(_ int) int {
	a := []int{1, 2, 3}
	b := append(a, 4)
	b[0] = 100
	return a[0] + 6
}`},
		{name: "append-nil-and-empty-spread", fn: "f", args: []any{0}, want: 0*10 + 3,
			src: `package main
func f(_ int) int {
	var a []int
	var e []int
	a = append(a, e...)
	b := append([]int{1, 2, 3}, e...)
	return len(a)*10 + len(b)
}`},
		{name: "append-bytes-from-string", fn: "f", args: []any{0}, want: len("ab") + len("cdé"),
			src: `package main
func f(_ int) int {
	b := []byte("ab")
	b = append(b, "cdé"...)
	return len(b)
}`},
		{name: "append-strings-and-structs", fn: "f", args: []any{0}, want: 3*100 + 2*10 + 1,
			src: `package main
type P struct{ X, Y int }
func f(_ int) int {
	ss := append([]string{"a"}, "b", "c")
	ps := append([]P(nil), P{1, 2}, P{3, 4})
	var is []interface{}
	is = append(is, 1)
	return len(ss)*100 + len(ps)*10 + len(is)
}`},
		// ---- 元素写入（非标量元素走 IndexAddr 提升后的 Store） ----
		{name: "store-string-elem", fn: "f", args: []any{0}, want: "x" + "b" + "yz",
			src: `package main
func f(_ int) string {
	s := []string{"a", "b", "c"}
	s[0] = "x"
	s[2] = "y" + "z"
	return s[0] + s[1] + s[2]
}`},
		{name: "store-struct-elem", fn: "f", args: []any{0}, want: 3 + 4 + 5,
			src: `package main
type P struct{ X, Y int }
func f(_ int) int {
	s := make([]P, 2)
	s[1] = P{3, 4}
	s[0].X = 5
	return s[1].X + s[1].Y + s[0].X
}`},
		{name: "store-slice-elem-2d", fn: "f", args: []any{3}, want: 0 + 11 + 22,
			src: `package main
func f(n int) int {
	g := make([][]int, n)
	for i := range g {
		g[i] = make([]int, n)
		for j := range g[i] { g[i][j] = i*10 + j }
	}
	t := 0
	for i := range g { t += g[i][i] }
	return t
}`},
		{name: "store-pointer-and-interface-elem", fn: "f", args: []any{0}, want: 5 + 6,
			src: `package main
func f(_ int) int {
	a, b := 5, 6
	ps := make([]*int, 2)
	ps[0], ps[1] = &a, &b
	is := make([]interface{}, 2)
	is[0] = *ps[0]
	is[1] = *ps[1]
	return is[0].(int) + is[1].(int)
}`},
		{name: "store-array-elem", fn: "f", args: []any{0}, want: 7 + 8,
			src: `package main
func f(_ int) int {
	var a [2]string
	a[0], a[1] = "7", "8"
	return int(a[0][0]-'0') + int(a[1][0]-'0')
}`},
		// ---- 结构体字段读取（compileField 标量快路径 / loadCopy 字符串快照） ----
		{name: "field-read-scalars-from-call-result", fn: "f", args: []any{0}, want: 3 + 4 + 2 + 1,
			src: `package main
type P struct {
	A int8
	B uint16
	C float64
	D bool
	N string
}
func mk() P { return P{A: 3, B: 4, C: 2.5, D: true, N: "n"} }
func f(_ int) int {
	t := int(mk().A) + int(mk().B) + int(mk().C)
	if mk().D { t++ }
	return t
}`},
		{name: "field-read-negative-and-float32", fn: "f", args: []any{0}, want: -5 + 1,
			src: `package main
type P struct {
	A int16
	F float32
}
func mk() P { return P{A: -5, F: 1.25} }
func f(_ int) int { return int(mk().A) + int(mk().F) }`},
		{name: "field-string-load-is-snapshot", fn: "f", args: []any{0}, want: "a|b",
			src: `package main
type P struct{ Name string }
func f(_ int) string {
	p := &P{Name: "a"}
	s := p.Name
	p.Name = "b"
	return s + "|" + p.Name
}`},
		{name: "field-named-string-load-keeps-type", fn: "f", args: []any{0}, want: "xy",
			src: `package main
type S string
type P struct{ N S }
func (s S) Twice() string { return string(s) + string(s)[:1] }
func f(_ int) string {
	p := &P{N: "x"}
	s := p.N
	p.N = "z"
	return s.Twice()[:1] + "y"
}`},
		{name: "string-var-load-through-pointer-is-snapshot", fn: "f", args: []any{0}, want: "old|new",
			src: `package main
func f(_ int) string {
	s := "old"
	p := &s
	t := *p
	*p = "new"
	return t + "|" + s
}`},
		{name: "store-oob-panics", fn: "f", args: []any{5}, pan: "index out of range",
			src: `package main
func f(i int) int { s := []string{"a"}; s[i] = "x"; return 0 }`},
	}
}

func strIndexSum(s string) int {
	t := 0
	for i := 0; i < len(s); i++ {
		t = t*31 + int(s[i])
	}
	return t
}

func TestDiffContainers(t *testing.T) {
	d := newDiffRunner(t)
	for _, c := range append(diffContainerCases(), diffSliceCases()...) {
		t.Run(c.name, func(t *testing.T) {
			if ok, detail := runProgCase(t, d, c); !ok {
				t.Error(detail)
			}
		})
	}
}
