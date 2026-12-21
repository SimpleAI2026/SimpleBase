// 文件说明：diff_host_test.go — 宿主函数按签名特化直调的「原生 Go ↔ 解释器」差分对照（任务 5.5）
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffHostCalls' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 5.5 的验证用例
//	         │ 每个用例 = 一段脚本 + 原生孪生结果；复用 progCase / runProgCase
//	         ▼
//	[本文件] gofunction/internal/interp/diff_host_test.go
//	         │ 依赖
//	         ▼
//	[同包] diff_programs_test.go（progCase、runProgCase）、compilehost.go（被测快路径）
//
// 覆盖：命中特化的签名（string→string、string,string→bool/int/string、int→string、
// float64→float64、string,int→string、三 string→string）、结果落寄存器与落槽位两种情形、
// 回落 reflect.Call 的签名（变参、多返回值、切片结果）、宿主 panic 转 error。
//
// 主要符号
//
//	diffHostCases()
//	TestDiffHostCalls(t *testing.T)

package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func diffHostCases() []progCase {
	loopUpper := func(n int) string {
		s := "hello"
		for i := 0; i < n; i++ {
			s = strings.ToUpper(s)
			s = strings.ToLower(s) + "x"
		}
		return s
	}
	mixed := func(a, b string) int {
		t := 0
		if strings.Contains(a, b) {
			t |= 1
		}
		if strings.HasPrefix(a, b) {
			t |= 2
		}
		if strings.HasSuffix(a, b) {
			t |= 4
		}
		t += strings.Index(a, b) * 100
		t += strings.Count(a, b) * 10000
		return t
	}
	mathMix := func(x float64) float64 {
		return math.Sqrt(x) + math.Floor(x/3) + math.Pow(x, 2) + math.Abs(-x)
	}
	return []progCase{
		{name: "host-string-string-loop", fn: "f", args: []any{5}, want: loopUpper(5),
			src: `package main
import "strings"
func f(n int) string {
	s := "hello"
	for i := 0; i < n; i++ {
		s = strings.ToUpper(s)
		s = strings.ToLower(s) + "x"
	}
	return s
}`},
		{name: "host-string2-bool-int-mix", fn: "f", args: []any{"banana", "an"}, want: mixed("banana", "an"),
			src: `package main
import "strings"
func f(a, b string) int {
	t := 0
	if strings.Contains(a, b) { t |= 1 }
	if strings.HasPrefix(a, b) { t |= 2 }
	if strings.HasSuffix(a, b) { t |= 4 }
	t += strings.Index(a, b) * 100
	t += strings.Count(a, b) * 10000
	return t
}`},
		{name: "host-string2-bool-miss", fn: "f", args: []any{"banana", "xyz"}, want: mixed("banana", "xyz"),
			src: `package main
import "strings"
func f(a, b string) int {
	t := 0
	if strings.Contains(a, b) { t |= 1 }
	if strings.HasPrefix(a, b) { t |= 2 }
	if strings.HasSuffix(a, b) { t |= 4 }
	t += strings.Index(a, b) * 100
	t += strings.Count(a, b) * 10000
	return t
}`},
		{name: "host-int-string", fn: "f", args: []any{-42}, want: strconv.Itoa(-42) + "|" + strconv.Itoa(7),
			src: `package main
import "strconv"
func f(n int) string { return strconv.Itoa(n) + "|" + strconv.Itoa(7) }`},
		{name: "host-float-float", fn: "f", args: []any{9.0}, want: mathMix(9.0),
			src: `package main
import "math"
func f(x float64) float64 { return math.Sqrt(x) + math.Floor(x/3) + math.Pow(x, 2) + math.Abs(-x) }`},
		{name: "host-string-int-repeat", fn: "f", args: []any{3}, want: strings.Repeat("ab", 3),
			src: `package main
import "strings"
func f(n int) string { return strings.Repeat("ab", n) }`},
		{name: "host-three-strings", fn: "f", args: []any{"a-b-c"}, want: strings.ReplaceAll("a-b-c", "-", "+"),
			src: `package main
import "strings"
func f(s string) string { return strings.ReplaceAll(s, "-", "+") }`},
		{name: "host-result-used-in-condition", fn: "f", args: []any{"hello world"}, want: 1,
			src: `package main
import "strings"
func f(s string) int {
	if strings.Contains(s, "world") && !strings.HasPrefix(s, "x") { return 1 }
	return 0
}`},
		{name: "host-result-across-loop-phi", fn: "f", args: []any{6}, want: sumLens(6),
			src: `package main
import "strconv"
func f(n int) int {
	t := 0
	for i := 0; i < n*100; i += 37 { t += len(strconv.Itoa(i)) }
	return t
}`},
		// ---- 回落 reflect.Call 的签名（语义不变） ----
		{name: "host-variadic-fallback", fn: "f", args: []any{3}, want: fmt.Sprintf("%d-%s", 3, "x"),
			src: `package main
import "fmt"
func f(n int) string { return fmt.Sprintf("%d-%s", n, "x") }`},
		{name: "host-tuple-fallback", fn: "f", args: []any{"123x"}, want: -1,
			src: `package main
import "strconv"
func f(s string) int {
	v, err := strconv.Atoi(s)
	if err != nil { return -1 }
	return v
}`},
		{name: "host-tuple-ok", fn: "f", args: []any{"123"}, want: 123,
			src: `package main
import "strconv"
func f(s string) int {
	v, err := strconv.Atoi(s)
	if err != nil { return -1 }
	return v
}`},
		{name: "host-slice-result-fallback", fn: "f", args: []any{"a,b,c"}, want: 3,
			src: `package main
import "strings"
func f(s string) int { return len(strings.Split(s, ",")) }`},
		// ---- 宿主 panic → error ----
		{name: "host-panic", fn: "f", args: []any{-1}, pan: "negative Repeat count",
			src: `package main
import "strings"
func f(n int) string { return strings.Repeat("a", n) }`},
		{name: "host-panic-recovered", fn: "f", args: []any{-1}, want: "recovered",
			src: `package main
import "strings"
func f(n int) (r string) {
	defer func() { if e := recover(); e != nil { r = "recovered" } }()
	return strings.Repeat("a", n)
}`},
	}
}

func sumLens(n int) int {
	t := 0
	for i := 0; i < n*100; i += 37 {
		t += len(strconv.Itoa(i))
	}
	return t
}

func TestDiffHostCalls(t *testing.T) {
	d := newDiffRunner(t)
	for _, c := range diffHostCases() {
		t.Run(c.name, func(t *testing.T) {
			if ok, detail := runProgCase(t, d, c); !ok {
				t.Error(detail)
			}
		})
	}
}
