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
	hostNesting  int32 // 在途的「宿主回调 → 脚本」入口数（见 maxHostNesting）
	// fatal 本次 Run 已因调用深度 / 回调嵌套超限或取消 / 超时而注定失败；置位后
	// 所有栈的 runFrameCompiled 不再 recover，panic 直接展开到各入口（见 stack.go）。
	fatal      atomic.Bool
	cancelFunc context.CancelFunc
	// canceled 取消标志：由 context.AfterFunc 在 ctx 结束时置位，执行热路径只读这个
	// 原子量（循环回边与脚本函数调用入口轮询），不再在每个基本块调用 ctx.Err()。
	canceled atomic.Bool
	// stopAfter 注销 AfterFunc（Run 正常结束时先于 cancel 调用，避免无谓起协程）
	stopAfter func() bool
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
	c := &Context{
		Context:      ctx,
		cancelFunc:   cancelFunc,
		outBufferCap: defaultOutputLimit,
	}
	c.armCancel()
	return c
}

// newChildCallContext 派生自父 ctx（GF-RUN-01）：
// 内部截止时间取 defaultTimeout 与父 ctx 剩余时间的较小者，
// 父 ctx 取消时执行在循环回边 / 调用入口中断。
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
	c := &Context{
		Context:      ctx,
		cancelFunc:   cancelFunc,
		outBufferCap: defaultOutputLimit,
	}
	c.armCancel()
	return c
}

// armCancel 注册取消标志：ctx 结束（超时 / 父取消 / Interrupt）时置位 canceled。
func (p *Context) armCancel() {
	p.stopAfter = context.AfterFunc(p.Context, func() { p.canceled.Store(true) })
}

// finish Run 结束时释放：先注销 AfterFunc 再 cancel，
// 避免每次 Run 结束都因 cancel 触发 AfterFunc 起一个协程。
func (p *Context) finish() {
	if p.stopAfter != nil {
		p.stopAfter()
	}
	if p.cancelFunc != nil {
		p.cancelFunc()
	}
}

// pollCancel 取消轮询点：已取消则以 ctx.Err() panic（与原块边界检查同一语义）。
//
// 取消与深度超限同属致命：置 fatal 后展开不再 recover，因此脚本的 defer / recover
// 既吞不掉取消，也不会因逐层 recover + 重抛让深栈展开代价平方增长。
func (p *Context) pollCancel() {
	if p.canceled.Load() {
		p.cancelPanic()
	}
}

// cancelPanic 取消路径（冷路径，不内联），保持 pollCancel 足够小以便内联到回边。
//
//go:noinline
func (p *Context) cancelPanic() {
	p.fatal.Store(true)
	panic(p.Err())
}

// frame 函数栈帧，每次调用函数都会生成一个新的栈帧，用于存储该函数返回地址、参数、局部变量等信息
type frame struct {
	program          *Program
	caller           *frame
	fn               *ssa.Function
	layout           *funcLayout   // 当前函数的槽位布局（P3-1）
	cf               *compiledFunc // 当前函数的只读编译产物（块表 / 布局）
	block, prevBlock *ssa.BasicBlock
	env              []value.Value // 对象类槽位：参数/自由变量/局部变量/指令结果，按 layout.slotOf 索引
	regs             []uint64      // 标量寄存器文件，按 layout.regOf 索引（位模式约定见 scalar.go）
	defers           []*ssa.Defer
	result           value.Value
	// retDst：调用点预解析的多返回值落点（compilecall.go）。非 nil 时，被调函数的多值 Return
	// 直接把各结果写进调用方帧的寄存器 / 槽位，不构造元组、不装箱；nil 时照常返回元组。
	retDst []retTarget
	// rbits / rscalar：单个标量返回值走寄存器通道（不装箱）；rscalar=false 时结果在 result。
	rbits     uint64
	rscalar   bool
	pc        int // 当前块内正在执行的指令下标（panic 时据此报告源码位置）
	panicking bool
	panic     interface{}
	seqid     string

	context *Context

	// 帧栈簿记（见 stack.go）：stack 为所属执行入口的栈，仅 push 过的帧 pushed=true。
	stack              *execStack
	pushed             bool
	idx                int      // 在栈中的深度下标
	savedObj, savedReg slabMark // 压栈前的栈顶位置（pop 时还原）
	endObj, endReg     slabMark // 本帧区段末端（rewind 时保留到此处）
}

// makeFunc 定义函数或创建闭包，bindings为闭包中关联的外部变量。
// 慢路径入口（get(*ssa.Function) 等）：编译期已知的 MakeClosure 走
// compileMakeClosure 预绑定，不经此函数。
func (fr *frame) makeFunc(f *ssa.Function, bindings []ssa.Value) value.Value {
	// 闭包捕获：绑定值在 SSA 中已装箱为 Alloc/FreeVar（ptr 类型），
	// 槽内存放的就是共享地址值；callSSA 接口保持 *value.Value
	// 以承载地址共享语义（解引用后写入被调帧槽位，Elem 写回共享）
	env := make([]*value.Value, len(bindings))
	for i, binding := range bindings {
		cell := new(value.Value)
		*cell = fr.get(binding)
		env[i] = cell
	}
	return fr.makeFuncCF(fr.program.funcOf(f), env)
}

// makeFuncCF 以已捕获的绑定单元构造闭包值（*scriptClosure，见 closure.go）。
// 闭包体以「创建时的逻辑帧」身份作为 callSSA 的 caller：只借用其
// program / context / seqid（并沿 caller 链支持 recover 查找 panicking 帧），
// 不参与池化，因此无需为它分配槽位数组。reflect 包装懒创建。
func (fr *frame) makeFuncCF(cf *compiledFunc, env []*value.Value) value.Value {
	return newScriptClosure(&frame{
		program: fr.program,
		context: fr.context,
		caller:  fr,
		seqid:   fr.seqid,
	}, cf, env)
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
	if r, ok := fr.layout.regOf(key); ok {
		return fr.layout.regCodec[r].box(fr.regs[r]) // 标量边界：寄存器装箱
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
	if r, ok := fr.layout.regOf(instr); ok {
		fr.regs[r] = fr.layout.regCodec[r].unbox(val) // 标量边界：结果拆回寄存器
		return
	}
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
