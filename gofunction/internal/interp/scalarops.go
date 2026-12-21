// 文件说明：scalarops.go — 标量寄存器上的类型化指令快路径（BinOp / Return / Phi / If）
//
// 用法
//
//	compileScalarBinOp(ce, instr)：操作数与结果都是标量类时返回直接读写 fr.regs 的闭包，否则返回 nil
//	compileScalarReturn(ce, instr)：单个标量返回值写 fr.rbits（不装箱）
//	同包调用：compilefast.go compileBinOp / compileReturn；compile.go compileBlock
//
// 调用架构
//
//	compileBinOp ──▶ compileScalarBinOp ──▶ arithSigned[T] / arithUnsigned[T] / arithFloat[T] / cmp* / shift*
//	                                        闭包体只有 fr.regs 的读 → 运算 → 写，无装箱、无类型判断
//
//	类型化指令用泛型按宽度实例化（int8…int64、uint8…uint64、float32/64 各一份），
//	每种运算符在编译期选一个闭包，运行期零 Kind × Op 分发。
//
// 主要符号
//
//	compileScalarBinOp / compileScalarReturn
//	arithSigned / arithUnsigned / arithFloat32 / arithFloat64
//	cmpSigned / cmpUnsigned / cmpFloat / cmpBool
//	negativeShift（移位的类型化实现与立即数变体见 scalarimm.go）

package interp

import (
	"go/token"
	"math"

	"golang.org/x/tools/go/ssa"
)

type signedInt interface {
	~int8 | ~int16 | ~int32 | ~int64 | ~int
}

type unsignedInt interface {
	~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uint | ~uintptr
}

// compileScalarBinOp 标量二元运算快路径；不适用时返回 nil（由调用方走对象类实现）。
func compileScalarBinOp(ce *compileEnv, instr *ssa.BinOp) instrStep {
	l := ce.lay()
	d, ok := l.regOf(instr)
	if !ok {
		return nil
	}
	if st := compileScalarBinOpImm(l, instr, d); st != nil {
		return st // 一侧是常量：立即数变体（scalarimm.go）
	}
	a, okA := l.operandReg(instr.X)
	b, okB := l.operandReg(instr.Y)
	if !okA || !okB {
		return nil
	}
	xt := scalarOf(instr.X.Type())
	yt := scalarOf(instr.Y.Type())
	if !xt.isScalar() || !yt.isScalar() {
		return nil
	}
	op := instr.Op
	switch op {
	case token.SHL, token.SHR:
		if (xt.kind != skSigned && xt.kind != skUnsigned) || (yt.kind != skSigned && yt.kind != skUnsigned) {
			return nil
		}
		return shiftReg(op == token.SHL, xt, yt, d, a, b)
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		if xt != yt {
			return nil
		}
		return cmpStep(op, xt, d, a, b)
	}
	rt := scalarOf(instr.Type())
	if xt != yt || xt != rt {
		return nil
	}
	switch rt.kind {
	case skSigned:
		switch rt.bits {
		case 8:
			return arithSigned[int8](op, d, a, b)
		case 16:
			return arithSigned[int16](op, d, a, b)
		case 32:
			return arithSigned[int32](op, d, a, b)
		default:
			return arithSigned[int64](op, d, a, b)
		}
	case skUnsigned:
		switch rt.bits {
		case 8:
			return arithUnsigned[uint8](op, d, a, b)
		case 16:
			return arithUnsigned[uint16](op, d, a, b)
		case 32:
			return arithUnsigned[uint32](op, d, a, b)
		default:
			return arithUnsigned[uint64](op, d, a, b)
		}
	case skFloat32:
		return arithFloat32(op, d, a, b)
	case skFloat64:
		return arithFloat64(op, d, a, b)
	}
	return nil
}

// arithSigned 有符号整数算术。寄存器内为符号扩展的 int64 位模式；
// T(...) 截断到静态宽度做运算（回绕语义由 T 决定），int64(...) 再符号扩展回写。
// 除零 / 取模零由 Go 运行时 panic，文案与对象类实现一致。
func arithSigned[T signedInt](op token.Token, d, a, b int) instrStep {
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) + T(r[b]))); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) - T(r[b]))); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) * T(r[b]))); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) / T(r[b]))); return stepNext }
	case token.REM:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) % T(r[b]))); return stepNext }
	case token.AND:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) & T(r[b]))); return stepNext }
	case token.OR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) | T(r[b]))); return stepNext }
	case token.XOR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) ^ T(r[b]))); return stepNext }
	case token.AND_NOT:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) &^ T(r[b]))); return stepNext }
	}
	return nil
}

// arithUnsigned 无符号整数算术：寄存器内为零扩展位模式。
func arithUnsigned[T unsignedInt](op token.Token, d, a, b int) instrStep {
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) + T(r[b])); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) - T(r[b])); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) * T(r[b])); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) / T(r[b])); return stepNext }
	case token.REM:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) % T(r[b])); return stepNext }
	case token.AND:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) & T(r[b])); return stepNext }
	case token.OR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) | T(r[b])); return stepNext }
	case token.XOR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) ^ T(r[b])); return stepNext }
	case token.AND_NOT:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) &^ T(r[b])); return stepNext }
	}
	return nil
}

func arithFloat64(op token.Token, d, a, b int) instrStep {
	f := math.Float64frombits
	t := math.Float64bits
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) + f(r[b])); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) - f(r[b])); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) * f(r[b])); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) / f(r[b])); return stepNext }
	}
	return nil
}

// arithFloat32 每次运算按 float32 舍入（Go 的 float32 算术语义）。
func arithFloat32(op token.Token, d, a, b int) instrStep {
	f := func(v uint64) float32 { return math.Float32frombits(uint32(v)) }
	t := func(v float32) uint64 { return uint64(math.Float32bits(v)) }
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) + f(r[b])); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) - f(r[b])); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) * f(r[b])); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) / f(r[b])); return stepNext }
	}
	return nil
}

// cmpStep 比较：结果写 bool 寄存器（0 / 1）。规范化位模式保证有符号 / 无符号
// 整型可直接按 int64 / uint64 比较，与宽度无关；浮点必须按浮点比较（NaN、±0）。
func cmpStep(op token.Token, xt scalarType, d, a, b int) instrStep {
	switch xt.kind {
	case skSigned:
		return cmpSigned(op, d, a, b)
	case skUnsigned:
		return cmpUnsigned(op, d, a, b)
	case skBool:
		return cmpBool(op, d, a, b)
	case skFloat32:
		return cmpFloat(op, d, a, b, func(v uint64) float64 { return float64(math.Float32frombits(uint32(v))) })
	case skFloat64:
		return cmpFloat(op, d, a, b, math.Float64frombits)
	}
	return nil
}

func cmpSigned(op token.Token, d, a, b int) instrStep {
	switch op {
	case token.EQL:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] == r[b]); return stepNext }
	case token.NEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] != r[b]); return stepNext }
	case token.LSS:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(int64(r[a]) < int64(r[b])); return stepNext }
	case token.LEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(int64(r[a]) <= int64(r[b])); return stepNext }
	case token.GTR:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(int64(r[a]) > int64(r[b])); return stepNext }
	case token.GEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(int64(r[a]) >= int64(r[b])); return stepNext }
	}
	return nil
}

func cmpUnsigned(op token.Token, d, a, b int) instrStep {
	switch op {
	case token.EQL:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] == r[b]); return stepNext }
	case token.NEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] != r[b]); return stepNext }
	case token.LSS:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] < r[b]); return stepNext }
	case token.LEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] <= r[b]); return stepNext }
	case token.GTR:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] > r[b]); return stepNext }
	case token.GEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] >= r[b]); return stepNext }
	}
	return nil
}

func cmpBool(op token.Token, d, a, b int) instrStep {
	switch op {
	case token.EQL:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] == r[b]); return stepNext }
	case token.NEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(r[a] != r[b]); return stepNext }
	}
	return nil
}

func cmpFloat(op token.Token, d, a, b int, f func(uint64) float64) instrStep {
	switch op {
	case token.EQL:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) == f(r[b])); return stepNext }
	case token.NEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) != f(r[b])); return stepNext }
	case token.LSS:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) < f(r[b])); return stepNext }
	case token.LEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) <= f(r[b])); return stepNext }
	case token.GTR:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) > f(r[b])); return stepNext }
	case token.GEQ:
		return func(fr *frame) step { r := fr.regs; r[d] = b2u(f(r[a]) >= f(r[b])); return stepNext }
	}
	return nil
}

func b2u(c bool) uint64 {
	if c {
		return 1
	}
	return 0
}

// negativeShift 负移位计数：让 Go 运行时自己 panic，保证 runtime.Error 文案一致。
//
//go:noinline
func negativeShift() {
	n := -1
	_ = 1 << n
}

// compileScalarReturn 单个标量返回值：写 fr.rbits 并标记 rscalar，调用方按静态
// 返回类型决定是否装箱（边界路径）或直接读寄存器（静态调用点）。
func compileScalarReturn(ce *compileEnv, instr *ssa.Return) instrStep {
	if len(instr.Results) != 1 {
		return nil
	}
	l := ce.lay()
	r, ok := l.operandReg(instr.Results[0])
	if !ok || ce.cf == nil {
		return nil
	}
	// 位模式按操作数静态类型规范化；它必须与函数签名的返回类型同一标量类，
	// 边界装箱才会按签名类型正确还原。
	res := ce.cf.fn.Signature.Results()
	if res.Len() != 1 || scalarOf(res.At(0).Type()) != scalarOf(instr.Results[0].Type()) {
		return nil
	}
	return func(fr *frame) step {
		fr.rbits = fr.regs[r]
		fr.rscalar = true
		fr.block = nil
		return stepReturn
	}
}
