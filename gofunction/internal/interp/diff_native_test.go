// 文件说明：diff_native_test.go — 标量运算的「原生 Go ↔ 解释器」差分对照（表驱动 + 固定种子随机）
//
// 用法
//
//	go test ./internal/interp -run 'TestDiffNative' -v
//	DIFF_SEED=7 go test ./internal/interp -run TestDiffNativeRandom   // 换种子复现/扩大覆盖
//
// 调用架构
//
//	[上游] accelerate-gofunction-interpreter 的差分对照护栏（任务 1.4）
//	         │ 同一表达式分别用泛型原生实现与解释器求值，逐值比较
//	         ▼
//	[本文件] gofunction/internal/interp/diff_native_test.go
//	         │ 依赖
//	         ▼
//	[同包] program.go（BuildProgram / Program.Run）
//
// 为什么原生一侧用泛型：Go 编译器对每种整数/浮点宽度生成的就是我们要对照的语义（回绕、
// 位移、除零 panic、float32 逐步舍入），泛型按 GC shape 逐类型实例化，不会退化成统一宽度。
// 浮点用例一律单运算单脚本，避免编译器把 a*b+c 融合为 FMA 造成与「逐步舍入」的无关差异。
//
// 主要符号
//
//	type numKind struct {…}
//	TestDiffNativeArith / TestDiffNativeCompare / TestDiffNativeShift / TestDiffNativeUnary
//	TestDiffNativeConvert / TestDiffNativeRandom / TestDiffNativeMutationSanity
//	diffRunner（脚本编译缓存 + 对照）

package interp

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type diffInteger interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

type diffFloat interface{ ~float32 | ~float64 }

type diffNumber interface{ diffInteger | diffFloat }

// ---------- 原生一侧（泛型） ----------

// nativeIntBin 对整数二元运算求原生结果；原生 panic（除零）转为文案返回。
func nativeIntBin[T diffInteger](op string, a, b T) (r T, pan string) {
	defer func() {
		if e := recover(); e != nil {
			pan = fmt.Sprint(e)
		}
	}()
	switch op {
	case "+":
		r = a + b
	case "-":
		r = a - b
	case "*":
		r = a * b
	case "/":
		r = a / b
	case "%":
		r = a % b
	case "&":
		r = a & b
	case "|":
		r = a | b
	case "^":
		r = a ^ b
	case "&^":
		r = a &^ b
	default:
		panic("unknown op " + op)
	}
	return
}

func nativeFloatBin[T diffFloat](op string, a, b T) (r T) {
	switch op {
	case "+":
		r = a + b
	case "-":
		r = a - b
	case "*":
		r = a * b
	case "/":
		r = a / b
	default:
		panic("unknown op " + op)
	}
	return
}

func nativeCmp[T diffNumber](op string, a, b T) bool {
	switch op {
	case "==":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	panic("unknown op " + op)
}

// nativeShift 对 a 按计数 n 移位；计数类型 S 可为有符号（负计数 panic）。
func nativeShift[T diffInteger, S diffInteger](op string, a T, n S) (r T, pan string) {
	defer func() {
		if e := recover(); e != nil {
			pan = fmt.Sprint(e)
		}
	}()
	if op == "<<" {
		r = a << n
	} else {
		r = a >> n
	}
	return
}

func nativeIntUn[T diffInteger](op string, a T) T {
	if op == "-" {
		return -a
	}
	return ^a
}

func nativeConv[A, B diffNumber](x any) any { return B(x.(A)) }

func convRow[A diffNumber]() map[string]func(any) any {
	return map[string]func(any) any{
		"int": nativeConv[A, int], "int8": nativeConv[A, int8], "int16": nativeConv[A, int16],
		"int32": nativeConv[A, int32], "int64": nativeConv[A, int64], "uint": nativeConv[A, uint],
		"uint8": nativeConv[A, uint8], "uint16": nativeConv[A, uint16], "uint32": nativeConv[A, uint32],
		"uint64": nativeConv[A, uint64], "uintptr": nativeConv[A, uintptr],
		"float32": nativeConv[A, float32], "float64": nativeConv[A, float64],
	}
}

// numKind 描述一种数值类型及其原生运算实现。
type numKind struct {
	name    string
	isFloat bool
	signed  bool
	edge    []any
	random  func(r *rand.Rand) any
	bin     func(op string, a, b any) (any, string)
	cmp     func(op string, a, b any) bool
	un      func(op string, a any) any
	shift   map[string]func(op string, a, n any) (any, string) // 键：计数类型名
	conv    map[string]func(any) any
}

func intEdges[T diffInteger]() []any {
	bits := reflect.TypeFor[T]().Bits()
	signed := ^T(0) < 0
	var lo, hi T
	if signed {
		lo = T(1) << (bits - 1)
		hi = ^lo
	} else {
		lo, hi = 0, ^T(0)
	}
	vals := []T{0, 1, 2, 3, 7, 8, 9, 15, 16, 17, 31, 32, 33, 63, 64, 65, 100, lo, lo + 1, hi, hi - 1, hi / 2}
	if signed {
		neg := []int{-1, -2, -7, -8, -9, -64, -100}
		for _, v := range neg {
			vals = append(vals, T(v))
		}
	}
	seen := map[T]bool{}
	var out []any
	for _, v := range vals {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func mkInt[T diffInteger](name string) numKind {
	signed := ^T(0) < 0
	k := numKind{name: name, signed: signed, edge: intEdges[T]()}
	k.random = func(r *rand.Rand) any { return T(r.Uint64()) }
	k.bin = func(op string, a, b any) (any, string) {
		r, p := nativeIntBin(op, a.(T), b.(T))
		return r, p
	}
	k.cmp = func(op string, a, b any) bool { return nativeCmp(op, a.(T), b.(T)) }
	k.un = func(op string, a any) any { return nativeIntUn(op, a.(T)) }
	k.shift = map[string]func(op string, a, n any) (any, string){
		"uint": func(op string, a, n any) (any, string) {
			r, p := nativeShift(op, a.(T), n.(uint))
			return r, p
		},
		"int": func(op string, a, n any) (any, string) {
			r, p := nativeShift(op, a.(T), n.(int))
			return r, p
		},
		"uint8": func(op string, a, n any) (any, string) {
			r, p := nativeShift(op, a.(T), n.(uint8))
			return r, p
		},
	}
	k.conv = convRow[T]()
	return k
}

func floatEdges[T diffFloat]() []any {
	negZero := math.Copysign(0, -1)
	raw := []float64{0, negZero, 1, -1, 0.5, 1.5, -2.5, 3.14159, 0.1, 0.2, 16777216, 16777217, 1e10, 1e-10,
		math.MaxFloat32, math.SmallestNonzeroFloat32, math.MaxFloat64, math.SmallestNonzeroFloat64,
		math.Inf(1), math.Inf(-1), math.NaN(), 1e20, -1e20, 300.7, -129.5}
	var out []any
	for _, v := range raw {
		out = append(out, T(v))
	}
	return out
}

func mkFloat[T diffFloat](name string) numKind {
	k := numKind{name: name, isFloat: true, signed: true, edge: floatEdges[T]()}
	k.random = func(r *rand.Rand) any {
		// 随机指数 + 尾数，覆盖大范围量级；偶尔产出特殊值
		switch r.IntN(20) {
		case 0:
			return T(math.Inf(1 - 2*r.IntN(2)))
		case 1:
			return T(math.NaN())
		}
		return T((r.Float64()*2 - 1) * math.Pow(2, float64(r.IntN(120)-60)))
	}
	k.bin = func(op string, a, b any) (any, string) { return nativeFloatBin(op, a.(T), b.(T)), "" }
	k.cmp = func(op string, a, b any) bool { return nativeCmp(op, a.(T), b.(T)) }
	k.un = func(op string, a any) any { return -a.(T) }
	k.conv = convRow[T]()
	return k
}

func allNumKinds() []numKind {
	return []numKind{
		mkInt[int]("int"), mkInt[int8]("int8"), mkInt[int16]("int16"), mkInt[int32]("int32"), mkInt[int64]("int64"),
		mkInt[uint]("uint"), mkInt[uint8]("uint8"), mkInt[uint16]("uint16"), mkInt[uint32]("uint32"),
		mkInt[uint64]("uint64"), mkInt[uintptr]("uintptr"),
		mkFloat[float32]("float32"), mkFloat[float64]("float64"),
	}
}

func kindByName(name string) numKind {
	for _, k := range allNumKinds() {
		if k.name == name {
			return k
		}
	}
	panic("unknown kind " + name)
}

// ---------- 解释器一侧 ----------

// diffT 是 diffRunner 需要的最小失败上报接口：*testing.T 满足它，
// 变异自检用 captureT 捕获失败而不让外层测试变红。
type diffT interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}

// captureT 只记录失败信息，不终止也不标红外层测试。
type captureT struct{ msgs []string }

func (c *captureT) Helper() {}
func (c *captureT) Errorf(format string, args ...any) {
	c.msgs = append(c.msgs, fmt.Sprintf(format, args...))
}
func (c *captureT) Fatalf(format string, args ...any) { panic(fmt.Sprintf(format, args...)) }

// diffRunner 缓存脚本编译结果，并提供「运行并与期望比较」的统一入口。
type diffRunner struct {
	t     diffT
	progs map[string]*Program
	// mutate 仅供变异自检：在比较前改动解释器结果，验证测试确实会失败。
	mutate func(got any) any
	fails  int
}

func newDiffRunner(t diffT) *diffRunner {
	return &diffRunner{t: t, progs: map[string]*Program{}}
}

func (d *diffRunner) program(src string) *Program {
	if p, ok := d.progs[src]; ok {
		return p
	}
	p, err := BuildProgram(benchSeqID, "main", src)
	if err != nil {
		d.t.Fatalf("编译失败: %v\n%s", err, src)
	}
	d.progs[src] = p
	return p
}

// sameValue 比较两个标量；浮点按位比较（区分 +0/-0），所有 NaN 视为相等。
func sameValue(a, b any) bool {
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false
	}
	switch x := a.(type) {
	case float32:
		y := b.(float32)
		if x != x && y != y {
			return true
		}
		return math.Float32bits(x) == math.Float32bits(y)
	case float64:
		y := b.(float64)
		if x != x && y != y {
			return true
		}
		return math.Float64bits(x) == math.Float64bits(y)
	}
	if t := reflect.TypeOf(a); t != nil && !t.Comparable() {
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// check 执行 fn(args...)，并与期望值 want（或期望 panic 文案 wantPanic）比较。
func (d *diffRunner) check(src, fn, label string, wantPanic string, want any, args ...any) {
	d.t.Helper()
	got, err := d.program(src).Run(benchSeqID, fn, args...)
	if wantPanic != "" {
		if err == nil {
			d.fail(label, "原生 panic %q，解释器却返回 %v (%T)", wantPanic, got, got)
			return
		}
		if !strings.Contains(err.Error(), wantPanic) {
			d.fail(label, "原生 panic %q，解释器错误文案不含它: %v", wantPanic, err)
		}
		return
	}
	if err != nil {
		d.fail(label, "解释器报错 %v，原生结果 %v (%T)", err, want, want)
		return
	}
	if d.mutate != nil {
		got = d.mutate(got)
	}
	if !sameValue(got, want) {
		d.fail(label, "解释器 %v (%T) != 原生 %v (%T)", got, got, want, want)
	}
}

func (d *diffRunner) fail(label, format string, a ...any) {
	d.t.Helper()
	d.fails++
	if d.fails <= 20 {
		d.t.Errorf("%s: %s", label, fmt.Sprintf(format, a...))
	}
}

func fmtArgs(args ...any) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = fmt.Sprintf("%v", a)
	}
	return strings.Join(parts, ",")
}

// strictFloatToIntOutOfRange 控制是否对拍「浮点→整数且值越界」的转换。
// Go 语言规范把这种转换定义为实现相关（不同架构结果不同），所以只有当解释器直接用原生
// 转换指令实现时才可能与编译器一致。旧引擎经 reflect 转换，结果不同；新引擎的类型化转换
// （scalarconv.go）直接用原生 T(f)，与宿主编译器同源，因此逐值对拍。
const strictFloatToIntOutOfRange = true

// convDefined 判断「from 的值 a 转为 to」是否有语言规范定义的结果。
// 整数→任意数值、浮点→浮点、浮点→整数（截断后可表示）都有定义；
// 浮点→整数且截断后不可表示（含 NaN/Inf）为实现相关。
func convDefined(from, to numKind, a any) bool {
	if strictFloatToIntOutOfRange || !from.isFloat || to.isFloat {
		return true
	}
	var f float64
	switch v := a.(type) {
	case float32:
		f = float64(v)
	case float64:
		f = v
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	t := math.Trunc(f)
	bits := 64
	switch to.name {
	case "int8", "uint8":
		bits = 8
	case "int16", "uint16":
		bits = 16
	case "int32", "uint32":
		bits = 32
	}
	if to.signed {
		lim := math.Ldexp(1, bits-1)
		return t >= -lim && t < lim
	}
	return t >= 0 && t < math.Ldexp(1, bits)
}

// ---------- 用例 ----------

var intArithOps = []string{"+", "-", "*", "/", "%", "&", "|", "^", "&^"}
var floatArithOps = []string{"+", "-", "*", "/"}
var cmpOps = []string{"==", "!=", "<", "<=", ">", ">="}

func TestDiffNativeArith(t *testing.T) {
	d := newDiffRunner(t)
	total := 0
	for _, k := range allNumKinds() {
		ops := intArithOps
		if k.isFloat {
			ops = floatArithOps
		}
		for _, op := range ops {
			src := fmt.Sprintf("package main\nfunc f(a, b %[1]s) %[1]s { return a %[2]s b }", k.name, op)
			for _, a := range k.edge {
				for _, b := range k.edge {
					want, pan := k.bin(op, a, b)
					d.check(src, "f", fmt.Sprintf("%s %s %s(%s)", k.name, op, "f", fmtArgs(a, b)), pan, want, a, b)
					total++
				}
			}
		}
	}
	t.Logf("算术对照 %d 例", total)
}

func TestDiffNativeCompare(t *testing.T) {
	d := newDiffRunner(t)
	total := 0
	for _, k := range allNumKinds() {
		for _, op := range cmpOps {
			src := fmt.Sprintf("package main\nfunc f(a, b %s) bool { return a %s b }", k.name, op)
			for _, a := range k.edge {
				for _, b := range k.edge {
					d.check(src, "f", fmt.Sprintf("%s %s (%s)", k.name, op, fmtArgs(a, b)), "", k.cmp(op, a, b), a, b)
					total++
				}
			}
		}
	}
	t.Logf("比较对照 %d 例", total)
}

func TestDiffNativeShift(t *testing.T) {
	d := newDiffRunner(t)
	counts := map[string][]any{
		"uint":  {uint(0), uint(1), uint(7), uint(8), uint(9), uint(15), uint(16), uint(31), uint(32), uint(33), uint(63), uint(64), uint(65), uint(200)},
		"uint8": {uint8(0), uint8(1), uint8(7), uint8(8), uint8(9), uint8(31), uint8(32), uint8(63), uint8(64), uint8(65), uint8(255)},
		"int":   {0, 1, 7, 8, 9, 31, 32, 63, 64, 65, 200, -1, -64},
	}
	total := 0
	for _, k := range allNumKinds() {
		if k.isFloat {
			continue
		}
		for cname, cvals := range counts {
			for _, op := range []string{"<<", ">>"} {
				src := fmt.Sprintf("package main\nfunc f(a %[1]s, n %[3]s) %[1]s { return a %[2]s n }", k.name, op, cname)
				for _, a := range k.edge {
					for _, n := range cvals {
						want, pan := k.shift[cname](op, a, n)
						d.check(src, "f", fmt.Sprintf("%s %s %s(%s)", k.name, op, cname, fmtArgs(a, n)), pan, want, a, n)
						total++
					}
				}
			}
		}
	}
	t.Logf("移位对照 %d 例", total)
}

func TestDiffNativeUnary(t *testing.T) {
	d := newDiffRunner(t)
	for _, k := range allNumKinds() {
		ops := []string{"-", "^"}
		if k.isFloat {
			ops = []string{"-"}
		}
		for _, op := range ops {
			src := fmt.Sprintf("package main\nfunc f(a %[1]s) %[1]s { return %[2]sa }", k.name, op)
			for _, a := range k.edge {
				d.check(src, "f", fmt.Sprintf("%s %sa(%v)", k.name, op, a), "", k.un(op, a), a)
			}
		}
	}
	// bool 取非与逻辑运算
	srcNot := "package main\nfunc f(a bool) bool { return !a }"
	srcAnd := "package main\nfunc f(a, b bool) bool { return a && b }"
	srcOr := "package main\nfunc f(a, b bool) bool { return a || b }"
	for _, a := range []bool{false, true} {
		d.check(srcNot, "f", fmt.Sprintf("!%v", a), "", !a, a)
		for _, b := range []bool{false, true} {
			d.check(srcAnd, "f", fmt.Sprintf("%v&&%v", a, b), "", a && b, a, b)
			d.check(srcOr, "f", fmt.Sprintf("%v||%v", a, b), "", a || b, a, b)
		}
	}
}

func TestDiffNativeConvert(t *testing.T) {
	d := newDiffRunner(t)
	total, skipped := 0, 0
	kinds := allNumKinds()
	for _, from := range kinds {
		for _, to := range kinds {
			src := fmt.Sprintf("package main\nfunc f(a %s) %s { return %s(a) }", from.name, to.name, to.name)
			for _, a := range from.edge {
				if !convDefined(from, to, a) {
					skipped++
					continue
				}
				d.check(src, "f", fmt.Sprintf("%s(%s %v)", to.name, from.name, a), "", from.conv[to.name](a), a)
				total++
			}
		}
	}
	t.Logf("转换对照 %d 例（另有 %d 例浮点→整数越界为实现相关，不对拍）", total, skipped)
}

// TestDiffNativeRandom 固定种子的确定性随机对照，总量不少于 10,000 例。
// 种子可由 DIFF_SEED 覆盖以扩大覆盖面；失败信息带种子便于复现。
func TestDiffNativeRandom(t *testing.T) {
	seed := uint64(20261220)
	if s := os.Getenv("DIFF_SEED"); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatalf("DIFF_SEED 非法: %v", err)
		}
		seed = v
	}
	r := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	d := newDiffRunner(t)
	total := 0
	const perOp = 70
	for _, k := range allNumKinds() {
		ops := intArithOps
		if k.isFloat {
			ops = floatArithOps
		}
		for _, op := range ops {
			src := fmt.Sprintf("package main\nfunc f(a, b %[1]s) %[1]s { return a %[2]s b }", k.name, op)
			for i := 0; i < perOp; i++ {
				a, b := k.random(r), k.random(r)
				want, pan := k.bin(op, a, b)
				d.check(src, "f", fmt.Sprintf("seed=%d %s %s(%s)", seed, k.name, op, fmtArgs(a, b)), pan, want, a, b)
				total++
			}
		}
		for _, op := range cmpOps {
			src := fmt.Sprintf("package main\nfunc f(a, b %s) bool { return a %s b }", k.name, op)
			for i := 0; i < perOp/2; i++ {
				a, b := k.random(r), k.random(r)
				d.check(src, "f", fmt.Sprintf("seed=%d %s %s(%s)", seed, k.name, op, fmtArgs(a, b)), "", k.cmp(op, a, b), a, b)
				total++
			}
		}
		if !k.isFloat {
			for _, op := range []string{"<<", ">>"} {
				src := fmt.Sprintf("package main\nfunc f(a %[1]s, n uint) %[1]s { return a %[2]s n }", k.name, op)
				for i := 0; i < perOp/2; i++ {
					a, n := k.random(r), uint(r.IntN(140))
					want, pan := k.shift["uint"](op, a, n)
					d.check(src, "f", fmt.Sprintf("seed=%d %s %s(%s)", seed, k.name, op, fmtArgs(a, n)), pan, want, a, n)
					total++
				}
			}
		}
		for _, to := range allNumKinds() {
			src := fmt.Sprintf("package main\nfunc f(a %s) %s { return %s(a) }", k.name, to.name, to.name)
			for i := 0; i < 6; i++ {
				a := k.random(r)
				if !convDefined(k, to, a) {
					continue
				}
				d.check(src, "f", fmt.Sprintf("seed=%d %s(%s %v)", seed, to.name, k.name, a), "", k.conv[to.name](a), a)
				total++
			}
		}
	}
	if total < 10000 {
		t.Fatalf("随机对照只有 %d 例，要求不少于 10000", total)
	}
	t.Logf("随机对照 %d 例（seed=%d）", total, seed)
}

// TestDiffNativeMutationSanity 变异自检：把解释器结果故意改错，对照必须变红。
// 若这里不红，说明对照本身没有检出能力（例如比较函数过于宽松）。
func TestDiffNativeMutationSanity(t *testing.T) {
	src := "package main\nfunc f(a, b int8) int8 { return a + b }"

	// 前置：不变异时 127+1 与原生（回绕为 -128）一致，且确实是回绕值
	clean := newDiffRunner(&captureT{})
	want, _ := kindByName("int8").bin("+", int8(127), int8(1))
	if want != int8(-128) {
		t.Fatalf("原生 int8 127+1 应回绕为 -128，得到 %v", want)
	}
	clean.check(src, "f", "clean", "", want, int8(127), int8(1))
	if clean.fails != 0 {
		t.Fatalf("未变异时对照不应失败: %v", clean.t.(*captureT).msgs)
	}

	// 变异：每一种都必须被检出
	mutants := map[string]func(any) any{
		"不回绕（变宽）":  func(any) any { return int16(128) },
		"饱和而非回绕":   func(any) any { return int8(127) },
		"符号翻转":     func(g any) any { return -g.(int8) - 1 },
		"类型变为 int": func(g any) any { return int(g.(int8)) },
	}
	for name, m := range mutants {
		ct := &captureT{}
		d := newDiffRunner(ct)
		d.mutate = m
		d.check(src, "f", name, "", want, int8(127), int8(1))
		if d.fails == 0 {
			t.Errorf("变异 %q 没有被对照检出", name)
		}
	}

	// 浮点：符号位与 NaN 的判定
	if sameValue(math.Copysign(0, -1), 0.0) {
		t.Error("sameValue 应区分 -0 与 +0")
	}
	if !sameValue(math.NaN(), math.NaN()) {
		t.Error("sameValue 应认为任意两个 NaN 相等")
	}
	if sameValue(float32(0.1), float64(float32(0.1))) {
		t.Error("sameValue 应区分 float32 与 float64 的动态类型")
	}
	// 期望 panic 却没 panic 必须被检出
	ct := &captureT{}
	d := newDiffRunner(ct)
	d.check(src, "f", "panic-missing", "runtime error: integer divide by zero", nil, int8(1), int8(1))
	if d.fails == 0 {
		t.Error("原生 panic 而解释器未报错的情形没有被检出")
	}
}
