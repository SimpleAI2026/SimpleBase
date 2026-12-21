// 文件说明：scalar.go — 标量表示类：寄存器位模式的规范化与装箱 / 拆箱
//
// 用法
//
//	scalarOf(t)：按静态类型判定标量类（bool / 整型 / uintptr / float32 / float64）
//	codecFor(t)：取该类型的装箱（uint64 → value.Value）与拆箱（value.Value → uint64）函数
//	同包调用：layout.go buildLayout（分配寄存器）；frame.go get / set（慢路径边界）；
//	  compilefast.go operandGetter（对象类指令读标量操作数时装箱）；compilecall.go / call.go（调用边界）
//
// 调用架构
//
//	标量值 ──寄存器 regs []uint64（位模式按静态类型规范化）──▶ 快路径指令直接运算
//	   │
//	   └─ 边界：未做快路径的指令（对象类实现）经 codec 装箱成 reflect 值 / 把结果拆回寄存器
//
// 位模式约定（design.md D2）：有符号数符号扩展到 64 位，无符号数零扩展，float32 存 Float32bits，
// float64 存 Float64bits，bool 存 0 / 1。窄整型每次写回重新规范化，回绕语义由静态类型决定。
// 命名类型（type Celsius float64）在寄存器里与基础类型一致，仅装箱时按静态类型转回。
//
// 主要符号
//
//	type scalarKind / scalarType
//	scalarOf(t types.Type) scalarType
//	type scalarCodec
//	codecFor(t types.Type) *scalarCodec
//	constBits(c *ssa.Const) (uint64, bool)

package interp

import (
	"go/types"
	"math"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// host64 为 false（32 位宿主）时 int / uint / uintptr 的反射宽度与 64 位寄存器假设不符，
// 关闭标量寄存器，全部走对象类（行为与引入寄存器前一致）。
const host64 = ^uint(0)>>63 == 1

type scalarKind uint8

const (
	skNone scalarKind = iota
	skBool
	skSigned
	skUnsigned
	skFloat32
	skFloat64
)

// scalarType 标量类：kind + 整型位宽（8/16/32/64；其余类别恒为 64 或忽略）。
type scalarType struct {
	kind scalarKind
	bits uint8
}

// scalarOf 按静态类型判定表示类。未类型化常量类型、字符串、复数、unsafe.Pointer
// 与全部复合类型都是对象类（skNone）。
func scalarOf(t types.Type) scalarType {
	if t == nil || !host64 {
		return scalarType{}
	}
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return scalarType{}
	}
	switch b.Kind() {
	case types.Bool:
		return scalarType{skBool, 8}
	case types.Int8:
		return scalarType{skSigned, 8}
	case types.Int16:
		return scalarType{skSigned, 16}
	case types.Int32:
		return scalarType{skSigned, 32}
	case types.Int64, types.Int:
		return scalarType{skSigned, 64}
	case types.Uint8:
		return scalarType{skUnsigned, 8}
	case types.Uint16:
		return scalarType{skUnsigned, 16}
	case types.Uint32:
		return scalarType{skUnsigned, 32}
	case types.Uint64, types.Uint, types.Uintptr:
		return scalarType{skUnsigned, 64}
	case types.Float32:
		return scalarType{skFloat32, 32}
	case types.Float64:
		return scalarType{skFloat64, 64}
	}
	return scalarType{}
}

func (s scalarType) isScalar() bool { return s.kind != skNone }

// scalarCodec 寄存器位模式 ↔ value.Value 的双向转换（按静态类型在编译期选定）。
type scalarCodec struct {
	st    scalarType
	box   func(uint64) value.Value
	unbox func(value.Value) uint64
}

// codecFor 构造类型 t 的转换器；t 不是标量类时返回 nil。
func codecFor(t types.Type) *scalarCodec {
	st := scalarOf(t)
	if !st.isScalar() {
		return nil
	}
	rt := typeChangeCached(t)
	c := &scalarCodec{st: st}
	switch st.kind {
	case skBool:
		c.unbox = func(v value.Value) uint64 {
			if v.Bool() {
				return 1
			}
			return 0
		}
		c.box = boolConverter(rt)
	case skSigned:
		conv := intConverter(rt)
		c.unbox = func(v value.Value) uint64 { return uint64(v.Int()) }
		c.box = func(b uint64) value.Value { return conv(int64(b)) }
	case skUnsigned:
		conv := uintConverter(rt)
		c.unbox = func(v value.Value) uint64 { return v.Uint() }
		c.box = func(b uint64) value.Value { return conv(b) }
	case skFloat32:
		conv := floatConverter(rt)
		c.unbox = func(v value.Value) uint64 { return uint64(math.Float32bits(float32(v.Float()))) }
		c.box = func(b uint64) value.Value { return conv(float64(math.Float32frombits(uint32(b)))) }
	case skFloat64:
		conv := floatConverter(rt)
		c.unbox = func(v value.Value) uint64 { return math.Float64bits(v.Float()) }
		c.box = func(b uint64) value.Value { return conv(math.Float64frombits(b)) }
	}
	return c
}

// boolConverter 同 intConverter：预声明 bool 走单例，命名 bool 类型保持类型标识。
func boolConverter(rt reflect.Type) func(uint64) value.Value {
	if rt.PkgPath() == "" && rt.Kind() == reflect.Bool {
		return func(b uint64) value.Value { return boolValue(b != 0) }
	}
	return func(b uint64) value.Value {
		return value.RValue{Value: reflect.ValueOf(b != 0).Convert(rt)}
	}
}

// constBits 求标量常量的寄存器位模式；非标量类常量返回 ok=false。
func constBits(c *ssa.Const) (uint64, bool) {
	if c == nil || c.IsNil() {
		return 0, false
	}
	codec := codecFor(c.Type())
	if codec == nil {
		return 0, false
	}
	return codec.unbox(constValue(c)), true
}

// immOperand 把常量操作数取为立即数位模式（标量常量才有）。
func immOperand(v ssa.Value) (uint64, bool) {
	c, ok := v.(*ssa.Const)
	if !ok {
		return 0, false
	}
	return constBits(c)
}
