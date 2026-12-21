// 文件说明：inline.go — 小叶函数编译期内联（设计 D5）
//
// 用法
//
//	compileInlineLeaf(ce, instr, callee, d)：调用点的被调函数是「纯标量叶函数」时，把它的指令
//	直接编译进调用方（写调用方寄存器的暂存区），返回替代整个调用的单个 step；不满足条件返回 nil
//	同包调用：compilecall.go compileCall 的静态目标分支
//
// 调用架构
//
//	compileCall ──▶ staticTarget ──▶ compileInlineLeaf ──▶ inlinable？
//	                                      │ 是                      │ 否
//	                                      ▼                         ▼
//	                      形参拷入暂存寄存器 → 被调函数指令（scalarops 系列编译） → 结果拷出   调用路径（callStaticBits）
//
//	可内联的条件（全部满足）：
//	  - 单个基本块、无局部变量 / 自由变量 / defer；形参与唯一返回值都是标量寄存器类
//	  - 指令只有标量 BinOp / UnOp / Convert，且「纯且不会 panic」（pureNoPanic：无除法、移位、访存、调用）
//	  - 指令数不超过 inlineMaxInstrs
//	  - 被调函数里的常量只能以立即数出现（不给常量分配寄存器）
//	因为内联体既不会 panic 也没有循环 / 调用，取消轮询、帧深度、recover 语义都不受影响，
//	报错位置也不会因内联而改变。
//
//	暂存区：调用方帧尾部一段共享寄存器（lay.inlBase 起），同一函数内所有内联点共用——
//	内联体不嵌套调用，同一时刻只有一个内联点在执行。区域只在编译期（compiledFunc.compile）增长。
//
// 主要符号
//
//	compileInlineLeaf / inlinable / shiftedLayout

package interp

import (
	"golang.org/x/tools/go/ssa"
)

// inlineMaxInstrs 内联体指令数上限（含 Return）。
const inlineMaxInstrs = 24

// shiftedLayout 被调函数的寄存器布局平移 base 后的视图：值 → 暂存区里的寄存器；
// 不分配常量寄存器（常量只允许走立即数），没有对象槽位。
func shiftedLayout(cl *funcLayout, base int) *funcLayout {
	regs := make(map[ssa.Value]int, len(cl.regs))
	for v, r := range cl.regs {
		regs[v] = base + r
	}
	return &funcLayout{
		slots:     map[ssa.Value]int{},
		regs:      regs,
		constRegs: map[*ssa.Const]int{},
	}
}

// compileInlineLeaf 见文件头。d 是调用结果在调用方的寄存器号。
func compileInlineLeaf(ce *compileEnv, instr *ssa.Call, callee *ssa.Function, d int) instrStep {
	l := ce.lay()
	if l == nil || callee == nil || len(callee.Blocks) != 1 || callee.Recover != nil ||
		len(callee.FreeVars) != 0 || len(callee.Locals) != 0 || len(callee.Params) != len(instr.Call.Args) {
		return nil
	}
	body := callee.Blocks[0].Instrs
	if len(body) == 0 || len(body) > inlineMaxInstrs {
		return nil
	}
	ret, ok := body[len(body)-1].(*ssa.Return)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	res := callee.Signature.Results()
	if res.Len() != 1 || !scalarOf(res.At(0).Type()).isScalar() || scalarOf(res.At(0).Type()) != scalarOf(instr.Type()) {
		return nil
	}
	for _, ins := range body[:len(body)-1] {
		if !pureNoPanic(l, ins) {
			return nil
		}
	}
	// 实参：全部是与形参同一标量类的寄存器操作数
	srcs := make([]int, len(callee.Params))
	for i, p := range callee.Params {
		pt := scalarOf(p.Type())
		if !pt.isScalar() || scalarOf(instr.Call.Args[i].Type()) != pt {
			return nil
		}
		r, ok := l.operandReg(instr.Call.Args[i])
		if !ok {
			return nil
		}
		srcs[i] = r
	}
	// 被调函数的布局只借用「变量寄存器」部分（常量不分配寄存器）
	cl := buildLayout(callee)
	base := l.inlBase
	if base == 0 {
		base = l.nRegs
	}
	sl := shiftedLayout(cl, base)
	ice := &compileEnv{table: ce.table, layout: sl}
	steps := make([]instrStep, 0, len(body))
	// 形参拷入暂存区
	dsts := make([]int, len(callee.Params))
	for i := range callee.Params {
		pr := cl.paramRegs[i]
		if pr < 0 {
			return nil
		}
		dsts[i] = base + pr
	}
	steps = append(steps, copyRegs(dsts, srcs))
	for _, ins := range body[:len(body)-1] {
		var st instrStep
		switch x := ins.(type) {
		case *ssa.BinOp:
			st = compileScalarBinOp(ice, x)
		case *ssa.UnOp:
			st = compileScalarUnOp(ice, x)
		case *ssa.Convert:
			st = compileScalarConvert(ice, x)
		case *ssa.DebugRef:
			continue
		}
		if st == nil {
			return nil
		}
		steps = append(steps, st)
	}
	rr, ok := sl.operandReg(ret.Results[0])
	if !ok {
		return nil // 返回常量 / 非寄存器值：不内联
	}
	// 提交：暂存区增长到够用
	if need := base + cl.nVarRegs; need > l.nRegs {
		l.nRegs = need
	}
	if l.inlBase == 0 {
		l.inlBase = base
	}
	steps = append(steps, func(fr *frame) step { r := fr.regs; r[d] = r[rr]; return stepNext })
	return seq(steps)
}

// copyRegs 一次拷贝若干寄存器（形参传入）。
func copyRegs(dsts, srcs []int) instrStep {
	switch len(dsts) {
	case 0:
		return func(fr *frame) step { return stepNext }
	case 1:
		d0, s0 := dsts[0], srcs[0]
		return func(fr *frame) step { r := fr.regs; r[d0] = r[s0]; return stepNext }
	case 2:
		d0, s0, d1, s1 := dsts[0], srcs[0], dsts[1], srcs[1]
		return func(fr *frame) step { r := fr.regs; r[d0] = r[s0]; r[d1] = r[s1]; return stepNext }
	case 3:
		d0, s0, d1, s1, d2, s2 := dsts[0], srcs[0], dsts[1], srcs[1], dsts[2], srcs[2]
		return func(fr *frame) step {
			r := fr.regs
			r[d0], r[d1], r[d2] = r[s0], r[s1], r[s2]
			return stepNext
		}
	}
	return func(fr *frame) step {
		r := fr.regs
		for i := range dsts {
			r[dsts[i]] = r[srcs[i]]
		}
		return stepNext
	}
}

// seq 把若干 step 顺序合成一个（内联体内的 step 都不会 panic / 跳转，返回值恒为 stepNext）。
func seq(steps []instrStep) instrStep {
	switch len(steps) {
	case 1:
		return steps[0]
	case 2:
		a, b := steps[0], steps[1]
		return func(fr *frame) step { a(fr); b(fr); return stepNext }
	case 3:
		a, b, c := steps[0], steps[1], steps[2]
		return func(fr *frame) step { a(fr); b(fr); c(fr); return stepNext }
	case 4:
		a, b, c, e := steps[0], steps[1], steps[2], steps[3]
		return func(fr *frame) step { a(fr); b(fr); c(fr); e(fr); return stepNext }
	}
	return func(fr *frame) step {
		for _, st := range steps {
			st(fr)
		}
		return stepNext
	}
}
