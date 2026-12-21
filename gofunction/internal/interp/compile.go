// 文件说明：compile.go — gofunction/internal/interp 的内部实现（instrStep、compiledBlock 等）
//
// 用法
//
//	type instrStep（包内使用）
//	type compiledBlock（包内使用）
//	同包调用：compileProgram() → layout.go, program.go；runFrameCompiled() → call.go；compiledBlock → program.go
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/compile.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] call.go, eval.go, executor.go, frame.go, gofunction.go 等 13 个
//	[关键引用] compileProgram() ← layout.go, program.go
//
// 主要符号
//
//	type instrStep func(fr *frame) step
//	type compiledBlock struct {…}
//	type compiledFunc struct {…}   函数级只读编译产物（布局 + 块表），按需编译一次
//	type compileEnv struct {…}     编译期环境（函数表 / 当前函数 / 槽位布局）
//	compileBlock(ce *compileEnv, b *ssa.BasicBlock) *compiledBlock
//	compileInstr(ce *compileEnv, instr ssa.Instruction) instrStep
//	compileProgram(p *Program)
//	runFrameCompiled(fr *frame)

package interp

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/linkxzhou/SimpleBase/gofunction/importer"
	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// instrStep 预编译指令执行器：构建期把 ssa.Instruction 绑定为闭包，
// 运行期直接调用，消除 visitInstr 类型 switch 的线性分发开销（P2-1）。
type instrStep func(fr *frame) step

// compiledBlock 预编译基本块：指令闭包序列 + 终结指令直通（P2-2）。
// SSA 保证每个非空块以终结指令（If/Jump/Return/Panic…）结尾；
// If/Jump 只做块切换，编译期单独识别，执行期直通处理，
// 不再经过指令分发。块首 Phi 不生成 step，由前驱在切换块的边上并行搬运。
type compiledBlock struct {
	block *ssa.BasicBlock // 对应的 SSA 基本块
	// next0 / next1：Succs[0] / Succs[1] 的编译产物（链接期预解析，省去运行期按下标查表）。
	next0, next1 *compiledBlock
	steps        []instrStep                 // 非终结指令的预编译闭包（含终结型 Return/Panic 等）
	instrs       []ssa.Instruction           // 原指令（panic 时报告源码位置）
	pcBase       int                         // steps[0] 对应 instrs[pcBase]：块首 Phi 已搬到入边上，不占 step
	pcmap        []int32                     // step 下标 → instrs 下标；仅在有指令被并入相邻指令时非 nil
	hasIf        bool                        // 末指令为 *ssa.If
	ifFused      func(fr *frame) bool        // 「比较 + If」融合后的条件；非 nil 时优先使用
	ifReg        int                         // If 条件所在寄存器（标量 bool），-1 表示走 ifCond
	ifCond       func(fr *frame) value.Value // If 条件读取器（编译期解析槽位 / 常量），ifReg < 0 时使用
	hasJump      bool                        // 末指令为 *ssa.Jump
	// edge0 / edge1：沿 Succs[0] / Succs[1] 切换块时要做的 Phi 并行搬运（目标块无 Phi 时为 nil）。
	edge0, edge1 func(fr *frame)
	// back0 / back1：到 Succs[0] / Succs[1] 的边是否为 CFG 回边（循环）。
	// 只有回边与函数调用入口轮询取消标志，直线代码与前向分支零开销。
	back0, back1 bool
}

// funcTable 函数级编译产物表：*ssa.Function → *compiledFunc。
// 随 Program 的编译缓存共享（fork 共享同一实例），只在编译期写入表项
// （LoadOrStore），表项一经编译即不可变；运行期热路径不查表——调用点
// 在编译期把被调函数的 *compiledFunc 指针捕获进闭包。
type funcTable struct {
	m   sync.Map // *ssa.Function -> *compiledFunc
	imp *importer.Importer
}

// get 取（或创建空壳）函数的编译产物。壳内布局与块表由 ready 按需填充，
// 因此递归 / 互递归的调用点绑定不会触发被调函数的编译。
func (t *funcTable) get(fn *ssa.Function) *compiledFunc {
	if v, ok := t.m.Load(fn); ok {
		return v.(*compiledFunc)
	}
	v, _ := t.m.LoadOrStore(fn, &compiledFunc{fn: fn, table: t})
	return v.(*compiledFunc)
}

// compiledFunc 函数级只读编译产物。layout / blocks 在 ready 返回后不再变化，
// 并发 Run 共享读取无需加锁。
type compiledFunc struct {
	fn     *ssa.Function
	table  *funcTable
	once   sync.Once
	err    any // 编译期 panic（重复调用时原样再抛，避免读到半成品）
	layout *funcLayout
	blocks []*compiledBlock // 下标 = BasicBlock.Index
	ce     *compileEnv

	// retCodec 单个标量返回值的装箱 / 拆箱（边界路径用）；无返回值或返回对象类时为 nil。
	retCodec *scalarCodec

	ftOnce sync.Once    // 闭包 / 函数值的反射函数类型（懒算一次，之后只读）
	ftype  reflect.Type // 见 reflectFuncType
}

// ready 保证布局与块表已编译（sync.Once：并发安全，快路径一次原子读）。
func (cf *compiledFunc) ready() {
	cf.once.Do(cf.compile)
	if cf.err != nil {
		panic(cf.err)
	}
}

func (cf *compiledFunc) compile() {
	defer func() {
		if r := recover(); r != nil {
			cf.err = r
		}
	}()
	cf.layout = buildLayout(cf.fn)
	if res := cf.fn.Signature.Results(); res.Len() == 1 {
		cf.retCodec = codecFor(res.At(0).Type())
	}
	// 静态调用点按「对象类参数槽位 0.. 、标量参数寄存器 0.. 各自按序递增」预算被调帧目标
	// （compilecall.go staticArgs），此处断言布局确实如此。
	nObj, nReg := 0, 0
	for i := range cf.fn.Params {
		if r := cf.layout.paramRegs[i]; r >= 0 {
			if r != nReg || cf.layout.paramSlots[i] != -1 {
				panic("layout: scalar param register numbering broke the static-call convention")
			}
			nReg++
		} else {
			if cf.layout.paramSlots[i] != nObj {
				panic("layout: object param slot numbering broke the static-call convention")
			}
			nObj++
		}
	}
	cf.ce = &compileEnv{table: cf.table, cf: cf, layout: cf.layout}
	planRanges(cf.ce, cf.fn) // string / map 的 range 融合计划，须先于各块编译
	blocks := make([]*compiledBlock, len(cf.fn.Blocks))
	back := findBackEdges(cf.fn)
	for i, b := range cf.fn.Blocks {
		blocks[i] = compileBlock(cf.ce, b)
		if len(back[i]) > 0 {
			blocks[i].back0 = back[i][0]
		}
		if len(back[i]) > 1 {
			blocks[i].back1 = back[i][1]
		}
	}
	for i, b := range cf.fn.Blocks {
		if len(b.Succs) > 0 {
			blocks[i].next0 = blocks[b.Succs[0].Index]
		}
		if len(b.Succs) > 1 {
			blocks[i].next1 = blocks[b.Succs[1].Index]
		}
	}
	cf.blocks = blocks
}

// findBackEdges 深度优先遍历 CFG 标出回边：边 u→v 在 v 仍处于 DFS 栈中时为回边。
// 任何环都至少含一条回边，因此对回边轮询取消即可保证每个循环（含单块自环
// `for {}`）都可被中断。不依赖块编号顺序。结果下标为 [块 Index][Succs 下标]。
func findBackEdges(fn *ssa.Function) [][]bool {
	n := len(fn.Blocks)
	back := make([][]bool, n)
	for i, b := range fn.Blocks {
		back[i] = make([]bool, len(b.Succs))
	}
	const (
		white = iota
		gray
		black
	)
	state := make([]uint8, n)
	type item struct {
		b    *ssa.BasicBlock
		next int
	}
	visit := func(root *ssa.BasicBlock) {
		stack := []item{{root, 0}}
		state[root.Index] = gray
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next >= len(top.b.Succs) {
				state[top.b.Index] = black
				stack = stack[:len(stack)-1]
				continue
			}
			i := top.next
			top.next++
			succ := top.b.Succs[i]
			switch state[succ.Index] {
			case gray:
				back[top.b.Index][i] = true
			case white:
				state[succ.Index] = gray
				stack = append(stack, item{succ, 0})
			}
		}
	}
	// 入口优先；Recover 等仅经 panic 可达的块作为附加根
	for _, b := range fn.Blocks {
		if state[b.Index] == white {
			visit(b)
		}
	}
	return back
}

// compileEnv 编译期环境：指令闭包编译时解析槽位、被调函数与外部实现所需的
// 全部上下文。nil（测试手工构造）时各 compileX 回落到慢路径。
type compileEnv struct {
	table  *funcTable
	cf     *compiledFunc
	layout *funcLayout
	// fusedExtract 已被多返回值调用点直接填充结果的 Extract（不再生成 step）。
	fusedExtract map[*ssa.Extract]bool
	// nextPlans / rangeFused 融合 range 的计划（compilerange.go，compile() 里先于各块编译制定）。
	nextPlans  map[*ssa.Next]*nextPlan
	rangeFused map[*ssa.Range]bool
}

// markExtractsFused 登记这些 Extract 的结果已由调用步骤直接写入。
func (ce *compileEnv) markExtractsFused(exs []*ssa.Extract) {
	if ce == nil || len(exs) == 0 {
		return
	}
	if ce.fusedExtract == nil {
		ce.fusedExtract = map[*ssa.Extract]bool{}
	}
	for _, ex := range exs {
		ce.fusedExtract[ex] = true
	}
}

// lay 取当前函数布局；ce 为 nil 时返回 nil（调用方整体走慢路径）。
func (ce *compileEnv) lay() *funcLayout {
	if ce == nil {
		return nil
	}
	return ce.layout
}

// compileBlock 预编译一个基本块（纯函数，结果由 compiledFunc 持有）。
//
// 有布局的生产路径上：块首 Phi 不生成 step，改由每个前驱在切换块的边上做并行搬运
// （compileEdgeMoves）；块末 `比较 → If` 融合成一次条件调用（compileFusedCond）。
// 因此 steps[i] 对应 Instrs[pcBase+i]，panic 定位按此换算。无布局（测试手工构造）
// 时保持逐指令编译，Phi 仍是普通 step。
func compileBlock(ce *compileEnv, b *ssa.BasicBlock) *compiledBlock {
	cb := &compiledBlock{block: b, instrs: b.Instrs}
	n := len(b.Instrs)
	if n == 0 {
		return cb
	}
	body := b.Instrs
	var ifTerm *ssa.If
	switch term := b.Instrs[n-1].(type) {
	case *ssa.If:
		cb.hasIf = true
		ifTerm = term
		body = body[:n-1]
	case *ssa.Jump:
		cb.hasJump = true
		body = body[:n-1]
	}
	l := ce.lay()
	if l != nil {
		k := len(leadingPhis(body))
		body, cb.pcBase = body[k:], k
		for j, succ := range b.Succs {
			switch j {
			case 0:
				cb.edge0 = compileEdgeMoves(ce, b, succ)
			case 1:
				cb.edge1 = compileEdgeMoves(ce, b, succ)
			}
		}
	}
	if ifTerm != nil {
		cb.ifReg = -1
		if cmp, ok := ifTerm.Cond.(*ssa.BinOp); ok && l != nil && len(body) > 0 && body[len(body)-1] == ssa.Instruction(cmp) && soleUse(cmp, ifTerm) {
			if f := compileFusedCond(ce, cmp); f != nil {
				cb.ifFused = f
				body = body[:len(body)-1]
			}
		}
		if cb.ifFused == nil {
			if r, ok := l.operandReg(ifTerm.Cond); ok {
				cb.ifReg = r
			} else {
				cb.ifCond = operandGetter(l, ifTerm.Cond)
			}
		}
	}
	mf := planMemFusion(ce, body)
	cb.steps = make([]instrStep, 0, len(body))
	var pcmap []int32
	dropped := mf != nil && len(mf.drop) > 0
	for i, ins := range body {
		if mf != nil && mf.drop[i] {
			continue // 取址指令已并入后续的标量读写
		}
		if ex, ok := ins.(*ssa.Extract); ok && ce != nil && ce.fusedExtract[ex] {
			dropped = true
			continue // 结果已由多返回值调用点直接写入
		}
		var st instrStep
		if mf != nil {
			st = mf.step[i]
		}
		if st == nil {
			st = compileInstr(ce, ins)
		}
		cb.steps = append(cb.steps, st)
		pcmap = append(pcmap, int32(cb.pcBase+i))
	}
	if dropped {
		cb.pcmap = pcmap // 有 step 被并掉：step 下标不再等于指令下标，报错位置经此换算
	}
	return cb
}

// leadingPhis 取块首连续的 Phi 指令（SSA 保证 Phi 都在块首）。
func leadingPhis(body []ssa.Instruction) []*ssa.Phi {
	var phis []*ssa.Phi
	for _, ins := range body {
		p, ok := ins.(*ssa.Phi)
		if !ok {
			break
		}
		phis = append(phis, p)
	}
	return phis
}

// compileInstr 把单条 SSA 指令编译为绑定具体类型的执行闭包。
// 未知指令类型回落到 visitInstr（由其 panic 报错，保持原有语义）。
//
// A1（槽位固化）：两三操作数指令在编译期解析槽位号并捕获进闭包，
// 运行期直接 env 切片索引，消除 fr.get/fr.set 的 map[ssa.Value]int
// 哈希查找（此前每次执行 2–3 次）。操作数不是本函数 SSA 值
// （Const/Global/Function/外部 FreeVar）时编译期回落 fr.get 慢路径，
// 不在运行期做类型判断。
func compileInstr(ce *compileEnv, instr ssa.Instruction) instrStep {
	switch instr := instr.(type) {
	case *ssa.DebugRef:
		return func(fr *frame) step { return stepNext }
	case *ssa.Alloc:
		return compileAlloc(ce, instr)
	case *ssa.UnOp:
		return compileUnOp(ce, instr)
	case *ssa.BinOp:
		return compileBinOp(ce, instr)
	case *ssa.MakeInterface:
		return compileMakeInterface(ce, instr)
	case *ssa.Return:
		return compileReturn(ce, instr)
	case *ssa.IndexAddr:
		return compileIndexAddr(ce, instr)
	case *ssa.Index:
		return compileIndex(ce, instr)
	case *ssa.Field:
		return compileField(ce, instr)
	case *ssa.FieldAddr:
		return compileFieldAddr(ce, instr)
	case *ssa.Store:
		return compileStore(ce, instr)
	case *ssa.Slice:
		return compileSlice(ce, instr)
	case *ssa.Call:
		return compileCall(ce, instr)
	case *ssa.MakeSlice:
		return compileMakeSlice(ce, instr)
	case *ssa.MakeMap:
		return compileMakeMap(ce, instr)
	case *ssa.MapUpdate:
		return compileMapUpdate(ce, instr)
	case *ssa.Lookup:
		return compileLookup(ce, instr)
	case *ssa.Extract:
		return compileExtract(ce, instr)
	case *ssa.Convert:
		return compileConvert(ce, instr)
	case *ssa.Range:
		return compileRange(ce, instr)
	case *ssa.Next:
		return compileNext(ce, instr)
	case *ssa.ChangeType:
		return compileChangeType(ce, instr)
	case *ssa.ChangeInterface:
		return compileChangeInterface(ce, instr)
	case *ssa.MakeClosure:
		return compileMakeClosure(ce, instr)
	case *ssa.Defer:
		return func(fr *frame) step { return runDefer(fr, instr) }
	case *ssa.RunDefers:
		return func(fr *frame) step { return runRunDefers(fr, instr) }
	case *ssa.MakeChan:
		return compileMakeChan(ce, instr)
	case *ssa.Send:
		return compileSend(ce, instr)
	case *ssa.TypeAssert:
		st := newSiteType(instr.AssertedType)
		return func(fr *frame) step { return typeAssertTo(fr, instr, st.reflectType()) }
	case *ssa.Go:
		return func(fr *frame) step { return runGo(fr, instr) }
	case *ssa.Panic:
		return compilePanic(ce, instr)
	case *ssa.Select:
		return func(fr *frame) step { return runSelect(fr, instr) }
	default:
		in := instr
		return func(fr *frame) step { return visitInstr(fr, in) }
	}
}

// compileProgram 预编译 Program 内主包函数（BuildProgram 后调用，
// 并发 Run 时产物已就绪，运行期只读）。漏网的函数（方法、外部导入包的
// SSA 函数、合成包装函数）由 compiledFunc.ready 在首次调用时编译兜底。
func compileProgram(p *Program) {
	if p == nil || p.mainPkg == nil {
		return
	}
	p.initCaches()
	var walk func(fn *ssa.Function)
	walk = func(fn *ssa.Function) {
		if fn == nil {
			return
		}
		p.funcs.get(fn).ready()
		for _, anon := range fn.AnonFuncs {
			walk(anon)
		}
	}
	for _, member := range p.mainPkg.Members {
		if fn, ok := member.(*ssa.Function); ok {
			walk(fn)
		}
	}
}

// funcOf 取函数的编译产物（壳，调用方按需 ready）。
func (p *Program) funcOf(fn *ssa.Function) *compiledFunc {
	if fn == nil {
		return nil
	}
	if p.funcs == nil {
		p.initCaches()
	}
	return p.funcs.get(fn)
}

// runFrameCompiled 预编译模式主循环（P2-1 + P2-2）。
// 与解释模式语义一致：块边界检查取消、If/Jump 直通切换块、
// panic 恢复进入 Recover 块；panic 位置仍取自当前指令。
func runFrameCompiled(fr *frame) {
	defer func() {
		if fr.block == nil {
			return // 正常返回
		}
		if fr.isFatal() {
			return // 深度超限：不 recover，让 panic 沿栈直接展开到入口
		}
		re := recover()
		if de, ok := re.(*stackDepthError); ok {
			// 调用深度超限不可被脚本恢复：不跑 defer，原样上抛到 Run 入口转成 error。
			panic(de)
		}
		fr.panicking = true
		if fr.stack != nil {
			// 恢复分支：栈顶回退到本帧，清零被 panic 跳过的死帧
			fr.stack.rewind(fr)
		}
		pos := "-"
		// 出错指令 = 当前块的第 fr.pc 条（热路径只存一个 int，不再每步存接口值）
		if b := fr.block; b != nil && fr.program != nil && fr.program.mainPkg != nil {
			// steps[i] 对应 Instrs[pcBase+i]（块首 Phi 不占 step）
			pc := fr.pc
			if fr.cf != nil && b.Index < len(fr.cf.blocks) && fr.cf.blocks[b.Index] != nil {
				cb := fr.cf.blocks[b.Index]
				if cb.pcmap != nil {
					if pc < len(cb.pcmap) {
						pc = int(cb.pcmap[pc])
					}
				} else {
					pc += cb.pcBase
				}
			}
			if pc < len(b.Instrs) {
				pos = fr.program.mainPkg.Prog.Fset.Position(b.Instrs[pc].Pos()).String()
			}
		}
		fr.panic = fmt.Errorf("panic: %s: %v", pos, re)
		fr.pc = 0
		fr.runDefers()
		if fr.fn != nil {
			fr.block = fr.fn.Recover
		} else {
			fr.block = nil
		}
	}()

	cf := fr.cf
	if cf == nil && fr.fn != nil && fr.program != nil {
		// 手工构造的栈帧（测试）：按函数补齐编译产物
		cf = fr.program.funcOf(fr.fn)
		cf.ready()
		fr.cf = cf
	}

	if fr.block == nil {
		return
	}
	cb := blockOf(cf, fr.block)
	for {
		for i, st := range cb.steps {
			fr.pc = i
			switch st(fr) {
			case stepReturn:
				return
			case stepJump:
				// 指令自己改了 fr.block（遗留跳转指令）：按新块重新取编译产物
				if fr.block == nil {
					return
				}
				cb = blockOf(cf, fr.block)
				goto nextBlock
			}
		}
		// 终结指令直通（P2-2）：If/Jump 已知目标块，直接切换，
		// 不再经指令分发；后继块的编译产物在链接期预解析（next0 / next1）。
		switch {
		case cb.hasIf:
			var truthy bool
			switch {
			case cb.ifFused != nil:
				truthy = cb.ifFused(fr)
			case cb.ifReg >= 0:
				truthy = fr.regs[cb.ifReg] != 0
			default:
				truthy = cb.ifCond(fr).Bool()
			}
			if truthy {
				if cb.back0 {
					fr.context.pollCancel()
				}
				if cb.edge0 != nil {
					cb.edge0(fr)
				}
				fr.prevBlock, fr.block = cb.block, cb.block.Succs[0]
				if cb.next0 != nil {
					cb = cb.next0
				} else {
					cb = blockOf(cf, fr.block)
				}
			} else {
				if cb.back1 {
					fr.context.pollCancel()
				}
				if cb.edge1 != nil {
					cb.edge1(fr)
				}
				fr.prevBlock, fr.block = cb.block, cb.block.Succs[1]
				if cb.next1 != nil {
					cb = cb.next1
				} else {
					cb = blockOf(cf, fr.block)
				}
			}
		case cb.hasJump:
			if cb.back0 {
				fr.context.pollCancel()
			}
			if cb.edge0 != nil {
				cb.edge0(fr)
			}
			fr.prevBlock, fr.block = cb.block, cb.block.Succs[0]
			if cb.next0 != nil {
				cb = cb.next0
			} else {
				cb = blockOf(cf, fr.block)
			}
		default:
			// 空块或终结型指令已在 steps 内处理（Return/Panic）：
			// 空块保持原语义（轮询取消标志后重入同一块，避免死循环）
			fr.context.pollCancel()
		}
	nextBlock:
	}
}

// blockOf 取基本块的编译产物；无函数上下文（测试手工构造的栈帧）时现编译、不缓存。
func blockOf(cf *compiledFunc, b *ssa.BasicBlock) *compiledBlock {
	if cf != nil {
		return cf.blocks[b.Index]
	}
	return compileBlock(nil, b)
}
