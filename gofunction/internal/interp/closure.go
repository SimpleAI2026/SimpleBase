// 文件说明：closure.go — 脚本函数值（闭包）的表示与脚本内直调
//
// 用法
//
//	fr.makeFuncCF(cf, env) 返回 *scriptClosure（实现 value.Value）：脚本调用点识别后直调，
//	交给宿主函数 / 需要 reflect 的位置时才懒创建 reflect.MakeFunc 包装
//	同包调用：frame.go makeFuncCF；compilecall.go 动态调用点；call.go callClosure / callClosureBits
//
// 调用架构
//
//	MakeClosure / 函数值取值
//	    │ makeFuncCF
//	    ▼
//	*scriptClosure{cf, env, owner}        不再每次创建闭包就 reflect.MakeFunc（~1µs）
//	    ├─ 脚本内 f(x)：compileCall 动态分支 ──▶ enterClosure：实参直写被调帧，自由变量来自 env，
//	    │                                       与静态调用同一条帧栈，省去 reflect.Call + 新建执行栈
//	    └─ 交给宿主 / 反射：RValue() ──▶ 懒创建 reflect.MakeFunc（hostCall），语义与原先一致
//
//	并发：reflect 包装只创建一次（sync.Once）；env 与 cf 创建后只读。
//
// 主要符号
//
//	type scriptClosure struct{…}
//	(c *scriptClosure) RValue / hostCall / direct
//	enterClosure / callClosure / callClosureBits（call.go）

package interp

import (
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
)

// scriptClosure 脚本函数值：编译产物 + 捕获的绑定单元。实现 value.Value，
// 因此可以像任何值一样存放、传递、比较；只有需要 reflect.Value 时才物化包装。
type scriptClosure struct {
	cf  *compiledFunc
	env []*value.Value
	// owner 创建时的逻辑帧：只借用其 program / context / seqid，并沿 caller 链支持 recover。
	owner *frame

	// direct 脚本内调用点可以绕过 reflect 直调：有函数体，且绑定数与自由变量数一致。
	direct bool

	once sync.Once
	rv   reflect.Value
}

var _ value.Value = (*scriptClosure)(nil)

func newScriptClosure(owner *frame, cf *compiledFunc, env []*value.Value) *scriptClosure {
	return &scriptClosure{
		cf:     cf,
		env:    env,
		owner:  owner,
		direct: len(cf.fn.Blocks) > 0 && len(env) == len(cf.fn.FreeVars),
	}
}

// RValue 物化 reflect 函数值（首次调用时创建一次）。
func (c *scriptClosure) RValue() reflect.Value {
	c.once.Do(func() {
		c.rv = reflect.MakeFunc(c.cf.reflectFuncType(), c.hostCall)
	})
	return c.rv
}

// hostCall 宿主回调入口（reflect 包装被调用时）。它是新的执行入口：闭包可能在创建它的
// 协程之外、甚至创建者返回之后被调用，因此取一条独立的栈，绝不引用创建者的栈。
func (c *scriptClosure) hostCall(in []reflect.Value) (results []reflect.Value) {
	closureFrame := c.owner
	cf, env := c.cf, c.env
	ctx := closureFrame.context
	if ctx != nil {
		if atomic.AddInt32(&ctx.hostNesting, 1) > maxHostNesting {
			atomic.AddInt32(&ctx.hostNesting, -1)
			raiseDepthError(ctx, nil, maxHostNesting)
		}
	}
	st := acquireStack()
	defer func() {
		if ctx != nil {
			atomic.AddInt32(&ctx.hostNesting, -1)
		}
		releaseStack(st)
	}()
	entry := &st.entry
	*entry = frame{
		program: closureFrame.program,
		context: ctx,
		caller:  closureFrame,
		seqid:   closureFrame.seqid,
		stack:   st,
	}
	// 无泄漏切片：callCF 按值拷入槽位后不再引用，
	// 逃逸分析可栈分配（P3-3）
	args := make([]value.Value, len(in))
	for i, arg := range in {
		args[i] = value.RValue{Value: arg}
	}
	var ret value.Value
	if len(cf.fn.Blocks) > 0 {
		ret = callCF(entry, cf, args, env)
	} else {
		// 无函数体（宿主函数值 / 其他 SSA 包函数）：经 callSSA 解析实现
		ret = callSSA(entry, cf.fn, args, env)
	}
	if ret != nil {
		return value.Unpackage(ret)
	}
	return nil
}

// ---- value.Value：不需要物化的查询直接回答，其余转交 reflect 包装 ----

func (c *scriptClosure) Interface() interface{} { return c.RValue().Interface() }
func (c *scriptClosure) String() string         { return value.RValue{Value: c.RValue()}.String() }
func (c *scriptClosure) Type() reflect.Type     { return c.cf.reflectFuncType() }
func (c *scriptClosure) Kind() reflect.Kind     { return reflect.Func }
func (c *scriptClosure) IsValid() bool          { return true }
func (c *scriptClosure) IsNil() bool            { return false }
func (c *scriptClosure) Int() int64             { return c.RValue().Int() }
func (c *scriptClosure) Uint() uint64           { return c.RValue().Uint() }
func (c *scriptClosure) Float() float64         { return c.RValue().Float() }
func (c *scriptClosure) Bool() bool             { return c.RValue().Bool() }
func (c *scriptClosure) Len() int               { return c.RValue().Len() }
func (c *scriptClosure) Cap() int               { return c.RValue().Cap() }
func (c *scriptClosure) Index(i int) value.Value {
	return value.RValue{Value: c.RValue().Index(i)}
}
func (c *scriptClosure) MapIndex(key value.Value) value.Value {
	return value.RValue{Value: c.RValue()}.MapIndex(key)
}
func (c *scriptClosure) Field(i int) value.Value {
	return value.RValue{Value: c.RValue().Field(i)}
}
func (c *scriptClosure) Elem() value.Value { return value.RValue{Value: c.RValue().Elem()} }
func (c *scriptClosure) Set(v value.Value) { value.RValue{Value: c.RValue()}.Set(v) }
