// 文件说明：layout.go — gofunction/internal/interp 的内部实现（funcLayout、slotOf 等）
//
// 用法
//
//	type funcLayout（包内使用）
//	同包调用：layoutOf() → call.go, compile.go 等；funcLayout → frame.go, program.go；slotOf() → frame.go, runframe.go
//
// 调用架构
//
//	[上游] gofunction
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/layout.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/value
//	[同包] call.go, compile.go, eval.go, executor.go, frame.go 等 13 个
//	[关键引用] layoutOf() ← call.go, compile.go, frame.go
//
// 主要符号
//
//	type funcLayout struct {…}      槽位（对象类）+ 寄存器（标量类）布局
//	(l *funcLayout) slotOf(v ssa.Value) (int, bool)
//	(l *funcLayout) regOf(v ssa.Value) (int, bool)
//	(l *funcLayout) operandReg(v ssa.Value) (int, bool)
//	buildLayout(fn *ssa.Function) *funcLayout
//	(p *Program) layoutOf(fn *ssa.Function) *funcLayout

package interp

import (
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// funcLayout 函数槽位 / 寄存器布局（P3-1 + D2）。
//
// 设计要点：
//
//   - 编译期枚举函数内全部 SSA 值（Params/FreeVars/Locals/产值指令），
//     每个值分配一个连续编号，运行期读写都是一次切片索引，
//     彻底消除 map[ssa.Value]*value.Value 的接口哈希与取址堆分配。
//
//   - 表示类分流：标量（bool / 整型 / 浮点）进 regs []uint64，不装箱、不分配；
//     其余进 env []value.Value（reflect 表示）。
//
//   - 指针语义下沉到 reflect 层：Alloc/FreeVar 的槽内存放
//     ptr 类型的 value.Value（reflect.New 的产物），共享与修改通过
//     Elem().Set() 完成 —— 与 Go 原生指针语义完全一致。
//
//   - SSA 保证：被闭包捕获的参数/局部变量会被自动装箱为堆 Alloc，
//     未捕获的参数保持只读 Param —— 因此参数槽位安全地按值存取。
//
//   - 布局不可变：SSA 构建完成后函数结构不再变化，布局随 compiledFunc
//     生命周期缓存；并发 Run 只读共享，无锁。
type funcLayout struct {
	slots  map[ssa.Value]int // 对象类槽位映射（低频路径 & 编译期使用）
	nSlots int
	// paramSlots/freeVarSlots/localSlots 与 ssa.Function 对应下标一一对应；
	// 标量类参数没有对象槽位，paramSlots[i] 为 -1，改用 paramRegs[i]。
	paramSlots   []int
	freeVarSlots []int
	localSlots   []int
	localTypes   []*siteType // 局部变量零值的类型站点（与 localSlots 同下标，运行期免重复解析类型）

	// 标量寄存器文件（design.md D2）：标量值不进 env，只存 regs[r]（uint64 位模式，
	// 规范化约定见 scalar.go）。布局：[变量寄存器 | 常量寄存器]，常量寄存器由
	// constInit 在每次压栈时整体拷入。
	regs      map[ssa.Value]int  // 标量值 → 寄存器号
	regCodec  []*scalarCodec     // 寄存器号 → 装箱 / 拆箱（常量寄存器也有）
	paramRegs []int              // 参数 i 的寄存器号；对象类参数为 -1
	constRegs map[*ssa.Const]int // 标量常量 → 常量寄存器号
	constInit []uint64           // 常量寄存器初值（下标 = 寄存器号 - nVarRegs）
	nVarRegs  int
	inlBase   int // 内联暂存区起点（0 = 尚无内联点）；区域在 [inlBase, nRegs)，只在编译期增长（inline.go）
	nRegs     int
}

// slotOf 查槽位号；未注册的值返回 ok=false（调用方决定 panic 还是忽略）
func (l *funcLayout) slotOf(v ssa.Value) (int, bool) {
	if l == nil {
		return 0, false
	}
	s, ok := l.slots[v]
	return s, ok
}

// regOf 查标量值的寄存器号；对象类值或未注册返回 ok=false。
func (l *funcLayout) regOf(v ssa.Value) (int, bool) {
	if l == nil || v == nil {
		return 0, false
	}
	r, ok := l.regs[v]
	return r, ok
}

// operandReg 查操作数的寄存器号：标量变量或标量常量（常量寄存器）。
func (l *funcLayout) operandReg(v ssa.Value) (int, bool) {
	if r, ok := l.regOf(v); ok {
		return r, true
	}
	if l == nil {
		return 0, false
	}
	if c, ok := v.(*ssa.Const); ok && c != nil {
		r, ok := l.constRegs[c]
		return r, ok
	}
	return 0, false
}

// slotOfMust 查槽位号，未注册直接 panic（指令结果理应注册过）
func (l *funcLayout) slotOfMust(v ssa.Value) int {
	if s, ok := l.slotOf(v); ok {
		return s
	}
	panic("slot: no slot for " + v.Name())
}

// buildLayout 为函数构建槽位 / 寄存器布局。遍历函数内全部产值指令，
// 按发现顺序分配；Params/FreeVars/Locals 优先注册，保证与 frame 初始化顺序解耦。
// 标量类值（bool / 整型 / 浮点）分配寄存器，其余分配对象槽位。
func buildLayout(fn *ssa.Function) *funcLayout {
	l := &funcLayout{
		slots: make(map[ssa.Value]int, len(fn.Params)+len(fn.Locals)+16),
		regs:  make(map[ssa.Value]int, len(fn.Params)+16),
	}
	codecs := make(map[types.Type]*scalarCodec)
	codecOf := func(t types.Type) *scalarCodec {
		if c, ok := codecs[t]; ok {
			return c
		}
		c := codecFor(t)
		codecs[t] = c
		return c
	}
	// alloc 为值分配对象槽位或寄存器；返回 (槽位, 寄存器)，未用的一侧为 -1。
	alloc := func(v ssa.Value) (int, int) {
		if c := codecOf(v.Type()); c != nil {
			r := l.nVarRegs
			l.nVarRegs++
			l.regs[v] = r
			l.regCodec = append(l.regCodec, c)
			return -1, r
		}
		s := l.nSlots
		l.nSlots++
		l.slots[v] = s
		return s, -1
	}
	l.paramSlots = make([]int, len(fn.Params))
	l.paramRegs = make([]int, len(fn.Params))
	for i, p := range fn.Params {
		l.paramSlots[i], l.paramRegs[i] = alloc(p)
	}
	l.freeVarSlots = make([]int, len(fn.FreeVars))
	for i, fv := range fn.FreeVars {
		l.freeVarSlots[i], _ = alloc(fv)
	}
	l.localSlots = make([]int, len(fn.Locals))
	l.localTypes = make([]*siteType, len(fn.Locals))
	for i, loc := range fn.Locals {
		l.localSlots[i], _ = alloc(loc)
		l.localTypes[i] = newSiteType(deref(loc.Type()))
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if v, ok := ins.(ssa.Value); ok {
				_, inSlot := l.slots[v]
				_, inReg := l.regs[v]
				if !inSlot && !inReg {
					alloc(v)
				}
			}
		}
	}
	// 常量寄存器：预扫全部操作数，编译期之后布局不再变化。
	l.nRegs = l.nVarRegs
	l.constRegs = make(map[*ssa.Const]int)
	var ops []*ssa.Value
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			ops = ins.Operands(ops[:0])
			for _, op := range ops {
				if op == nil || *op == nil {
					continue
				}
				c, ok := (*op).(*ssa.Const)
				if !ok || c == nil {
					continue
				}
				if _, seen := l.constRegs[c]; seen {
					continue
				}
				bits, ok := constBits(c)
				if !ok {
					continue
				}
				l.constRegs[c] = l.nRegs
				l.nRegs++
				l.regCodec = append(l.regCodec, codecOf(c.Type()))
				l.constInit = append(l.constInit, bits)
			}
		}
	}
	return l
}

// layoutOf 取函数槽位布局（经 compiledFunc 按需编译一次，之后只读共享）。
func (p *Program) layoutOf(fn *ssa.Function) *funcLayout {
	cf := p.funcOf(fn)
	if cf == nil {
		return nil
	}
	cf.ready()
	return cf.layout
}
