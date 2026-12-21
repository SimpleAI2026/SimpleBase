// 文件说明：stack.go — 按执行入口分配的帧栈（取代 sync.Pool 帧）与调用深度上限
//
// 用法
//
//	acquireStack() / releaseStack(st)：执行入口（Run / init 重放 / go 协程 / 宿主回调包装）取放栈
//	(st *execStack) push(caller, cf) *frame：调用 = 栈顶碰撞；超过 maxCallDepth 抛 *stackDepthError
//	(st *execStack) pop(fr)：返回；清零该帧槽位区段
//	(st *execStack) rewind(fr)：recover 后把栈顶回退到 fr 之上，清零被 panic 跳过的死帧
//	同包调用：call.go callCF / callStatic；frame.go makeFuncCF；program.go 各入口；eval.go goCall；compile.go runFrameCompiled
//
// 调用架构
//
//	入口（Run / go / 宿主回调）──acquireStack──▶ execStack{frames, chunks}
//	                                                │ push / pop / rewind
//	                                                ▼
//	                              frame.env = 槽位 slab 的一段切片（不可增长，cap 固定）
//
//	栈不跨协程共享：每个入口各取一条；栈在入口退出时（含 panic 传播）整体归还并清零。
//
// 主要符号
//
//	const maxCallDepth / maxHostNesting
//	type stackDepthError
//	type execStack
//	acquireStack() / releaseStack(st)

package interp

import (
	"fmt"
	"sync"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
)

const (
	// maxCallDepth 单个执行入口内的脚本调用深度上限。
	// Go 运行时栈溢出是不可恢复的 fatal（整个进程退出）；脚本调用每层约占
	// 1–2 KB Go 栈，因此 50,000 层约 100 MB，远低于默认 1 GB 栈上限。
	// 必须大于合法递归的常见深度（characterize_test 覆盖 10,000 层）。
	maxCallDepth = 50000
	// maxHostNesting 同一 Context 内「宿主函数 → 脚本回调 → 宿主函数 …」的在途嵌套上限。
	// 每次回调入口取新栈，深度计数不跨栈累计，需另设上限防止经宿主回调的无限递归。
	// 跨栈展开时每层宿主边界各 recover + 重抛一次，代价随嵌套层数平方增长，故上限取小。
	maxHostNesting = 5000

	firstChunkSlots = 4096  // 新栈的首块槽位数（value.Value 16 字节 → 64 KB）
	chunkSlots      = 65536 // 后续块的槽位数
	retainFrames    = 1024  // 归池时允许保留的帧对象数，超过则丢弃整条栈
)

// stackDepthError 调用深度（或宿主回调嵌套）超限。
// 它不是脚本可恢复的 panic：runFrameCompiled 遇到它直接继续向上抛，
// 不执行脚本的 defer，最终由 Run 入口的 recover 转成返回的 error。
type stackDepthError struct{ limit int }

func (e *stackDepthError) Error() string {
	return fmt.Sprintf("script call stack depth exceeded (limit %d)", e.limit)
}

// slabMark 分块 slab 的栈顶位置。
type slabMark struct{ cur, off int }

// slab 分块的栈式分配区：alloc 取一段连续空间（单次分配必须落在同一块内），
// 之后只能按栈序整体回退。块一经创建就不再移动，已发出的切片始终有效。
type slab[T any] struct {
	chunks [][]T
	top    slabMark
}

func newSlab[T any](first int) slab[T] {
	return slab[T]{chunks: [][]T{make([]T, first)}}
}

// alloc 取 n 个元素（cap 固定为 n，调用方 append 不会覆盖邻居）。
func (s *slab[T]) alloc(n int) []T {
	if s.top.off+n > len(s.chunks[s.top.cur]) {
		s.top.cur++
		if s.top.cur == len(s.chunks) {
			size := chunkSlots
			if n > size {
				size = n
			}
			s.chunks = append(s.chunks, make([]T, size))
		} else if len(s.chunks[s.top.cur]) < n {
			s.chunks[s.top.cur] = make([]T, n)
		}
		s.top.off = 0
	}
	r := s.chunks[s.top.cur][s.top.off : s.top.off+n : s.top.off+n]
	s.top.off += n
	return r
}

// clearAbove 清零 [from, 栈顶) 区段（对象 slab 回退时释放引用）。
func (s *slab[T]) clearAbove(from slabMark) {
	for c := s.top.cur; c >= from.cur; c-- {
		lo, hi := 0, len(s.chunks[c])
		if c == from.cur {
			lo = from.off
		}
		if c == s.top.cur {
			hi = s.top.off
		}
		if lo < hi {
			clear(s.chunks[c][lo:hi])
		}
	}
}

// execStack 单个执行入口的帧栈：帧对象按深度复用，槽位 / 寄存器取自分块 slab。
// 不变量：对象 slab 中栈顶以上的区域始终为零值（pop / rewind / reset 负责清零），
// 因此 push 不需要再清槽位；寄存器区无引用、无需清零（SSA 保证先写后读）。
type execStack struct {
	frames []*frame // 下标 = 深度；对象在栈生命周期内复用
	objs   slab[value.Value]
	regs   slab[uint64]
	depth  int              // 已压入帧数（panic 跳过的死帧在 rewind / reset 前仍计入）
	fatal  *stackDepthError // 非 nil：本栈正因深度超限而展开，帧处理器不再 recover（见 runFrameCompiled）
	entry  frame            // 宿主回调入口的虚拟 caller，免每次回调分配
}

var stackPool = sync.Pool{New: func() any { return newExecStack() }}

func newExecStack() *execStack {
	return &execStack{objs: newSlab[value.Value](firstChunkSlots), regs: newSlab[uint64](firstChunkSlots)}
}

// acquireStack 取一条干净的栈。
func acquireStack() *execStack { return stackPool.Get().(*execStack) }

// releaseStack 清零并归还栈。panic 传播时帧未逐个 pop，这里统一清理；
// 经历过深递归的大栈直接丢弃，避免池里长期占用内存。
func releaseStack(st *execStack) {
	if st == nil {
		return
	}
	st.reset()
	if len(st.frames) > retainFrames || len(st.objs.chunks) > 1 || len(st.regs.chunks) > 1 {
		return
	}
	st.entry = frame{}
	stackPool.Put(st)
}

// reset 清零全部已用槽位与帧引用，栈回到空状态。
func (st *execStack) reset() {
	for i := 0; i < st.depth; i++ {
		st.frames[i].release()
	}
	st.objs.clearAbove(slabMark{})
	st.objs.top = slabMark{}
	st.regs.top = slabMark{}
	st.depth = 0
	st.fatal = nil
}

// raiseDepthError 置位致命标志后 panic。先置标志再 panic：展开途经的每一层
// runFrameCompiled 看到标志直接返回，不 recover / 重抛。逐层 recover + 重抛会让
// Go 的 panic 链线性增长、展开代价平方增长（50,000 层实测 65 秒，经宿主回调
// 嵌套 5,000 层实测 10 秒）。标志同时写在 Context（跨栈、跨协程可见）和本栈。
func raiseDepthError(ctx *Context, st *execStack, limit int) {
	e := &stackDepthError{limit: limit}
	if ctx != nil {
		ctx.fatal.Store(true)
	}
	if st != nil {
		st.fatal = e
	}
	panic(e)
}

// isFatal 帧所在的执行是否已因深度超限而注定失败。
func (fr *frame) isFatal() bool {
	if fr.stack != nil && fr.stack.fatal != nil {
		return true
	}
	return fr.context != nil && fr.context.fatal.Load()
}

// push 压入 cf 对应的调用帧；cf 必须已 ready。
func (st *execStack) push(caller *frame, cf *compiledFunc) *frame {
	if st.depth >= maxCallDepth {
		raiseDepthError(caller.context, st, maxCallDepth)
	}
	var fr *frame
	if st.depth < len(st.frames) {
		fr = st.frames[st.depth]
	} else {
		fr = &frame{}
		st.frames = append(st.frames, fr)
	}
	lay := cf.layout
	fr.savedObj, fr.savedReg = st.objs.top, st.regs.top
	fr.env = st.objs.alloc(lay.nSlots)
	fr.regs = st.regs.alloc(lay.nRegs)
	if len(lay.constInit) > 0 {
		copy(fr.regs[lay.nVarRegs:], lay.constInit)
	}
	fr.endObj, fr.endReg = st.objs.top, st.regs.top
	fr.idx = st.depth
	st.depth++

	fr.stack = st
	fr.pushed = true
	fr.program = caller.program
	fr.context = caller.context
	fr.caller = caller
	fr.fn = cf.fn
	fr.cf = cf
	fr.seqid = caller.seqid
	fr.layout = lay
	fr.block = nil
	fr.prevBlock = nil
	fr.pc = 0
	fr.defers = nil
	fr.result = nil
	fr.retDst = nil
	fr.rscalar = false
	fr.panicking = false
	fr.panic = nil
	return fr
}

// pop 弹出栈顶帧（fr 必须是当前栈顶）。调用方须在此之前取走 fr.result / fr.rbits。
func (st *execStack) pop(fr *frame) {
	clear(fr.env)
	st.objs.top, st.regs.top = fr.savedObj, fr.savedReg
	st.depth--
	fr.release()
}

// rewind 把栈顶回退到 fr 之上：recover 恢复分支调用，清零 fr 之上被 panic
// 跳过的死帧与它们的槽位。fr 本身及其槽位保留。
func (st *execStack) rewind(fr *frame) {
	if !fr.pushed || fr.stack != st || fr.idx >= st.depth || st.frames[fr.idx] != fr {
		return
	}
	for i := fr.idx + 1; i < st.depth; i++ {
		st.frames[i].release()
	}
	st.objs.clearAbove(fr.endObj)
	st.objs.top, st.regs.top = fr.endObj, fr.endReg
	st.depth = fr.idx + 1
}

// release 释放帧持有的引用（槽位区段由 pop / rewind / reset 清零）。
func (fr *frame) release() {
	fr.env = nil
	fr.regs = nil
	fr.program = nil
	fr.context = nil
	fr.caller = nil
	fr.fn = nil
	fr.cf = nil
	fr.layout = nil
	fr.block = nil
	fr.prevBlock = nil
	fr.defers = nil
	fr.result = nil
	fr.retDst = nil
	fr.panic = nil
	fr.stack = nil
	fr.pushed = false
}
