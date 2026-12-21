// 文件说明：compilehost.go — 宿主函数调用按签名特化（accelerate-gofunction-interpreter 任务 5.5）
//
// 用法
//
//	compileHostSig(ce, instr, fn) instrStep    // 命中少量常见签名时返回直调闭包，否则返回 nil
//
// 调用架构
//
//	[上游] compilecall.go（外部宿主函数分支）
//	         │ 调用
//	         ▼
//	[本文件] gofunction/internal/interp/compilehost.go
//	         │ 依赖
//	         ▼
//	[下游] compilemap.go（intReader / float64Reader / boolReader 与各 Writer）、compilestr.go（stringOperand）
//
// 设计（design.md D8）
//
//	宿主函数注册时已是 reflect.Value；编译期对它做一次 fn.Interface().(func(A) R) 类型断言，
//	命中后运行期直接调用强类型函数，不经 reflect.Call，也不拼 []value.Value。支持的参数 / 结果类型
//	恰为 int、string、float64、bool 的 1~3 元函数（如 strings.ToUpper、strings.Contains、strconv.Itoa、math.Sqrt）。
//	不特化（保持 callExternalHost 原语义）：第 0 个形参是 host.Host 的宿主绑定函数、变参函数、
//	多返回值函数、含命名类型 / 切片 / 接口形参的函数。宿主 panic 与原路径一样向外传播，
//	由 runFrameCompiled 的统一 recover 转成带位置的错误。
//
// 主要符号
//
//	compileHostSig(ce *compileEnv, instr *ssa.Call, fn reflect.Value) instrStep
//	readerFor[A any] / writerFor[R any]
//	tryHost1 / tryHost2 / tryHost3

package interp

import (
	"reflect"

	"golang.org/x/tools/go/ssa"
)

// selfTarget 指令自身结果的落点（寄存器优先，其次对象槽位）。
func selfTarget(l *funcLayout, v ssa.Value) (retTarget, bool) {
	if r, ok := l.regOf(v); ok {
		return retTarget{kind: retReg, idx: r, codec: l.regCodec[r]}, true
	}
	if s, ok := trySlot(l, v); ok {
		return retTarget{kind: retSlot, idx: s}, true
	}
	return retTarget{}, false
}

// readerFor 按 Go 类型 A 构造操作数的强类型读取器；操作数静态类型必须与 A 一致。
func readerFor[A any](l *funcLayout, v ssa.Value) func(*frame) A {
	var z A
	switch any(z).(type) {
	case int:
		if r := intReader(l, v); r != nil {
			return any(r).(func(*frame) A)
		}
	case float64:
		if r := float64Reader(l, v); r != nil {
			return any(r).(func(*frame) A)
		}
	case bool:
		if r := boolReader(l, v); r != nil {
			return any(r).(func(*frame) A)
		}
	case string:
		if isStringType(v.Type()) {
			return any(stringOperand(l, v)).(func(*frame) A)
		}
	}
	return nil
}

// writerFor 按 Go 类型 R 构造结果写入器。
func writerFor[R any](t retTarget) func(*frame, R) {
	var z R
	switch any(z).(type) {
	case int:
		return any(intWriter(t)).(func(*frame, R))
	case float64:
		return any(float64Writer(t)).(func(*frame, R))
	case bool:
		return any(boolWriter(t)).(func(*frame, R))
	case string:
		return any(stringWriter(t)).(func(*frame, R))
	}
	return nil
}

func tryHost1[A, R any](f any, l *funcLayout, args []ssa.Value, t retTarget) instrStep {
	fn, ok := f.(func(A) R)
	if !ok || len(args) != 1 {
		return nil
	}
	a, w := readerFor[A](l, args[0]), writerFor[R](t)
	if a == nil || w == nil {
		return nil
	}
	return func(fr *frame) step {
		w(fr, fn(a(fr)))
		return stepNext
	}
}

func tryHost2[A, B, R any](f any, l *funcLayout, args []ssa.Value, t retTarget) instrStep {
	fn, ok := f.(func(A, B) R)
	if !ok || len(args) != 2 {
		return nil
	}
	a, b, w := readerFor[A](l, args[0]), readerFor[B](l, args[1]), writerFor[R](t)
	if a == nil || b == nil || w == nil {
		return nil
	}
	return func(fr *frame) step {
		w(fr, fn(a(fr), b(fr)))
		return stepNext
	}
}

func tryHost3[A, B, C, R any](f any, l *funcLayout, args []ssa.Value, t retTarget) instrStep {
	fn, ok := f.(func(A, B, C) R)
	if !ok || len(args) != 3 {
		return nil
	}
	a, b, c, w := readerFor[A](l, args[0]), readerFor[B](l, args[1]), readerFor[C](l, args[2]), writerFor[R](t)
	if a == nil || b == nil || c == nil || w == nil {
		return nil
	}
	return func(fr *frame) step {
		w(fr, fn(a(fr), b(fr), c(fr)))
		return stepNext
	}
}

// compileHostSig 宿主函数 fn 的签名命中常见模式时返回直调闭包；否则返回 nil（调用方走 callExternalHost）。
func compileHostSig(ce *compileEnv, instr *ssa.Call, fn reflect.Value) instrStep {
	l := ce.lay()
	if l == nil || !fn.IsValid() || fn.Kind() != reflect.Func || fn.IsNil() || !fn.CanInterface() {
		return nil
	}
	ft := fn.Type()
	if ft.IsVariadic() || ft.NumOut() != 1 || takesHost(ft) {
		return nil
	}
	t, ok := selfTarget(l, instr)
	if !ok {
		return nil
	}
	f := fn.Interface()
	args := instr.Common().Args
	var st instrStep
	for _, try := range [...]func() instrStep{
		func() instrStep { return tryHost1[string, string](f, l, args, t) },
		func() instrStep { return tryHost1[string, int](f, l, args, t) },
		func() instrStep { return tryHost1[string, bool](f, l, args, t) },
		func() instrStep { return tryHost1[string, float64](f, l, args, t) },
		func() instrStep { return tryHost1[int, string](f, l, args, t) },
		func() instrStep { return tryHost1[int, int](f, l, args, t) },
		func() instrStep { return tryHost1[float64, float64](f, l, args, t) },
		func() instrStep { return tryHost1[float64, int](f, l, args, t) },
		func() instrStep { return tryHost1[float64, bool](f, l, args, t) },
		func() instrStep { return tryHost1[float64, string](f, l, args, t) },
		func() instrStep { return tryHost1[bool, string](f, l, args, t) },
		func() instrStep { return tryHost2[string, string, string](f, l, args, t) },
		func() instrStep { return tryHost2[string, string, bool](f, l, args, t) },
		func() instrStep { return tryHost2[string, string, int](f, l, args, t) },
		func() instrStep { return tryHost2[string, int, string](f, l, args, t) },
		func() instrStep { return tryHost2[float64, float64, float64](f, l, args, t) },
		func() instrStep { return tryHost2[int, int, int](f, l, args, t) },
		func() instrStep { return tryHost3[string, string, string, string](f, l, args, t) },
	} {
		if st = try(); st != nil {
			return st
		}
	}
	return nil
}
