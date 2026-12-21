// 文件说明：compilestr.go — 字符串二元运算与 len/cap 内建的快路径（accelerate-gofunction-interpreter 任务 5.1/5.2）
//
// 用法
//
//	compileStringBinOp(ce, instr) instrStep    // 字符串 + 与六种比较；不适用返回 nil
//	compileLenCap(ce, instr, name) instrStep   // len / cap 且结果是 int 寄存器；不适用返回 nil
//
// 调用架构
//
//	[上游] compilefast.go（compileBinOp）、compilecall.go（Builtin 分支）
//	         │ 调用
//	         ▼
//	[本文件] gofunction/internal/interp/compilestr.go
//	         │ 依赖
//	         ▼
//	[下游] compilemap.go（fastKindOf / stringReader）、scalar.go、gofunction/value
//
// 为什么不是完整的 strs 寄存器类（偏离 design.md D8 的说明见 tasks.md 5.1）：
// 字符串在 env 里以 value.RValue 存放，慢在「经 fmt.Sprint 取字符串 + 经 convSlow 装箱」而不是存放位置；
// 本文件用 reflect.Value.String() 直接取串、结果直接装箱，去掉两处多余分配，
// 并把比较结果写进 bool 寄存器，不改动寄存器分类、Phi 搬运、调用 ABI 等全局约定。
//
// 主要符号
//
//	compileStringBinOp(ce *compileEnv, instr *ssa.BinOp) instrStep
//	compileLenCap(ce *compileEnv, instr *ssa.Call, name string) instrStep
//	stringOperand(l *funcLayout, v ssa.Value) func(*frame) string

package interp

import (
	"go/constant"
	"go/token"
	"go/types"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// stringOperand 字符串操作数读取器：字符串常量直接返回预先取好的值，其余经 reflect 取串（不分配）。
func stringOperand(l *funcLayout, v ssa.Value) func(*frame) string {
	if c, ok := v.(*ssa.Const); ok && c.Value != nil && c.Value.Kind() == constant.String {
		s := constant.StringVal(c.Value)
		return func(*frame) string { return s }
	}
	g := operandGetter(l, v)
	return func(fr *frame) string { return g(fr).RValue().String() }
}

func isStringType(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.String
}

// compileStringBinOp 字符串 `+`（结果恰为 string 类型、落对象槽位）与比较（结果落 bool 寄存器）。
// 命名字符串类型的 `+` 结果需要保持该命名类型，交回通用 binop。
func compileStringBinOp(ce *compileEnv, instr *ssa.BinOp) instrStep {
	l := ce.lay()
	if l == nil || !isStringType(instr.X.Type()) || !isStringType(instr.Y.Type()) {
		return nil
	}
	gx := stringOperand(l, instr.X)
	gy := stringOperand(l, instr.Y)
	switch instr.Op {
	case token.ADD:
		if fastKindOf(instr.Type()) != fkString {
			return nil
		}
		s, ok := trySlot(l, instr)
		if !ok {
			return nil
		}
		return func(fr *frame) step {
			fr.env[s] = value.RValue{Value: reflect.ValueOf(gx(fr) + gy(fr))}
			return stepNext
		}
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		d, ok := l.regOf(instr)
		if !ok {
			return nil
		}
		switch instr.Op {
		case token.EQL:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) == gy(fr)); return stepNext }
		case token.NEQ:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) != gy(fr)); return stepNext }
		case token.LSS:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) < gy(fr)); return stepNext }
		case token.LEQ:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) <= gy(fr)); return stepNext }
		case token.GTR:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) > gy(fr)); return stepNext }
		default:
			return func(fr *frame) step { fr.regs[d] = b2u(gx(fr) >= gy(fr)); return stepNext }
		}
	}
	return nil
}

// compileLenCap `len(x)` / `cap(x)`（x 为字符串 / 切片 / 数组 / map / chan / 指向数组的指针）：
// 结果是 int 寄存器时直接取 reflect 长度写寄存器，不经通用调用（语义与 callBuiltin 一致）。
func compileLenCap(ce *compileEnv, instr *ssa.Call, name string) instrStep {
	l := ce.lay()
	cc := instr.Common()
	if l == nil || len(cc.Args) != 1 {
		return nil
	}
	d, ok := l.regOf(instr)
	if !ok {
		return nil
	}
	ga := operandGetter(l, cc.Args[0])
	if name == "cap" {
		return func(fr *frame) step {
			fr.regs[d] = uint64(int64(ga(fr).RValue().Cap()))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.regs[d] = uint64(int64(ga(fr).RValue().Len()))
		return stepNext
	}
}
