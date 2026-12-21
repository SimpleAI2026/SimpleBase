// 文件说明：scalarimm.go — 标量立即数变体、类型化移位与一元运算
//
// 用法
//
//	compileScalarBinOpImm(l, instr, d)：一侧是常量的二元运算，常量编译期烤进闭包（少读一次寄存器）
//	compileScalarUnOp(ce, instr)：取负 / 按位取反 / 逻辑非，直接读写寄存器
//	同包调用：scalarops.go compileScalarBinOp；compilefast.go compileUnOp
//
// 调用架构
//
//	compileScalarBinOp ──▶ compileScalarBinOpImm ──▶ arithSignedImm[T] / arithUnsignedImm[T] / arithFloat64Imm / arithFloat32Imm / shiftImm*
//	compileUnOp        ──▶ compileScalarUnOp
//
//	移位按被移位操作数的静态宽度泛型实例化（shiftSigned[T] / shiftUnsigned[T]），
//	由 Go 自己的 << / >> 语义处理「计数 ≥ 宽度」与符号填充，不再经运行期规范化函数调用。
//
// 主要符号
//
//	compileScalarBinOpImm / compileScalarUnOp
//	arithSignedImm / arithUnsignedImm / arithFloat64Imm / arithFloat32Imm
//	shiftSigned / shiftUnsigned / shiftImmSigned / shiftImmUnsigned

package interp

import (
	"go/token"
	"math"

	"golang.org/x/tools/go/ssa"
)

// commutative 运算符两侧可交换（常量在左时翻到右侧）。
func commutative(op token.Token) bool {
	switch op {
	case token.ADD, token.MUL, token.AND, token.OR, token.XOR:
		return true
	}
	return false
}

// compileScalarBinOpImm 一侧是标量常量的二元运算；不适用返回 nil。
// 比较运算不在此处理（常见的条件比较由 compileFusedCond 融合进 If）。
func compileScalarBinOpImm(l *funcLayout, instr *ssa.BinOp, d int) instrStep {
	xt, yt := scalarOf(instr.X.Type()), scalarOf(instr.Y.Type())
	if !xt.isScalar() || !yt.isScalar() {
		return nil
	}
	op := instr.Op
	x, y := instr.X, instr.Y
	xi, xImm := immOperand(x)
	yi, yImm := immOperand(y)
	if xImm && yImm {
		return nil
	}
	switch op {
	case token.SHL, token.SHR:
		if !yImm || xImm || (xt.kind != skSigned && xt.kind != skUnsigned) {
			return nil
		}
		if yt.kind == skSigned && int64(yi) < 0 {
			return nil
		}
		if yt.kind != skSigned && yt.kind != skUnsigned {
			return nil
		}
		a, ok := l.operandReg(x)
		if !ok {
			return nil
		}
		return shiftImm(op == token.SHL, xt, d, a, yi)
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return nil
	}
	rt := scalarOf(instr.Type())
	if xt != yt || xt != rt {
		return nil
	}
	if xImm && commutative(op) {
		x, y, yi, yImm = y, x, xi, true
	}
	if !yImm {
		return nil
	}
	if (op == token.QUO || op == token.REM) && (rt.kind == skSigned || rt.kind == skUnsigned) && yi == 0 {
		return nil // 除零交给运行期，panic 文案与原生一致
	}
	a, ok := l.operandReg(x)
	if !ok {
		return nil
	}
	switch rt.kind {
	case skSigned:
		switch rt.bits {
		case 8:
			return arithSignedImm[int8](op, d, a, int8(int64(yi)))
		case 16:
			return arithSignedImm[int16](op, d, a, int16(int64(yi)))
		case 32:
			return arithSignedImm[int32](op, d, a, int32(int64(yi)))
		default:
			return arithSignedImm[int64](op, d, a, int64(yi))
		}
	case skUnsigned:
		switch rt.bits {
		case 8:
			return arithUnsignedImm[uint8](op, d, a, uint8(yi))
		case 16:
			return arithUnsignedImm[uint16](op, d, a, uint16(yi))
		case 32:
			return arithUnsignedImm[uint32](op, d, a, uint32(yi))
		default:
			return arithUnsignedImm[uint64](op, d, a, yi)
		}
	case skFloat64:
		return arithFloat64Imm(op, d, a, math.Float64frombits(yi))
	case skFloat32:
		return arithFloat32Imm(op, d, a, math.Float32frombits(uint32(yi)))
	}
	return nil
}

func arithSignedImm[T signedInt](op token.Token, d, a int, k T) instrStep {
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) + k)); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) - k)); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) * k)); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) / k)); return stepNext }
	case token.REM:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) % k)); return stepNext }
	case token.AND:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) & k)); return stepNext }
	case token.OR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) | k)); return stepNext }
	case token.XOR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) ^ k)); return stepNext }
	case token.AND_NOT:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) &^ k)); return stepNext }
	}
	return nil
}

func arithUnsignedImm[T unsignedInt](op token.Token, d, a int, k T) instrStep {
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) + k); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) - k); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) * k); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) / k); return stepNext }
	case token.REM:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) % k); return stepNext }
	case token.AND:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) & k); return stepNext }
	case token.OR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) | k); return stepNext }
	case token.XOR:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) ^ k); return stepNext }
	case token.AND_NOT:
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) &^ k); return stepNext }
	}
	return nil
}

func arithFloat64Imm(op token.Token, d, a int, k float64) instrStep {
	f := math.Float64frombits
	t := math.Float64bits
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) + k); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) - k); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) * k); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) / k); return stepNext }
	}
	return nil
}

func arithFloat32Imm(op token.Token, d, a int, k float32) instrStep {
	f := func(v uint64) float32 { return math.Float32frombits(uint32(v)) }
	t := func(v float32) uint64 { return uint64(math.Float32bits(v)) }
	switch op {
	case token.ADD:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) + k); return stepNext }
	case token.SUB:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) - k); return stepNext }
	case token.MUL:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) * k); return stepNext }
	case token.QUO:
		return func(fr *frame) step { r := fr.regs; r[d] = t(f(r[a]) / k); return stepNext }
	}
	return nil
}

// shiftImm 计数为常量的移位。
func shiftImm(left bool, xt scalarType, d, a int, n uint64) instrStep {
	if xt.kind == skSigned {
		switch xt.bits {
		case 8:
			return shiftImmSigned[int8](left, d, a, n)
		case 16:
			return shiftImmSigned[int16](left, d, a, n)
		case 32:
			return shiftImmSigned[int32](left, d, a, n)
		}
		return shiftImmSigned[int64](left, d, a, n)
	}
	switch xt.bits {
	case 8:
		return shiftImmUnsigned[uint8](left, d, a, n)
	case 16:
		return shiftImmUnsigned[uint16](left, d, a, n)
	case 32:
		return shiftImmUnsigned[uint32](left, d, a, n)
	}
	return shiftImmUnsigned[uint64](left, d, a, n)
}

func shiftImmSigned[T signedInt](left bool, d, a int, n uint64) instrStep {
	if left {
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) << n)); return stepNext }
	}
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]) >> n)); return stepNext }
}

func shiftImmUnsigned[T unsignedInt](left bool, d, a int, n uint64) instrStep {
	if left {
		return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) << n); return stepNext }
	}
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a]) >> n); return stepNext }
}

// shiftReg 计数在寄存器里的移位（按被移位操作数的宽度泛型实例化）。
func shiftReg(left bool, xt, yt scalarType, d, a, b int) instrStep {
	ysigned := yt.kind == skSigned
	if xt.kind == skSigned {
		switch xt.bits {
		case 8:
			return shiftSigned[int8](left, ysigned, d, a, b)
		case 16:
			return shiftSigned[int16](left, ysigned, d, a, b)
		case 32:
			return shiftSigned[int32](left, ysigned, d, a, b)
		}
		return shiftSigned[int64](left, ysigned, d, a, b)
	}
	switch xt.bits {
	case 8:
		return shiftUnsigned[uint8](left, ysigned, d, a, b)
	case 16:
		return shiftUnsigned[uint16](left, ysigned, d, a, b)
	case 32:
		return shiftUnsigned[uint32](left, ysigned, d, a, b)
	}
	return shiftUnsigned[uint64](left, ysigned, d, a, b)
}

// shiftSigned 有符号被移位数：计数 ≥ 宽度时 Go 给出 0（左移）或符号填充（右移）；
// 有符号计数为负时按原生语义 panic（negativeShift）。
func shiftSigned[T signedInt](left, ysigned bool, d, a, b int) instrStep {
	if left {
		return func(fr *frame) step {
			r := fr.regs
			n := r[b]
			if ysigned && int64(n) < 0 {
				negativeShift()
			}
			r[d] = uint64(int64(T(r[a]) << n))
			return stepNext
		}
	}
	return func(fr *frame) step {
		r := fr.regs
		n := r[b]
		if ysigned && int64(n) < 0 {
			negativeShift()
		}
		r[d] = uint64(int64(T(r[a]) >> n))
		return stepNext
	}
}

func shiftUnsigned[T unsignedInt](left, ysigned bool, d, a, b int) instrStep {
	if left {
		return func(fr *frame) step {
			r := fr.regs
			n := r[b]
			if ysigned && int64(n) < 0 {
				negativeShift()
			}
			r[d] = uint64(T(r[a]) << n)
			return stepNext
		}
	}
	return func(fr *frame) step {
		r := fr.regs
		n := r[b]
		if ysigned && int64(n) < 0 {
			negativeShift()
		}
		r[d] = uint64(T(r[a]) >> n)
		return stepNext
	}
}

// compileScalarUnOp 标量一元运算：取负、按位取反、逻辑非。
// 操作数与结果都在寄存器里时返回直接读写的闭包，否则返回 nil（走对象类实现）。
func compileScalarUnOp(ce *compileEnv, instr *ssa.UnOp) instrStep {
	l := ce.lay()
	if l == nil {
		return nil
	}
	d, ok := l.regOf(instr)
	if !ok {
		return nil
	}
	a, ok := l.operandReg(instr.X)
	if !ok {
		return nil
	}
	t := scalarOf(instr.Type())
	if t != scalarOf(instr.X.Type()) {
		return nil
	}
	switch instr.Op {
	case token.NOT:
		if t.kind != skBool {
			return nil
		}
		return func(fr *frame) step { r := fr.regs; r[d] = r[a] ^ 1; return stepNext }
	case token.SUB:
		switch t.kind {
		case skSigned:
			switch t.bits {
			case 8:
				return negSigned[int8](d, a)
			case 16:
				return negSigned[int16](d, a)
			case 32:
				return negSigned[int32](d, a)
			}
			return negSigned[int64](d, a)
		case skUnsigned:
			switch t.bits {
			case 8:
				return negUnsigned[uint8](d, a)
			case 16:
				return negUnsigned[uint16](d, a)
			case 32:
				return negUnsigned[uint32](d, a)
			}
			return negUnsigned[uint64](d, a)
		case skFloat64:
			// 翻转符号位即 IEEE 取负（含 ±0、NaN 的符号语义）
			return func(fr *frame) step { r := fr.regs; r[d] = r[a] ^ (1 << 63); return stepNext }
		case skFloat32:
			return func(fr *frame) step { r := fr.regs; r[d] = r[a] ^ (1 << 31); return stepNext }
		}
	case token.XOR:
		switch t.kind {
		case skSigned:
			switch t.bits {
			case 8:
				return notSigned[int8](d, a)
			case 16:
				return notSigned[int16](d, a)
			case 32:
				return notSigned[int32](d, a)
			}
			return notSigned[int64](d, a)
		case skUnsigned:
			switch t.bits {
			case 8:
				return notUnsigned[uint8](d, a)
			case 16:
				return notUnsigned[uint16](d, a)
			case 32:
				return notUnsigned[uint32](d, a)
			}
			return notUnsigned[uint64](d, a)
		}
	}
	return nil
}

func negSigned[T signedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(-T(r[a]))); return stepNext }
}

func negUnsigned[T unsignedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(-T(r[a])); return stepNext }
}

func notSigned[T signedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(^T(r[a]))); return stepNext }
}

func notUnsigned[T unsignedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(^T(r[a])); return stepNext }
}
