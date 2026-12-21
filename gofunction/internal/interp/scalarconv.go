// 文件说明：scalarconv.go — 标量寄存器之间的类型转换（Convert / ChangeType）
//
// 用法
//
//	compileScalarConvert(ce, instr)：数值类型互转，直接读写寄存器，转换语义由 Go 原生转换给出
//	compileScalarChangeType(ce, instr)：同一表示类的类型改名（命名类型 ↔ 底层类型），仅拷贝寄存器
//	同包调用：compilefast.go compileConvert / compileChangeType
//
// 调用架构
//
//	compileConvert ──▶ compileScalarConvert ──▶ convScalar(src, dst) ──▶ 按目标类 / 源类选一个泛型实例
//
//	寄存器里整型已按静态宽度符号 / 零扩展（见 scalar.go），因此整数 ↔ 整数只需按目标宽度
//	重新规范化；整数 → 浮点按源的符号性分别转换，且一步到位（int64 → float32 不经 float64，
//	避免二次舍入）；浮点 → 整数用 Go 原生转换，越界结果与宿主编译器一致（实现相关，与原生同源）。
//
// 主要符号
//
//	compileScalarConvert / compileScalarChangeType / convScalar
//	normSigned / normUnsigned / f64ToSigned / f64ToUnsigned / f32ToSigned / f32ToUnsigned

package interp

import (
	"math"

	"golang.org/x/tools/go/ssa"
)

// compileScalarConvert 标量到标量的 Convert；不适用返回 nil（走对象类实现）。
func compileScalarConvert(ce *compileEnv, instr *ssa.Convert) instrStep {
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
	return convScalar(scalarOf(instr.X.Type()), scalarOf(instr.Type()), d, a)
}

// compileScalarChangeType 类型改名：源与目标同一表示类时仅拷贝寄存器。
func compileScalarChangeType(ce *compileEnv, instr *ssa.ChangeType) instrStep {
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
	st, dt := scalarOf(instr.X.Type()), scalarOf(instr.Type())
	if !st.isScalar() || st != dt {
		return nil
	}
	return func(fr *frame) step { r := fr.regs; r[d] = r[a]; return stepNext }
}

// convScalar 按（源表示类，目标表示类）选择转换闭包。
func convScalar(st, dt scalarType, d, a int) instrStep {
	if !st.isScalar() || !dt.isScalar() {
		return nil
	}
	if st == dt {
		return func(fr *frame) step { r := fr.regs; r[d] = r[a]; return stepNext }
	}
	if st.kind == skBool || dt.kind == skBool {
		return nil
	}
	switch dt.kind {
	case skSigned, skUnsigned:
		switch st.kind {
		case skSigned, skUnsigned:
			return intToInt(dt, d, a)
		case skFloat64:
			return f64ToInt(dt, d, a)
		case skFloat32:
			return f32ToInt(dt, d, a)
		}
	case skFloat64:
		switch st.kind {
		case skSigned:
			return func(fr *frame) step { r := fr.regs; r[d] = math.Float64bits(float64(int64(r[a]))); return stepNext }
		case skUnsigned:
			return func(fr *frame) step { r := fr.regs; r[d] = math.Float64bits(float64(r[a])); return stepNext }
		case skFloat32:
			return func(fr *frame) step {
				r := fr.regs
				r[d] = math.Float64bits(float64(math.Float32frombits(uint32(r[a]))))
				return stepNext
			}
		}
	case skFloat32:
		switch st.kind {
		case skSigned:
			return func(fr *frame) step {
				r := fr.regs
				r[d] = uint64(math.Float32bits(float32(int64(r[a]))))
				return stepNext
			}
		case skUnsigned:
			return func(fr *frame) step { r := fr.regs; r[d] = uint64(math.Float32bits(float32(r[a]))); return stepNext }
		case skFloat64:
			return func(fr *frame) step {
				r := fr.regs
				r[d] = uint64(math.Float32bits(float32(math.Float64frombits(r[a]))))
				return stepNext
			}
		}
	}
	return nil
}

// intToInt 整数互转：寄存器内已是源类型的符号 / 零扩展，按目标宽度重新规范化即得 Go 的转换结果。
func intToInt(dt scalarType, d, a int) instrStep {
	if dt.kind == skSigned {
		switch dt.bits {
		case 8:
			return normSigned[int8](d, a)
		case 16:
			return normSigned[int16](d, a)
		case 32:
			return normSigned[int32](d, a)
		}
	} else {
		switch dt.bits {
		case 8:
			return normUnsigned[uint8](d, a)
		case 16:
			return normUnsigned[uint16](d, a)
		case 32:
			return normUnsigned[uint32](d, a)
		}
	}
	// 64 位目标：位模式不变（int64 ↔ uint64 / 窄 → 宽的扩展已在寄存器里完成）
	return func(fr *frame) step { r := fr.regs; r[d] = r[a]; return stepNext }
}

func normSigned[T signedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(int64(T(r[a]))); return stepNext }
}

func normUnsigned[T unsignedInt](d, a int) instrStep {
	return func(fr *frame) step { r := fr.regs; r[d] = uint64(T(r[a])); return stepNext }
}

func f64ToInt(dt scalarType, d, a int) instrStep {
	if dt.kind == skSigned {
		switch dt.bits {
		case 8:
			return f64ToSigned[int8](d, a)
		case 16:
			return f64ToSigned[int16](d, a)
		case 32:
			return f64ToSigned[int32](d, a)
		}
		return f64ToSigned[int64](d, a)
	}
	switch dt.bits {
	case 8:
		return f64ToUnsigned[uint8](d, a)
	case 16:
		return f64ToUnsigned[uint16](d, a)
	case 32:
		return f64ToUnsigned[uint32](d, a)
	}
	return f64ToUnsigned[uint64](d, a)
}

func f32ToInt(dt scalarType, d, a int) instrStep {
	if dt.kind == skSigned {
		switch dt.bits {
		case 8:
			return f32ToSigned[int8](d, a)
		case 16:
			return f32ToSigned[int16](d, a)
		case 32:
			return f32ToSigned[int32](d, a)
		}
		return f32ToSigned[int64](d, a)
	}
	switch dt.bits {
	case 8:
		return f32ToUnsigned[uint8](d, a)
	case 16:
		return f32ToUnsigned[uint16](d, a)
	case 32:
		return f32ToUnsigned[uint32](d, a)
	}
	return f32ToUnsigned[uint64](d, a)
}

func f64ToSigned[T signedInt](d, a int) instrStep {
	return func(fr *frame) step {
		r := fr.regs
		r[d] = uint64(int64(T(math.Float64frombits(r[a]))))
		return stepNext
	}
}

func f64ToUnsigned[T unsignedInt](d, a int) instrStep {
	return func(fr *frame) step {
		r := fr.regs
		r[d] = uint64(T(math.Float64frombits(r[a])))
		return stepNext
	}
}

func f32ToSigned[T signedInt](d, a int) instrStep {
	return func(fr *frame) step {
		r := fr.regs
		r[d] = uint64(int64(T(math.Float32frombits(uint32(r[a])))))
		return stepNext
	}
}

func f32ToUnsigned[T unsignedInt](d, a int) instrStep {
	return func(fr *frame) step {
		r := fr.regs
		r[d] = uint64(T(math.Float32frombits(uint32(r[a]))))
		return stepNext
	}
}
