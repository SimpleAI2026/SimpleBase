// 文件说明：frame.go — gofunction/internal/interp 中 Context、Output 等符号的实现
//
// 用法
//
//	(p *Context) Output() string  // Output 返回内置函数print和println打印的内容
//	type Context（导出类型，同包与上层均可使用）
//	type frame（包内使用）
//	同包调用：frame → call.go, compile.go 等；get() → call.go, compile.go 等；Context → call.go, jsonrun.go 等
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/frame.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/value
//	[同包] call.go, compile.go, eval.go, executor.go, gofunction.go 等 13 个
//	[关键引用] frame ← call.go, compile.go, eval.go
//
// 主要符号
//
//	type Context struct {…}
//	(p *Context) Output() string
//	... 另有 17 个顶层符号

package interp

import (
	"context"
	"fmt"
	"go/types"
	"io"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

const defaultTimeout = 10 * time.Second

// logger 解释器内部日志，可通过 SetLogger 注入
var logger = slog.Default()

// stderrWriter 调试输出目标（SSA 转储等）
var stderrWriter io.Writer = os.Stderr

// logDebug 调试日志输出
func logDebug(format string, args ...interface{}) {
	logger.Debug(fmt.Sprintf(format, args...))
}

// Context 函数执行的上下文环境
type Context struct {
	context.Context
	outBufferMu  sync.Mutex // GF-RUN-03：脚本 goroutine 并发 print 需要互斥写
	outBuffer    strings.Builder
	outBufferCap int // GF-RUN-03：输出缓冲上限（字节），0 表示不限制
	goroutines   int32
	cancelFunc   context.CancelFunc
	// funcCache *ssa.Function -> value.Value 包装缓存（P1-4）。
	// v6.5 自 Program 下移：闭包值捕获创建期 context，缓存必须随
	// Context 生命周期（每次 Run 一个），跨 Run 复用会拿到绑定已
	// 取消 context 的闭包（探针 TestProbeStaleContext 复现）。
	funcCache sync.Map
	// Host 是本次调用的宿主数据绑定（simplebase/sdk 的后端）。
	// 只存在 Context（每次 Run 新建），不进入 Program/importer，
	// 因此 programCache.fork 共享编译产物时不会串项目。
	Host any
}

// defaultOutputLimit 单次执行的 print 输出上限，防止恶意脚本刷爆内存。
const defaultOutputLimit = 1 << 20 // 1 MiB

// Output 返回内置函数print和println打印的内容
func (p *Context) Output() string {
	p.outBufferMu.Lock()
	defer p.outBufferMu.Unlock()
	return p.outBuffer.String()
}

// writeOutput 向上下文输出缓冲写入（GF-RUN-03：所有写入点必须走这里）。
// 超过上限后静默丢弃，防止脚本 goroutine 无限 print 耗尽内存。
func (p *Context) writeOutput(s string) {
	p.outBufferMu.Lock()
	defer p.outBufferMu.Unlock()
	if p.outBufferCap > 0 {
		remaining := p.outBufferCap - p.outBuffer.Len()
		if remaining <= 0 {
			return
		}
		if len(s) > remaining {
			s = s[:remaining]
		}
	}
	p.outBuffer.WriteString(s)
}

// waitGoroutines 等待脚本内 go 语句启动的协程结束（B8）
func (p *Context) waitGoroutines(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for atomic.LoadInt32(&p.goroutines) > 0 {
		if time.Now().After(deadline) || p.Err() != nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func newCallContext() *Context {
	ctx, cancelFunc := context.WithTimeout(context.Background(), defaultTimeout)
	return &Context{
		Context:      ctx,
		cancelFunc:   cancelFunc,
		outBufferCap: defaultOutputLimit,
	}
}

// newChildCallContext 派生自父 ctx（GF-RUN-01）：
// 内部截止时间取 defaultTimeout 与父 ctx 剩余时间的较小者，
// 父 ctx 取消时执行在块边界中断。
func newChildCallContext(parent context.Context) *Context {
	if parent == nil {
		return newCallContext()
	}
	internal := time.Now().Add(defaultTimeout)
	deadline := internal
	if d, ok := parent.Deadline(); ok && d.Before(internal) {
		deadline = d
	}
	ctx, cancelFunc := context.WithDeadline(parent, deadline)
	return &Context{
		Context:      ctx,
		cancelFunc:   cancelFunc,
		outBufferCap: defaultOutputLimit,
	}
}

// frame 函数栈帧，每次调用函数都会生成一个新的栈帧，用于存储该函数返回地址、参数、局部变量等信息
type frame struct {
	program          *Program
	caller           *frame
	fn               *ssa.Function
	layout           *funcLayout // 当前函数的槽位布局（P3-1）
	block, prevBlock *ssa.BasicBlock
	env              []value.Value // 槽位数组：参数/自由变量/局部变量/指令结果，按 layout.slotOf 索引
	defers           []*ssa.Defer
	result           value.Value
	panicking        bool
	panic            interface{}
	seqid            string

	context *Context
}

// makeFunc 定义函数或创建闭包，bindings为闭包中关联的外部变量。
// 闭包体内以调用时的 caller frame 身份执行 callSSA；由于 callSSA 现在
// 从池中借用子 frame，此处的 fr 必须是「逃逸出本次执行的稳定 frame」——
// 即创建闭包时的逻辑帧。为避免池化归还后闭包引用悬空，
// makeFunc 为闭包构造一个不参与池化的独立调用帧。
// caller 保留创建时的帧引用：recover builtin 需沿 caller 链向上查找
// panicking 帧（defer/recover 语义）。该帧此刻处于活跃调用中
// （runDefers/runFrame 内），尚未归还池，不存在悬空窗口。
func (fr *frame) makeFunc(f *ssa.Function, bindings []ssa.Value) value.Value {
	layout := fr.program.layoutOf(f)
	// 闭包捕获：绑定值在 SSA 中已装箱为 Alloc/FreeVar（ptr 类型），
	// 槽内存放的就是共享地址值；callSSA 接口保持 *value.Value
	// 以承载地址共享语义（解引用后写入被调帧槽位，Elem 写回共享）
	env := make([]*value.Value, len(bindings))
	for i, binding := range bindings {
		v := fr.get(binding)
		cell := new(value.Value)
		*cell = v
		env[i] = cell
	}
	// 闭包捕获创建时的帧信息（program/context/seqid），不复用池化 frame
	closureFrame := &frame{
		program: fr.program,
		context: fr.context,
		caller:  fr,
		seqid:   fr.seqid,
		layout:  layout,
		env:     make([]value.Value, layout.nSlots),
	}
	sig := f.Signature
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
	out := make([]reflect.Type, 0)
	results := sig.Results()
	for i := 0; i < results.Len(); i++ {
		out = append(out, typeChange(results.At(i).Type()))
	}
	funcType := reflect.FuncOf(in, out, sig.Variadic())
	fn := func(in []reflect.Value) (results []reflect.Value) {
		// 无泄漏切片：callSSA 按值拷入槽位后不再引用，
		// 逃逸分析可栈分配（P3-3）
		args := make([]value.Value, len(in))
		for i, arg := range in {
			args[i] = value.RValue{Value: arg}
		}
		ret := callSSA(closureFrame, f, args, env)
		if ret != nil {
			return value.Unpackage(ret)
		}
		return nil
	}
	return value.RValue{Value: reflect.MakeFunc(funcType, fn)}
}

// get 通用取值入口（慢路径）。
// A1 槽位固化后，compilefast.go 生成的指令闭包在编译期已解析槽位号，
// 操作数读取直达 fr.env[s]；常量经 constGetter 烤入闭包。本方法仅供
// 兜底：runframe 遗留主循环、callOp 动态调用目标、操作数编译期不可
// 固化的指令（Global/Function/外部 FreeVar）回落到这里。
// *ssa.Function 结果缓存挂在 fr.context（每次 Run 一份，见 Context.funcCache）。
func (fr *frame) get(key ssa.Value) value.Value {
	switch key := key.(type) {
	case nil:
		return nil
	case *ssa.Const:
		return fr.constValueCached(key)
	case *ssa.Global:
		fr.program.globalsMu.RLock()
		r, ok := fr.program.globals[key]
		fr.program.globalsMu.RUnlock()
		if ok && r != nil {
			return *r
		}
		// 外部包全局变量走注册表
		if key.Pkg != nil && key.Pkg != fr.program.mainPkg {
			return fr.program.externalValue(key)
		}
	case *ssa.Function:
		if v, ok := fr.context.funcCache.Load(key); ok {
			return v.(value.Value)
		}
		v := fr.makeFunc(key, nil)
		fr.context.funcCache.Store(key, v)
		return v
	}
	if slot, ok := fr.layout.slotOf(key); ok {
		return fr.env[slot]
	}
	panic(fmt.Sprintf("get: no Value for %T: %v", key, key.Name()))
}

// constValueCached 常量求值缓存：SSA 中同一 *ssa.Const 单例且值恒定，
// 基础类型缓存复用；复合零值（结构体/数组）每次新建以防共享可变内存。
func (fr *frame) constValueCached(c *ssa.Const) value.Value {
	if v, ok := fr.program.constCache.Load(c); ok {
		return v.(value.Value)
	}
	v := constValue(c)
	if isBasicType(c.Type()) {
		fr.program.constCache.Store(c, v)
	}
	return v
}

// isBasicType 判断 types.Type 底层是否为基础类型
func isBasicType(t types.Type) bool {
	_, ok := t.Underlying().(*types.Basic)
	return ok
}

func (fr *frame) set(instr ssa.Value, val value.Value) {
	fr.env[fr.layout.slotOfMust(instr)] = val
}

func (fr *frame) runDefers() {
	for i := len(fr.defers) - 1; i >= 0; i-- {
		fr.runDefer(fr.defers[i])
	}
	fr.defers = nil
	if fr.panicking {
		panic(fr.panic)
	}
}

func (fr *frame) runDefer(d *ssa.Defer) {
	var ok bool
	defer func() {
		if !ok {
			fr.panicking = true
			fr.panic = recover()
		}
	}()
	callOp(fr, d.Common())
	ok = true
}
