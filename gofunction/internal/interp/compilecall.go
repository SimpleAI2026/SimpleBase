// 文件说明：compilecall.go — 调用点与闭包创建点的编译期预绑定
//
// 用法
//
//	compileCall(ce, instr)：把 ssa.Call 编译为预绑定闭包（静态被调函数 / 宿主函数 / 内置函数 / 动态函数值）
//	compileMakeClosure(ce, instr)：把 ssa.MakeClosure 编译为预绑定闭包
//	同包调用：compileInstr() → compile.go；callStatic() / callCF() / callDynamic() → call.go
//
// 调用架构
//
//	compile.go compileInstr
//	         │
//	         ▼
//	[本文件] compilecall.go：编译期解析被调函数（*compiledFunc / reflect.Value / *ssa.Builtin），
//	         │              并把实参读取器、结果槽位固化进闭包；运行期不再查 layout / funcCache /
//	         │              externalFunction / constCache 等表
//	         ▼
//	call.go callStatic / callExternalHost / callBuiltin / callDynamic
//
// 主要符号
//
//	compileCall(ce *compileEnv, instr *ssa.Call) instrStep
//	compileMakeClosure(ce *compileEnv, instr *ssa.MakeClosure) instrStep
//	(cf *compiledFunc) reflectFuncType() reflect.Type

package interp

import (
	"go/types"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// argGetters 把调用实参解析为读取器（槽位 / 常量 / 慢路径；标量实参装箱）。
func argGetters(l *funcLayout, args []ssa.Value) []func(fr *frame) value.Value {
	gs := make([]func(fr *frame) value.Value, len(args))
	for i, a := range args {
		gs[i] = operandGetter(l, a)
	}
	return gs
}

// retTarget 多返回值调用里第 i 个结果的落点（调用方帧内）。
type retTarget struct {
	kind  uint8        // retSkip / retReg / retSlot
	idx   int          // retReg：寄存器号；retSlot：对象槽位
	codec *scalarCodec // retReg：拆箱（边界路径用）
}

const (
	retSkip uint8 = iota // 该结果无人使用
	retReg
	retSlot
)

// tupleSource 产出元组结果的指令（多返回值 Call、comma-ok 的 Lookup 等）。
type tupleSource interface {
	ssa.Value
	ssa.Instruction
}

// tupleTargets 元组结果的落点：指令的全部使用者都是同块内的 Extract（忽略调试引用）、
// 且每个 Extract 都有寄存器或槽位时返回各下标的落点与这些 Extract；否则返回 nil。
func tupleTargets(l *funcLayout, instr tupleSource) ([]retTarget, []*ssa.Extract) {
	tt, ok := instr.Type().(*types.Tuple)
	if !ok || tt.Len() < 2 || l == nil {
		return nil, nil
	}
	refs := instr.Referrers()
	if refs == nil {
		return nil, nil
	}
	dsts := make([]retTarget, tt.Len())
	var exs []*ssa.Extract
	for _, r := range *refs {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		ex, ok := r.(*ssa.Extract)
		if !ok || ex.Block() != instr.Block() || ex.Index >= len(dsts) || dsts[ex.Index].kind != retSkip {
			return nil, nil
		}
		if reg, ok := l.regOf(ex); ok {
			dsts[ex.Index] = retTarget{kind: retReg, idx: reg, codec: l.regCodec[reg]}
		} else if sl, ok := trySlot(l, ex); ok {
			dsts[ex.Index] = retTarget{kind: retSlot, idx: sl}
		} else {
			return nil, nil
		}
		exs = append(exs, ex)
	}
	if len(exs) == 0 {
		return nil, nil
	}
	return dsts, exs
}

// staticCallable 判断 fn 能否走静态调用：有函数体、参数个数与实参一致、无自由变量。
func staticCallable(fn *ssa.Function, nargs int) bool {
	return len(fn.Blocks) > 0 && len(fn.Params) == nargs && len(fn.FreeVars) == 0
}

// staticArg 静态调用的一个实参：对象类经读取器写被调帧槽位，
// 标量类直接把调用方寄存器拷到被调帧寄存器（不装箱）。
type staticArg struct {
	obj func(fr *frame) value.Value // 对象类实参读取器；标量类为 nil
	src int                         // 标量类：调用方寄存器（变量或常量寄存器）
	dst int                         // 被调帧目标：对象类 = env 槽位，标量类 = 寄存器
}

// staticArgs 为静态被调函数 fn 构造实参规格。目标编号依赖布局约定：
// 参数最先分配，对象类参数占 env 槽位 0.. 、标量类参数占寄存器 0.. ，各自按出现顺序递增
// （buildLayout 保证，compiledFunc.compile 里有断言）。实参与形参的表示类不一致
// （接口 / 具体类型之类，SSA 通常已显式转换）或实参不是寄存器操作数时返回 ok=false，
// 调用方改走装箱的边界路径。
func staticArgs(l *funcLayout, fn *ssa.Function, args []ssa.Value) ([]staticArg, bool) {
	pts := make([]types.Type, len(fn.Params))
	for i, p := range fn.Params {
		pts[i] = p.Type()
	}
	return staticArgsOf(l, pts, args)
}

// staticArgsOf 按形参静态类型构造实参规格（闭包调用点只知道签名，不知道被调函数）。
func staticArgsOf(l *funcLayout, params []types.Type, args []ssa.Value) ([]staticArg, bool) {
	if len(params) != len(args) {
		return nil, false
	}
	out := make([]staticArg, len(args))
	nObj, nReg := 0, 0
	for i, a := range args {
		pst := scalarOf(params[i])
		ast := scalarOf(a.Type())
		if pst.isScalar() {
			src, ok := l.operandReg(a)
			if !ok || ast != pst {
				return nil, false
			}
			out[i] = staticArg{src: src, dst: nReg}
			nReg++
			continue
		}
		if ast.isScalar() {
			return nil, false
		}
		out[i] = staticArg{obj: operandGetter(l, a), dst: nObj}
		nObj++
	}
	return out, true
}

// compileCall 编译调用指令。
//
// 预绑定的静态目标（运行期零查表）：
//   - 有函数体的 *ssa.Function（含脚本方法）→ 静态调用：实参直写被调帧槽位 / 寄存器，
//     单个标量返回值经寄存器通道直接回到调用方寄存器（不装箱）
//   - 宿主外部函数（无函数体、无接收者）→ 编译期取出 reflect.Value
//   - 已导入 SSA 包中的同名函数 → 静态调用
//   - *ssa.Builtin → callBuiltin
//
// 动态函数值（闭包变量、接口方法等）仅预解析被调值与实参读取器，
// 调用仍经 callDynamic 边界路径。宿主方法（无函数体、有接收者）、invoke 模式
// 与「结果为标量的非静态调用」保留运行期路径，走原 runCall（经 fr.get / fr.set 装箱）。
func compileCall(ce *compileEnv, instr *ssa.Call) instrStep {
	legacy := func(fr *frame) step { return runCall(fr, instr) }
	l := ce.lay()
	cc := instr.Common()
	if l == nil || ce.table == nil || cc.IsInvoke() {
		return legacy
	}
	s, hasSlot := trySlot(l, instr)
	d, hasReg := l.regOf(instr)
	if !hasSlot && !hasReg {
		return legacy
	}
	pos := cc.Pos()

	// 多返回值调用：全部结果经 Extract 取用时，被调函数直接把结果写进这里解析好的落点，
	// 对应的 Extract 指令不再生成 step（见 compileBlock）。
	dsts, exs := tupleTargets(l, instr)
	fuse := func(st instrStep) instrStep {
		ce.markExtractsFused(exs)
		return st
	}

	// staticTarget 把静态被调函数 callee 绑定成调用闭包；无法静态绑定时返回 nil。
	staticTarget := func(callee *ssa.Function) instrStep {
		if !staticCallable(callee, len(cc.Args)) {
			return nil
		}
		args, ok := staticArgs(l, callee, cc.Args)
		if !ok {
			return nil
		}
		cf := ce.table.get(callee)
		if dsts != nil {
			if res := callee.Signature.Results(); res.Len() == len(dsts) {
				return fuse(func(fr *frame) step {
					callStaticTuple(fr, cf, args, dsts)
					return stepNext
				})
			}
			return nil
		}
		if hasReg {
			res := callee.Signature.Results()
			if res.Len() != 1 || scalarOf(res.At(0).Type()) != scalarOf(instr.Type()) {
				return nil
			}
			if st := compileInlineLeaf(ce, instr, callee, d); st != nil {
				return st // 纯标量叶函数：内联进调用方（inline.go）
			}
			return func(fr *frame) step {
				fr.regs[d] = callStaticBits(fr, cf, args)
				return stepNext
			}
		}
		return func(fr *frame) step {
			fr.env[s] = callStatic(fr, cf, args)
			return stepNext
		}
	}

	switch fun := cc.Value.(type) {
	case *ssa.Function:
		if len(fun.Blocks) > 0 {
			if st := staticTarget(fun); st != nil {
				return st
			}
			return legacy
		}
		// 无函数体：宿主函数 / 其他 SSA 包同名函数 / 宿主方法
		if cc.Signature().Recv() == nil && dsts == nil {
			// 常见签名直调（compilehost.go）；标量结果（落寄存器）也走这里
			if ext := externalFunctionOf(ce.table.imp, fun); ext != nil {
				if st := compileHostSig(ce, instr, *ext); st != nil {
					return st
				}
			}
		}
		if cc.Signature().Recv() != nil || !hasSlot {
			return legacy
		}
		if ext := externalFunctionOf(ce.table.imp, fun); ext != nil {
			gs := argGetters(l, cc.Args)
			rv := *ext
			if dsts != nil {
				return fuse(func(fr *frame) step {
					args := make([]value.Value, len(gs))
					for i, g := range gs {
						args[i] = g(fr)
					}
					distributeTuple(fr, callExternalHost(rv, args, fr.host()), dsts)
					return stepNext
				})
			}
			return func(fr *frame) step {
				args := make([]value.Value, len(gs))
				for i, g := range gs {
					args[i] = g(fr)
				}
				fr.env[s] = callExternalHost(rv, args, fr.host())
				return stepNext
			}
		}
		if imp := importedFunctionOf(ce.table.imp, fun); imp != nil && imp != fun {
			if st := staticTarget(imp); st != nil {
				return st
			}
		}
		return legacy
	case *ssa.Builtin:
		if cc.Signature().Recv() == nil && hasReg && (fun.Name() == "len" || fun.Name() == "cap") {
			if st := compileLenCap(ce, instr, fun.Name()); st != nil {
				return st // len / cap 直接写 int 寄存器（compilestr.go）
			}
		}
		if cc.Signature().Recv() != nil || !hasSlot {
			return legacy
		}
		gs := argGetters(l, cc.Args)
		return func(fr *frame) step {
			args := make([]value.Value, len(gs))
			for i, g := range gs {
				args[i] = g(fr)
			}
			fr.env[s] = callBuiltin(fr, pos, fun, args)
			return stepNext
		}
	}

	// 动态函数值：被调值读取器预解析；值是脚本闭包时直调（不经 reflect），其余走边界路径
	if cc.Signature().Recv() != nil || (!hasSlot && !hasReg) {
		return legacy
	}
	gs := argGetters(l, cc.Args)
	gf := operandGetter(l, cc.Value)
	sig := cc.Signature()
	pts := make([]types.Type, sig.Params().Len())
	for i := range pts {
		pts[i] = sig.Params().At(i).Type()
	}
	sargs, direct := staticArgsOf(l, pts, cc.Args)
	if hasReg {
		res := sig.Results()
		if res.Len() != 1 || scalarOf(res.At(0).Type()) != scalarOf(instr.Type()) {
			direct = false
		}
	}
	codec := (*scalarCodec)(nil)
	if hasReg {
		codec = l.regCodec[d]
	}
	if dsts != nil {
		sres := sig.Results()
		return fuse(func(fr *frame) step {
			fv := gf(fr)
			if direct && sres.Len() == len(dsts) {
				if sc, ok := fv.(*scriptClosure); ok && sc.direct {
					callClosureTuple(fr, sc, sargs, dsts)
					return stepNext
				}
			}
			args := make([]value.Value, len(gs))
			for i, g := range gs {
				args[i] = g(fr)
			}
			distributeTuple(fr, callDynamic(fr, pos, fv.Interface(), args), dsts)
			return stepNext
		})
	}
	return func(fr *frame) step {
		fv := gf(fr)
		if direct {
			if sc, ok := fv.(*scriptClosure); ok && sc.direct {
				if hasReg {
					fr.regs[d] = callClosureBits(fr, sc, sargs)
				} else {
					fr.env[s] = callClosure(fr, sc, sargs)
				}
				return stepNext
			}
		}
		args := make([]value.Value, len(gs))
		for i, g := range gs {
			args[i] = g(fr)
		}
		res := callDynamic(fr, pos, fv.Interface(), args)
		if hasReg {
			fr.regs[d] = codec.unbox(res)
		} else {
			fr.env[s] = res
		}
		return stepNext
	}
}

// compileMakeClosure 编译闭包创建：被调函数的编译产物与绑定值读取器
// 在编译期解析，运行期只做绑定单元分配与 reflect.MakeFunc。
func compileMakeClosure(ce *compileEnv, instr *ssa.MakeClosure) instrStep {
	legacy := func(fr *frame) step { return runMakeClosure(fr, instr) }
	l := ce.lay()
	fn, isFn := instr.Fn.(*ssa.Function)
	if l == nil || ce.table == nil || !isFn {
		return legacy
	}
	s, ok := trySlot(l, instr)
	if !ok {
		return legacy
	}
	cf := ce.table.get(fn)
	gs := argGetters(l, instr.Bindings)
	return func(fr *frame) step {
		env := make([]*value.Value, len(gs))
		for i, g := range gs {
			cell := new(value.Value)
			*cell = g(fr)
			env[i] = cell
		}
		fr.env[s] = fr.makeFuncCF(cf, env)
		return stepNext
	}
}

// reflectFuncType 函数签名对应的反射函数类型（含接收者作首参），
// 首次使用时计算一次并缓存在只读编译产物上。
func (cf *compiledFunc) reflectFuncType() reflect.Type {
	cf.ftOnce.Do(func() {
		sig := cf.fn.Signature
		nIn := sig.Params().Len()
		if sig.Recv() != nil {
			nIn++
		}
		in := make([]reflect.Type, 0, nIn)
		if sig.Recv() != nil {
			in = append(in, typeChange(sig.Recv().Type()))
		}
		for i := 0; i < sig.Params().Len(); i++ {
			in = append(in, typeChange(sig.Params().At(i).Type()))
		}
		out := make([]reflect.Type, 0, sig.Results().Len())
		for i := 0; i < sig.Results().Len(); i++ {
			out = append(out, typeChange(sig.Results().At(i).Type()))
		}
		cf.ftype = reflect.FuncOf(in, out, sig.Variadic())
	})
	return cf.ftype
}
