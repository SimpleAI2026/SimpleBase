// 文件说明：diff_imm_test.go — 立即数变体、比较+If 融合、常量移位的「原生 Go ↔ 解释器」差分对照
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffImm|TestDiffFused' -v
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 任务 4.1 / 4.2 的差分护栏
//	         │ 常量操作数 / 融合条件走与寄存器版不同的闭包，必须逐类型逐运算对拍
//	         ▼
//	[本文件] gofunction/internal/interp/diff_imm_test.go
//	         │ 复用
//	         ▼
//	[同包] diff_native_test.go（numKind / diffRunner / 原生泛型实现）
//
// 主要符号
//
//	TestDiffImmArith / TestDiffImmShift / TestDiffFusedCompare / TestDiffFusedLoopCond
//	immLiteral / immValues

package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// immLiteral 把边界值写成带类型的 Go 常量表达式；不能写成常量的值（NaN、Inf、-0）返回 ok=false。
func immLiteral(k numKind, v any) (string, bool) {
	if k.isFloat {
		var f float64
		switch x := v.(type) {
		case float32:
			f = float64(x)
		case float64:
			f = x
		}
		if math.IsNaN(f) || math.IsInf(f, 0) || (f == 0 && math.Signbit(f)) {
			return "", false
		}
		return fmt.Sprintf("%s(%s)", k.name, strconv.FormatFloat(f, 'g', -1, 64)), true
	}
	return fmt.Sprintf("%s(%v)", k.name, v), true
}

// immValues 取一组有代表性的立即数：零、一、小数、边界与（有符号时）负数。
func immValues(k numKind) []any {
	var out []any
	for i, v := range k.edge {
		// 全集太大：每隔一个取一个，外加首尾，覆盖 0 / 1 / 边界 / 负数
		if i%2 == 0 || i == len(k.edge)-1 {
			out = append(out, v)
		}
	}
	return out
}

func TestDiffImmArith(t *testing.T) {
	d := newDiffRunner(t)
	total := 0
	for _, k := range allNumKinds() {
		ops := intArithOps
		if k.isFloat {
			ops = floatArithOps
		}
		for _, op := range ops {
			var src strings.Builder
			src.WriteString("package main\n")
			type fn struct {
				name string
				c    any
			}
			var fns []fn
			for i, c := range immValues(k) {
				lit, ok := immLiteral(k, c)
				if !ok {
					continue
				}
				// a OP c（常量在右）与 c OP a（常量在左）两种形态
				isZero := !k.isFloat && fmt.Sprint(c) == "0"
				if !(isZero && (op == "/" || op == "%")) { // 常量除零是编译错误
					fmt.Fprintf(&src, "func r%d(a %s) %s { return a %s %s }\n", i, k.name, k.name, op, lit)
				}
				fmt.Fprintf(&src, "func l%d(a %s) %s { return %s %s a }\n", i, k.name, k.name, lit, op)
				fns = append(fns, fn{fmt.Sprint(i), c})
			}
			s := src.String()
			for _, f := range fns {
				lit, _ := immLiteral(k, f.c)
				for _, a := range k.edge {
					if !(fmt.Sprint(f.c) == "0" && !k.isFloat && (op == "/" || op == "%")) {
						want, pan := k.bin(op, a, f.c)
						d.check(s, "r"+f.name, fmt.Sprintf("%s a %s %s, a=%v", k.name, op, lit, a), pan, want, a)
						total++
					}
					want, pan := k.bin(op, f.c, a)
					d.check(s, "l"+f.name, fmt.Sprintf("%s %s %s a, a=%v", k.name, lit, op, a), pan, want, a)
					total++
				}
			}
		}
	}
	t.Logf("立即数算术对照 %d 例", total)
}

func TestDiffImmShift(t *testing.T) {
	d := newDiffRunner(t)
	counts := []int{0, 1, 7, 8, 9, 15, 16, 31, 32, 33, 63, 64, 65, 200}
	total := 0
	for _, k := range allNumKinds() {
		if k.isFloat {
			continue
		}
		for _, op := range []string{"<<", ">>"} {
			var src strings.Builder
			src.WriteString("package main\n")
			for _, n := range counts {
				fmt.Fprintf(&src, "func f%d(a %s) %s { return a %s %d }\n", n, k.name, k.name, op, n)
			}
			s := src.String()
			for _, n := range counts {
				for _, a := range k.edge {
					want, pan := k.shift["uint"](op, a, uint(n))
					d.check(s, fmt.Sprintf("f%d", n), fmt.Sprintf("%s a %s %d, a=%v", k.name, op, n, a), pan, want, a)
					total++
				}
			}
		}
	}
	t.Logf("常量移位对照 %d 例", total)
}

// TestDiffFusedCompare 块末 `if a OP b` 与 `if a OP const` / `if const OP a`（融合进 If 的路径）。
func TestDiffFusedCompare(t *testing.T) {
	d := newDiffRunner(t)
	total := 0
	for _, k := range allNumKinds() {
		for _, op := range cmpOps {
			rr := fmt.Sprintf("package main\nfunc f(a, b %s) int {\n\tif a %s b {\n\t\treturn 1\n\t}\n\treturn 0\n}", k.name, op)
			for _, a := range k.edge {
				for _, b := range k.edge {
					want := 0
					if k.cmp(op, a, b) {
						want = 1
					}
					d.check(rr, "f", fmt.Sprintf("%s if a %s b (%s)", k.name, op, fmtArgs(a, b)), "", want, a, b)
					total++
				}
			}
			var src strings.Builder
			src.WriteString("package main\n")
			type immCase struct {
				i int
				c any
			}
			var imms []immCase
			for i, c := range immValues(k) {
				lit, ok := immLiteral(k, c)
				if !ok {
					continue
				}
				fmt.Fprintf(&src, "func r%d(a %s) int {\n\tif a %s %s {\n\t\treturn 1\n\t}\n\treturn 0\n}\n", i, k.name, op, lit)
				fmt.Fprintf(&src, "func l%d(a %s) int {\n\tif %s %s a {\n\t\treturn 1\n\t}\n\treturn 0\n}\n", i, k.name, lit, op)
				imms = append(imms, immCase{i, c})
			}
			s := src.String()
			for _, ic := range imms {
				for _, a := range k.edge {
					wantR, wantL := 0, 0
					if k.cmp(op, a, ic.c) {
						wantR = 1
					}
					if k.cmp(op, ic.c, a) {
						wantL = 1
					}
					d.check(s, fmt.Sprintf("r%d", ic.i), fmt.Sprintf("%s if a %s %v, a=%v", k.name, op, ic.c, a), "", wantR, a)
					d.check(s, fmt.Sprintf("l%d", ic.i), fmt.Sprintf("%s if %v %s a, a=%v", k.name, ic.c, op, a), "", wantL, a)
					total += 2
				}
			}
		}
	}
	// bool 的 == / != 也走融合条件
	for _, op := range []string{"==", "!="} {
		src := fmt.Sprintf("package main\nfunc f(a, b bool) int {\n\tif a %s b {\n\t\treturn 1\n\t}\n\treturn 0\n}", op)
		srcT := fmt.Sprintf("package main\nfunc f(a bool) int {\n\tif a %s true {\n\t\treturn 1\n\t}\n\treturn 0\n}", op)
		for _, a := range []bool{false, true} {
			want := 0
			if (op == "==") == (a == true) {
				want = 1
			}
			d.check(srcT, "f", fmt.Sprintf("bool if a %s true (%v)", op, a), "", want, a)
			for _, b := range []bool{false, true} {
				want := 0
				if (op == "==") == (a == b) {
					want = 1
				}
				d.check(src, "f", fmt.Sprintf("bool if a %s b (%v,%v)", op, a, b), "", want, a, b)
				total += 2
			}
		}
	}
	t.Logf("融合条件对照 %d 例", total)
}

// TestDiffFusedLoopCond 比较结果还有别的使用者时不能融合掉比较指令；
// 循环条件、短路逻辑、比较结果被保存再使用，都要与原生一致。
func TestDiffFusedLoopCond(t *testing.T) {
	d := newDiffRunner(t)
	cases := []struct {
		name string
		src  string
		want any
		args []any
	}{
		{"cmp-used-twice", `package main
func f(a, b int) int {
	c := a < b
	n := 0
	if c {
		n += 10
	}
	if c {
		n += 1
	}
	return n
}`, 11, []any{1, 2}},
		{"cmp-saved-then-branch", `package main
func f(a, b int) bool {
	c := a < b
	if c {
		return !c
	}
	return c
}`, false, []any{1, 2}},
		{"loop-const-bound", `package main
func f(n int) int {
	s := 0
	for i := 0; i < 10; i++ {
		s += i * n
	}
	return s
}`, 45 * 3, []any{3}},
		{"loop-countdown", `package main
func f(n int) int {
	s := 0
	for i := n; i > 0; i-- {
		s += i
	}
	return s
}`, 55, []any{10}},
		{"short-circuit", `package main
func f(a, b int) int {
	if a > 0 && b > 0 || a < -5 {
		return 1
	}
	return 0
}`, 1, []any{1, 1}},
		{"short-circuit-false", `package main
func f(a, b int) int {
	if a > 0 && b > 0 || a < -5 {
		return 1
	}
	return 0
}`, 0, []any{1, -1}},
		{"float-nan-loop", `package main
func f(x float64) int {
	n := 0
	for i := 0; i < 5; i++ {
		if x == x {
			n++
		}
	}
	return n
}`, 0, []any{math.NaN()}},
		{"uint-underflow-loop", `package main
func f() int {
	n := 0
	for i := uint8(3); i < 200; i-- {
		n++
		if n > 10 {
			break
		}
	}
	return n
}`, 4, nil},
		{"loop-div-accumulate", `package main
func f(a, b int) int {
	s := 0
	for i := 0; i < 3; i++ {
		s += a / b
	}
	return s
}`, 9, []any{6, 2}},
	}
	for _, c := range cases {
		d.check(c.src, "f", c.name, "", c.want, c.args...)
	}
}

// TestPanicPositionWithEdgePhis 块首 Phi 搬到入边后 steps 与 Instrs 错开 pcBase，
// panic 报告的源码位置必须仍然指向出错的那条语句。
func TestPanicPositionWithEdgePhis(t *testing.T) {
	cases := []struct {
		name, src, want string
		args            []any
	}{
		{"index-in-loop-body", "package main\nfunc f(a []int, n int) int {\n\ts := 0\n\tfor i := 0; i <= n; i++ {\n\t\ts += a[i]\n\t}\n\treturn s\n}\n", "main.go:5:", []any{[]int{1, 2}, 5}},
		{"index-in-loop-header", "package main\nfunc f(a []int) int {\n\ti := 0\n\tfor a[i] < 10 {\n\t\ti++\n\t}\n\treturn i\n}\n", "main.go:4:", []any{[]int{1, 2}}},
		{"divide-after-swap", "package main\nfunc f(a, b int) int {\n\tfor i := 0; i < 3; i++ {\n\t\ta, b = b, a\n\t\t_ = 10 / a\n\t}\n\treturn a\n}\n", "main.go:5:", []any{0, 5}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := BuildProgram(benchSeqID, "main", c.src)
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Run(benchSeqID, "f", c.args...)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("期望错误含位置 %q，实际: %v", c.want, err)
			}
		})
	}
}
