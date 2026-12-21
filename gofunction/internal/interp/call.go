// 文件说明：call.go — gofunction/internal/interp 的内部实现（callExternal、call 等）
//
// 用法
//
//	同包调用：zero() → eval.go, instruction.go 等；callSSA() → frame.go, program.go；callExternal() → eval.go
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/call.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/value
//	[同包] compile.go, eval.go, executor.go, frame.go, gofunction.go 等 13 个
//	[关键引用] zero() ← eval.go, instruction.go, program.go
//
// 主要符号
//
//	callExternal(fn reflect.Value, args []value.Value) value.Value
//	call(caller *frame, callpos token.Pos, fn interface{}, args []value.Value) ...
//	getFrameCF(caller *frame, cf *compiledFunc) *frame（帧栈压栈，见 stack.go）
//	getFrameFromPool(caller *frame, fn *ssa.Function) *frame
//	putFrameToPool(fr *frame)
//	callSSA(caller *frame, fn *ssa.Function, args []value.Value, env []*value.Value) ...
//	... 另有 3 个顶层符号

package interp

import (
	"fmt"
	"go/token"
	"go/types"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// callExternal 调用宿主函数（通过反射）。
// B3：参数类型恰好可赋值（绝大多数调用——脚本与宿主签名一致）时
// 跳过逐参 Convert 反射拷贝，直接传 RValue；仅不匹配时走 Convert。
func callExternal(fn reflect.Value, args []value.Value) value.Value {
	return callExternalHost(fn, args, nil)
}

// callExternalHost 与 callExternal 相同，但会把 host 注入到首形参为
// hostHostType 的函数。h 为 nil 时等价于 callExternal。
func callExternalHost(fn reflect.Value, args []value.Value, h any) value.Value {
	if !fn.IsValid() || fn.Kind() != reflect.Func {
		panic(fmt.Sprintf("callExternal: not a function: %s", fn.String()))
	}
	// 声明签名不含宿主绑定首参（见 packages.hostedFuncObj）：实现需要
	// 首参 host.Host，脚本按声明签名传参。此处补齐首参；绑定未注入时
	// 传 nil 接口，由实现返回 ErrHostUnavailable。
	if takesHost(fn.Type()) {
		args = append([]value.Value{hostArg(h)}, args...)
	}
	fnType := fn.Type()
	numIn := fnType.NumIn()
	isVariadic := fnType.IsVariadic()
	if isVariadic {
		numIn--
	}
	if len(args) < numIn {
		panic(fmt.Sprintf("callExternal %s: got %d args, want %d", fnType, len(args), fnType.NumIn()))
	}
	// B3 快路径：定参全可赋值且非变参时免去逐参类型检查
	if !isVariadic && len(args) == numIn {
		fast := true
		for i := 0; i < numIn; i++ {
			if !args[i].RValue().Type().AssignableTo(fnType.In(i)) {
				fast = false
				break
			}
		}
		if fast {
			if numIn == 0 {
				return value.Package(fn.Call(nil))
			}
			in := make([]reflect.Value, numIn)
			for i := 0; i < numIn; i++ {
				in[i] = args[i].RValue()
			}
			return value.Package(fn.Call(in))
		}
	}
	in := make([]reflect.Value, numIn)
	for i := 0; i < numIn; i++ {
		in[i] = args[i].RValue().Convert(fnType.In(i))
	}
	if isVariadic {
		variadicType := fnType.In(numIn).Elem()
		if len(args) == numIn+1 && args[numIn].Kind() == reflect.Slice {
			variadicArgs := args[numIn]
			variadicLen := variadicArgs.Len()
			for i := 0; i < variadicLen; i++ {
				in = append(in, variadicArgs.Index(i).RValue().Convert(variadicType))
			}
		} else {
			for i := numIn; i < len(args); i++ {
				in = append(in, args[i].RValue().Convert(variadicType))
			}
		}
	}
	out := fn.Call(in)
	return value.Package(out)
}

// hostArg 返回首参的反射值：绑定存在时为其接口值，否则为带正确类型的 nil。
// 必须用接口类型的 reflect.Value（reflect.ValueOf(hh) 得到的是具体类型，
// AssignableTo(host.Host) 为 false 后会走 Convert，而接口不可 Convert）。
func hostArg(h any) value.Value {
	var hh host.Host
	if v, ok := h.(host.Host); ok {
		hh = v
	}
	return value.RValue{Value: reflect.ValueOf(&hh).Elem()}
}

// hostIfaceType 是 host.Host 的反射类型，用于识别需要注入绑定的宿主函数。
var hostIfaceType = reflect.TypeOf((*host.Host)(nil)).Elem()

// takesHostCache 缓存「函数类型是否需要注入 host」的判定结果，
// 避免热路径上每次调用都做 NumIn/Implements 反射检查。
var takesHostCache sync.Map // reflect.Type -> bool

// takesHost 判断 fn 的第 0 个形参是否为 host.Host。
func takesHost(fnType reflect.Type) bool {
	if v, ok := takesHostCache.Load(fnType); ok {
		return v.(bool)
	}
	ok := fnType.NumIn() > 0 && fnType.In(0) == hostIfaceType
	takesHostCache.Store(fnType, ok)
	return ok
}

// call 函数调用（分发到 ssa 函数 / 内置函数 / 外部函数）
func call(caller *frame, callpos token.Pos, fn interface{}, args []value.Value) value.Value {
	switch fun := fn.(type) {
	case *ssa.Function:
		if fun == nil {
			panic("call of nil function") // nil of func type
		}
		return callSSA(caller, fun, args, nil)
	case *ssa.Builtin:
		return callBuiltin(caller, callpos, fun, args)
	case *value.ExternalValue:
		return callExternalHost(fun.Object.Value, args, caller.host())
	case reflect.Value:
		return callExternalHost(fun, args, caller.host())
	case ssa.Value:
		// 动态函数值（存于槽位/全局/常量等），统一走 fr.get 取值
		return callDynamic(caller, callpos, caller.get(fun).Interface(), args)
	default:
		rv := reflect.ValueOf(fun)
		if rv.Kind() == reflect.Interface {
			rv = rv.Elem()
		}
		return callExternalHost(rv, args, caller.host())
	}
}

// callDynamic 动态函数值调用：f 为已取出的函数值（reflect.Value 为宿主函数，
// 其余按 call 的类型分发）。编译期预解析了被调值读取器的调用点直达此处。
func callDynamic(caller *frame, callpos token.Pos, f interface{}, args []value.Value) value.Value {
	if rv, ok := f.(reflect.Value); ok {
		return callExternalHost(rv, args, caller.host())
	}
	return call(caller, callpos, f, args)
}

// host 返回本次调用的宿主数据绑定；未注入时为 nil。
func (fr *frame) host() any {
	if fr == nil || fr.context == nil {
		return nil
	}
	return fr.context.Host
}

// getFrameFromPool 压入 fn 的调用帧（按 SSA 函数解析编译产物，仅供测试与
// 非热路径；调用点已预绑定 compiledFunc 的走 getFrameCF）。
func getFrameFromPool(caller *frame, fn *ssa.Function) *frame {
	cf := caller.program.funcOf(fn)
	cf.ready()
	return getFrameCF(caller, cf)
}

// getFrameCF 在 caller 所属执行入口的栈上压入 cf 的调用帧，cf 必须已 ready。
// caller 没有栈（测试手工构造的帧）时挂一条私有栈，不归池。
func getFrameCF(caller *frame, cf *compiledFunc) *frame {
	caller.context.pollCancel() // 脚本函数调用入口：取消轮询点（覆盖无循环的递归）
	st := caller.stack
	if st == nil {
		st = newExecStack()
		caller.stack = st
	}
	return st.push(caller, cf)
}

// putFrameToPool 弹出栈顶帧。调用方须确保之后不再访问该 frame
// （返回值 fr.result 已在弹出前取走）。
func putFrameToPool(fr *frame) {
	fr.stack.pop(fr)
}

// callSSA 调用脚本内函数
func callSSA(caller *frame, fn *ssa.Function, args []value.Value, env []*value.Value) value.Value {
	// 外部函数（无函数体，来自宿主注册包）：从注册表查找实现并调用
	if len(fn.Blocks) == 0 {
		if ext := caller.program.externalFunction(fn); ext != nil {
			return callExternalHost(*ext, args, caller.host())
		}
		if imported := caller.program.importedFunction(fn); imported != nil && imported != fn {
			return callSSA(caller, imported, args, env)
		}
		panic(fmt.Sprintf("no implementation for external function %s", fn.String()))
	}
	return callCF(caller, caller.program.funcOf(fn), args, env)
}

// callCF 以已解析的编译产物调用脚本函数（动态调用 / 闭包边界路径）。
func callCF(caller *frame, cf *compiledFunc, args []value.Value, env []*value.Value) value.Value {
	cf.ready()
	fn, lay := cf.fn, cf.layout
	fr := getFrameCF(caller, cf)
	fr.block = fn.Blocks[0]
	// 入口基本块作为 prevBlock，保证首个 phi 能从入口边取值
	fr.prevBlock = fn.Blocks[0]
	// 局部变量：SSA 中 Locals 均为 *T（Alloc），槽位存放 ptr 值
	// （reflect.New 产物），读写经 Elem() 共享 —— 指针语义天然保留
	for i := range fn.Locals {
		fr.env[lay.localSlots[i]] = lay.localTypes[i].zero()
	}
	for i := range fn.Params {
		if i >= len(args) {
			panic(fmt.Sprintf("call %s: missing argument %d", fn.String(), i))
		}
		if r := lay.paramRegs[i]; r >= 0 {
			fr.regs[r] = lay.regCodec[r].unbox(args[i]) // 标量参数：边界拆箱进寄存器
		} else {
			fr.env[lay.paramSlots[i]] = args[i]
		}
	}
	for i, fv := range fn.FreeVars {
		if i >= len(env) {
			panic(fmt.Sprintf("call %s: missing free var %s", fn.String(), fv.Name()))
		}
		fr.env[lay.freeVarSlots[i]] = *env[i]
	}
	// 与 x/tools SSA interp 一致：panic 恢复后可能进入 Recover 块，需再次执行
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	result := fr.result
	if fr.rscalar {
		result = cf.retCodec.box(fr.rbits) // 标量返回值：边界装箱
	}
	putFrameToPool(fr)
	return result
}

// enterStatic 静态调用点：压入被调帧并写入实参。被调函数在编译期已解析为 cf
// （有函数体、无自由变量、参数个数一致），对象类实参经预解析读取器写 env 槽位，
// 标量实参寄存器直拷，省去实参切片与 callSSA 的运行期查表。
func enterStatic(caller *frame, cf *compiledFunc, args []staticArg) *frame {
	return enterFrame(caller, cf, nil, args)
}

// enterClosure 闭包调用点：同 enterStatic，另把闭包捕获的绑定单元写入自由变量槽位。
func enterClosure(caller *frame, sc *scriptClosure, args []staticArg) *frame {
	return enterFrame(caller, sc.cf, sc.env, args)
}

func enterFrame(caller *frame, cf *compiledFunc, env []*value.Value, args []staticArg) *frame {
	cf.ready()
	fn, lay := cf.fn, cf.layout
	fr := getFrameCF(caller, cf)
	fr.block = fn.Blocks[0]
	fr.prevBlock = fn.Blocks[0]
	for i := range fn.Locals {
		fr.env[lay.localSlots[i]] = lay.localTypes[i].zero()
	}
	for i := range args {
		a := &args[i]
		if a.obj != nil {
			fr.env[a.dst] = a.obj(caller)
		} else {
			fr.regs[a.dst] = caller.regs[a.src]
		}
	}
	for i := range env {
		fr.env[lay.freeVarSlots[i]] = *env[i]
	}
	return fr
}

// callStatic 静态调用，返回装箱的结果（对象类 / 无返回值 / 多返回值元组）。
func callStatic(caller *frame, cf *compiledFunc, args []staticArg) value.Value {
	fr := enterStatic(caller, cf, args)
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	result := fr.result
	if fr.rscalar {
		result = cf.retCodec.box(fr.rbits)
	}
	putFrameToPool(fr)
	return result
}

// callClosure 脚本内直调闭包，返回装箱的结果（对象类 / 无返回值 / 多返回值元组）。
func callClosure(caller *frame, sc *scriptClosure, args []staticArg) value.Value {
	fr := enterClosure(caller, sc, args)
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	result := fr.result
	if fr.rscalar {
		result = sc.cf.retCodec.box(fr.rbits)
	}
	putFrameToPool(fr)
	return result
}

// callClosureBits 脚本内直调闭包，单个标量返回值以寄存器位模式返回。
func callClosureBits(caller *frame, sc *scriptClosure, args []staticArg) uint64 {
	fr := enterClosure(caller, sc, args)
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	bits := fr.rbits
	putFrameToPool(fr)
	return bits
}

// callStaticTuple 静态调用多返回值函数：结果由被调函数的 Return 直接写进 dsts 指向的
// 调用方寄存器 / 槽位（retDst），不构造元组。
func callStaticTuple(caller *frame, cf *compiledFunc, args []staticArg, dsts []retTarget) {
	fr := enterStatic(caller, cf, args)
	fr.retDst = dsts
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	putFrameToPool(fr)
}

// callClosureTuple 同 callStaticTuple，被调者是脚本闭包。
func callClosureTuple(caller *frame, sc *scriptClosure, args []staticArg, dsts []retTarget) {
	fr := enterClosure(caller, sc, args)
	fr.retDst = dsts
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	putFrameToPool(fr)
}

// distributeTuple 把装箱的多返回值元组按 dsts 拆进调用方寄存器 / 槽位
// （宿主函数、非闭包函数值等无法让被调者直写的边界路径用；语义同原 Extract）。
func distributeTuple(fr *frame, tuple value.Value, dsts []retTarget) {
	for i := range dsts {
		t := &dsts[i]
		if t.kind == retSkip {
			continue
		}
		item := tuple.Index(i)
		v := item
		if u, ok := item.Interface().(value.Value); ok {
			v = u
		}
		if t.kind == retReg {
			fr.regs[t.idx] = t.codec.unbox(v)
		} else {
			fr.env[t.idx] = v
		}
	}
}

// callStaticBits 静态调用，单个标量返回值以寄存器位模式直接返回（不装箱）。
func callStaticBits(caller *frame, cf *compiledFunc, args []staticArg) uint64 {
	fr := enterStatic(caller, cf, args)
	for fr.block != nil {
		runFrameCompiled(fr)
	}
	bits := fr.rbits
	putFrameToPool(fr)
	return bits
}

// callBuiltin 调用内置函数
func callBuiltin(caller *frame, callPos token.Pos, fn *ssa.Builtin, args []value.Value) value.Value {
	switch fn.Name() {
	case "append":
		slice := args[0].RValue()
		if slice.Kind() == reflect.Ptr {
			slice = slice.Elem()
		}
		if len(args) == 1 {
			return value.RValue{Value: slice}
		}
		// 快路径：append(s, xs...)，xs 是同一切片类型的非 nil 切片 —— 一次 AppendSlice 完成
		// （SSA 把变参打包成切片传入；省去逐元素拆包的 []reflect.Value）
		if len(args) == 2 && slice.Kind() == reflect.Slice {
			if a1 := args[1]; a1 != nil && a1.IsValid() && !a1.IsNil() {
				if rv := a1.RValue(); rv.Kind() == reflect.Slice && rv.Type() == slice.Type() {
					return value.RValue{Value: reflect.AppendSlice(slice, rv)}
				}
			}
		}
		elems := make([]reflect.Value, 0)
		for i := 1; i < len(args); i++ {
			arg := args[i]
			if arg == nil || !arg.IsValid() || arg.IsNil() {
				continue
			}
			rv := arg.RValue()
			// SSA 将 variadic 参数打包为切片
			if rv.Kind() == reflect.Slice {
				for j := 0; j < rv.Len(); j++ {
					elems = append(elems, rv.Index(j))
				}
				continue
			}
			// append([]byte, string...) 特殊情况
			if slice.Kind() == reflect.Slice && slice.Type().Elem().Kind() == reflect.Uint8 && rv.Kind() == reflect.String {
				for _, b := range []byte(rv.String()) {
					elems = append(elems, reflect.ValueOf(b))
				}
				continue
			}
			elems = append(elems, rv)
		}
		return value.RValue{Value: reflect.Append(slice, elems...)}

	case "copy":
		dst := args[0].RValue()
		src := args[1].RValue()
		if dst.Kind() == reflect.Ptr {
			dst = dst.Elem()
		}
		if src.Kind() == reflect.Ptr {
			src = src.Elem()
		}
		n := reflect.Copy(dst, src)
		return value.ValueOf(n)

	case "close": // close(chan T)
		args[0].RValue().Close()
		return nil

	case "delete": // delete(map[K]V, K)
		args[0].RValue().SetMapIndex(args[1].RValue(), reflect.Value{})
		return nil

	case "print", "println": // print(any, ...)
		s := make([]string, len(args))
		for i, arg := range args {
			s[i] = fmt.Sprint(arg.Interface())
		}
		pos := caller.program.mainPkg.Prog.Fset.Position(callPos)
		msg := strings.Join(s, " ")
		if debugging {
			caller.context.writeOutput(fmt.Sprintf("[%s %s:%d] %s\n",
				time.Now().Format("15:04:05"),
				pos.Filename,
				pos.Line,
				msg,
			))
		}
		// print/println 输出统一写入上下文缓冲区，调用方通过 Context.Output() 获取
		caller.context.writeOutput(msg + "\n")
		return nil

	case "len":
		return value.ValueOf(args[0].Len())

	case "cap":
		return value.ValueOf(args[0].Cap())

	case "panic":
		panic(args[0].Interface())

	case "recover":
		// recover 只对调用链上处于 panic 状态的栈帧生效（通常是 deferred 闭包的父帧）
		for p := caller.caller; p != nil; p = p.caller {
			if p.panicking {
				p.panicking = false
				return value.ValueOf(p.panic)
			}
		}
		// 无 panic 时返回「类型为 interface{} 的 nil」。原先返回 ValueOf(nil)（无效 reflect.Value），
		// 脚本里 `if e := recover(); e != nil` 会被误判为非 nil。
		return value.RValue{Value: reflect.Zero(interfaceType)}
	}
	panic("unknown built-in: " + fn.Name())
}

// deref 解引用，若typ为指针类型，返回其指向的类型，否则返回原类型。
func deref(typ types.Type) types.Type {
	if p, ok := typ.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return typ
}

// zero 返回指定类型的零值（指针包装，调用方通过 Elem() 取值）
func zero(t types.Type) value.Value {
	v := reflect.New(typeChange(t))
	return value.RValue{Value: v}
}
