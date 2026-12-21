// 文件说明：memscalar.go — 标量经指针读写（Load / Store）与「取址 + 读写」融合
//
// 用法
//
//	compileScalarLoad(ce, instr)：`*p` 结果是标量时，直接把被指向的值读进寄存器（不装箱、天然是拷贝）
//	compileScalarStore(ce, instr)：`*p = v` 的值是寄存器标量时，直接按类型写回（不装箱）
//	planMemFusion(ce, body)：块内 `&x.f` / `&a[i]` 只被紧随的标量读写使用时，取址指令并入读写
//	同包调用：compilefast.go compileUnOp / compileStore；compile.go compileBlock
//
// 调用架构
//
//	compileBlock ──▶ planMemFusion ──▶ 融合后的 Load / Store 闭包（取址指令不再单独生成 step）
//	compileUnOp  ──▶ compileScalarLoad
//	compileStore ──▶ compileScalarStore
//
//	为什么能省：取址结果是 reflect.Value，装进 value.Value 接口每次一次堆分配；
//	`c.N++` 这样的语句取址一次、读一次、写一次，旧路径约 6 次分配。融合后取址在读写闭包里
//	就地求出 reflect.Value，读写用 Int / SetInt 等类型化访问，零分配。
//
//	panic 语义：取址指令的 nil 解引用 / 越界 panic 改在读写指令处触发（文案不变）。
//	只有取址与首个读写之间全是「纯且不会 panic」的指令时才融合，因此副作用与 panic 的
//	相对顺序不变（见 pureNoPanic）；跳过取址 step 后用 compiledBlock.pcmap 保持报错位置。
//
// 主要符号
//
//	compileScalarLoad / compileScalarStore / planMemFusion / memFusion
//	elemGetter / bitsOfRV / storeBits / pureNoPanic

package interp

import (
	"go/token"
	"go/types"
	"math"
	"reflect"

	"golang.org/x/tools/go/ssa"
)

// bitsOfRV 读出标量元素的寄存器位模式（类型化访问，nil 解引用时 reflect 在 zero Value 上 panic）。
func bitsOfRV(rv reflect.Value, k scalarKind) uint64 {
	switch k {
	case skSigned:
		return uint64(rv.Int())
	case skUnsigned:
		return rv.Uint()
	case skFloat64:
		return math.Float64bits(rv.Float())
	case skFloat32:
		return uint64(math.Float32bits(float32(rv.Float())))
	}
	return b2u(rv.Bool())
}

// storeBits 把寄存器位模式按类型写入元素（reflect 的 SetInt / SetUint 自带按宽度截断）。
func storeBits(rv reflect.Value, k scalarKind, bits uint64) {
	if !rv.IsValid() {
		// nil 解引用：沿用旧路径的 `Set on zero Value` 文案（SetInt 等会报出不同的方法名）
		rv.Set(rv)
	}
	switch k {
	case skSigned:
		rv.SetInt(int64(bits))
	case skUnsigned:
		rv.SetUint(bits)
	case skFloat64:
		rv.SetFloat(math.Float64frombits(bits))
	case skFloat32:
		rv.SetFloat(float64(math.Float32frombits(uint32(bits))))
	default:
		rv.SetBool(bits != 0)
	}
}

// compileScalarLoad `*p`（UnOp MUL）且结果是寄存器标量。
func compileScalarLoad(ce *compileEnv, instr *ssa.UnOp) instrStep {
	l := ce.lay()
	if l == nil || instr.Op != token.MUL {
		return nil
	}
	d, ok := l.regOf(instr)
	if !ok {
		return nil
	}
	if _, isReg := l.operandReg(instr.X); isReg {
		return nil // 指针不会是标量寄存器；防御
	}
	k := scalarOf(instr.Type()).kind
	gp := operandGetter(l, instr.X)
	return func(fr *frame) step {
		fr.regs[d] = bitsOfRV(gp(fr).RValue().Elem(), k)
		return stepNext
	}
}

// compileScalarStore `*p = v` 且 v 是寄存器标量、p 不是全局地址（全局保持原有语义）。
func compileScalarStore(ce *compileEnv, instr *ssa.Store) instrStep {
	l := ce.lay()
	if l == nil {
		return nil
	}
	if _, isGlobal := instr.Addr.(*ssa.Global); isGlobal {
		return nil
	}
	vt := scalarOf(instr.Val.Type())
	if !vt.isScalar() || vt != scalarOf(derefType(instr.Addr)) {
		return nil
	}
	a, ok := l.operandReg(instr.Val)
	if !ok {
		return nil
	}
	gp := operandGetter(l, instr.Addr)
	k := vt.kind
	return func(fr *frame) step {
		storeBits(gp(fr).RValue().Elem(), k, fr.regs[a])
		return stepNext
	}
}

// memAccess 一条可融合的标量读写：取址指令 + 读或写。
type memAccess struct {
	addr  ssa.Instruction // *ssa.FieldAddr 或 *ssa.IndexAddr
	load  *ssa.UnOp       // 读：结果为寄存器标量
	store *ssa.Store      // 写：值为寄存器标量
	pos   int             // 读写指令在 body 中的下标
}

// memFusion planMemFusion 的结果：被融合替换的读写步骤与可跳过的取址指令。
type memFusion struct {
	step map[int]instrStep // body 下标 → 融合后的读写 step
	drop map[int]bool      // body 下标 → 取址指令已并入读写，不再生成 step
}

// planMemFusion 在块内寻找 `&x.f` / `&a[i]` 只服务于标量读写的组合。
// 条件：取址指令的全部使用者都是同块内的标量 Load / Store；取址到首个使用者之间
// 只有纯且不会 panic 的指令（pureNoPanic）。不满足时整组不融合，行为与原先一致。
func planMemFusion(ce *compileEnv, body []ssa.Instruction) *memFusion {
	l := ce.lay()
	if l == nil {
		return nil
	}
	posOf := make(map[ssa.Instruction]int, len(body))
	for i, ins := range body {
		posOf[ins] = i
	}
	// 收集候选使用者
	users := map[ssa.Instruction][]memAccess{}
	for i, ins := range body {
		switch x := ins.(type) {
		case *ssa.UnOp:
			if x.Op != token.MUL || !inReg(l, x) {
				continue
			}
			if a, ok := x.X.(ssa.Instruction); ok && isAddrInstr(a) {
				if _, in := posOf[a]; in {
					users[a] = append(users[a], memAccess{addr: a, load: x, pos: i})
				}
			}
		case *ssa.Store:
			if _, isGlobal := x.Addr.(*ssa.Global); isGlobal {
				continue
			}
			vt := scalarOf(x.Val.Type())
			if !vt.isScalar() || vt != scalarOf(derefType(x.Addr)) {
				continue
			}
			if _, isReg := l.operandReg(x.Val); !isReg {
				continue
			}
			if a, ok := x.Addr.(ssa.Instruction); ok && isAddrInstr(a) {
				if _, in := posOf[a]; in {
					users[a] = append(users[a], memAccess{addr: a, store: x, pos: i})
				}
			}
		}
	}
	if len(users) == 0 {
		return nil
	}
	mf := &memFusion{step: map[int]instrStep{}, drop: map[int]bool{}}
	for addr, accs := range users {
		v := addr.(ssa.Value)
		if !onlyUsedBy(v, accs) {
			continue
		}
		ai := posOf[addr]
		first := accs[0].pos
		for _, a := range accs {
			if a.pos < first {
				first = a.pos
			}
			if a.pos < ai {
				first = -1
				break
			}
		}
		if first < 0 {
			continue
		}
		pure := true
		for j := ai + 1; j < first; j++ {
			if !pureNoPanic(l, body[j]) {
				pure = false
				break
			}
		}
		if !pure {
			continue
		}
		elem := elemGetter(l, addr)
		if elem == nil {
			continue
		}
		for _, a := range accs {
			if st := fusedMemStep(l, elem, a); st != nil {
				mf.step[a.pos] = st
			}
		}
		// 只有全部使用者都融合成功才能丢掉取址指令
		all := true
		for _, a := range accs {
			if mf.step[a.pos] == nil {
				all = false
			}
		}
		if all {
			mf.drop[ai] = true
		} else {
			for _, a := range accs {
				delete(mf.step, a.pos)
			}
		}
	}
	if len(mf.step) == 0 {
		return nil
	}
	return mf
}

func inReg(l *funcLayout, v ssa.Value) bool {
	_, ok := l.regOf(v)
	return ok
}

func isAddrInstr(ins ssa.Instruction) bool {
	switch ins.(type) {
	case *ssa.FieldAddr, *ssa.IndexAddr:
		return true
	}
	return false
}

// derefType 取地址操作数所指元素的静态类型（非指针时返回 nil）。
func derefType(addr ssa.Value) types.Type {
	if p, ok := addr.Type().Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return nil
}

// onlyUsedBy v 的全部使用者（忽略调试引用）是否都在 accs 里。
func onlyUsedBy(v ssa.Value, accs []memAccess) bool {
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		found := false
		for _, a := range accs {
			if (a.load != nil && ssa.Instruction(a.load) == r) || (a.store != nil && ssa.Instruction(a.store) == r) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// pureNoPanic 指令是否既无副作用、也一定不会 panic（可安全地被延后到之后求值的取址跨过）。
func pureNoPanic(l *funcLayout, ins ssa.Instruction) bool {
	switch x := ins.(type) {
	case *ssa.DebugRef:
		return true
	case *ssa.BinOp:
		if !scalarOf(x.X.Type()).isScalar() {
			return false
		}
		switch x.Op {
		case token.QUO, token.REM, token.SHL, token.SHR:
			return false
		}
		return true
	case *ssa.UnOp:
		return x.Op != token.MUL && x.Op != token.ARROW && scalarOf(x.X.Type()).isScalar()
	case *ssa.Convert:
		return scalarOf(x.X.Type()).isScalar() && scalarOf(x.Type()).isScalar()
	}
	return false
}

// elemGetter 取址指令对应的「就地求元素 reflect.Value」闭包；无法就地求出时返回 nil。
func elemGetter(l *funcLayout, addr ssa.Instruction) func(fr *frame) reflect.Value {
	switch a := addr.(type) {
	case *ssa.FieldAddr:
		gx := operandGetter(l, a.X)
		idx := reflectFieldIndex(deref(a.X.Type()), a.Field)
		return func(fr *frame) reflect.Value { return gx(fr).RValue().Elem().Field(idx) }
	case *ssa.IndexAddr:
		gx := operandGetter(l, a.X)
		if r, ok := l.operandReg(a.Index); ok {
			return func(fr *frame) reflect.Value { return containerValue(gx(fr)).Index(int(fr.regs[r])) }
		}
		gi := operandGetter(l, a.Index)
		return func(fr *frame) reflect.Value { return containerValue(gx(fr)).Index(int(gi(fr).Int())) }
	}
	return nil
}

// fusedMemStep 把一次标量读写与它的取址闭包合成一个 step。
func fusedMemStep(l *funcLayout, elem func(fr *frame) reflect.Value, a memAccess) instrStep {
	if a.load != nil {
		d, ok := l.regOf(a.load)
		if !ok {
			return nil
		}
		k := scalarOf(a.load.Type()).kind
		return func(fr *frame) step {
			fr.regs[d] = bitsOfRV(elem(fr), k)
			return stepNext
		}
	}
	src, ok := l.operandReg(a.store.Val)
	if !ok {
		return nil
	}
	k := scalarOf(a.store.Val.Type()).kind
	return func(fr *frame) step {
		storeBits(elem(fr), k, fr.regs[src])
		return stepNext
	}
}
