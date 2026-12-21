// 文件说明：compilefuse.go — 块边上的 Phi 并行搬运与「比较 + If」融合
//
// 用法
//
//	compileEdgeMoves(ce, from, to)：返回 from→to 这条 CFG 边上的 Phi 搬运闭包（目标块没有 Phi 时为 nil）
//	compileFusedCond(ce, cmp)：把「标量比较 → If」合成一个返回 bool 的闭包
//	同包调用：compile.go compileBlock（装配）、runFrameCompiled（块切换时执行）
//
// 调用架构
//
//	compileBlock ──▶ compileEdgeMoves   Phi 不再占块内指令分发：块首 Phi 不生成 step，
//	             │                      由前驱在切换块的那一刻按边一次性并行搬运
//	             └─▶ compileFusedCond   块末 `cmp; if` 合成一次调用，比较结果不落寄存器
//
//	并行语义：同一条边上的全部搬运先读后写（循环里的 a, b = b, a 因此正确），
//	窄小的纯寄存器组展开为定长闭包，其余走通用路径。
//
// 主要符号
//
//	compileEdgeMoves / regMove / objMove
//	compileFusedCond / soleUse
//	fusedCmpSigned / fusedCmpUnsigned / fusedCmpFloat64 / fusedCmpFloat32（及 Imm 变体）

package interp

import (
	"go/token"
	"math"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// regMove 一条寄存器到寄存器的搬运。
type regMove struct{ d, s int }

// objMove 一条经 value.Value 的搬运（对象类 Phi，或寄存器 Phi 的入边不是寄存器操作数）。
type objMove struct {
	phi *ssa.Phi
	dst int // 对象槽位；-1 表示走 fr.set（由它负责寄存器拆箱）
	get func(fr *frame) value.Value
}

// compileEdgeMoves 生成 from→to 这条边上的 Phi 并行搬运。to 无 Phi、或 from 不在
// to.Preds 里（与旧行为一致：不写值）时返回 nil。
func compileEdgeMoves(ce *compileEnv, from, to *ssa.BasicBlock) func(fr *frame) {
	phis := leadingPhis(to.Instrs)
	if len(phis) == 0 {
		return nil
	}
	idx := -1
	for i, p := range to.Preds {
		if p == from {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	l := ce.lay()
	var regs []regMove
	var objs []objMove
	for _, p := range phis {
		if idx >= len(p.Edges) {
			continue
		}
		e := p.Edges[idx]
		d, isReg := l.regOf(p)
		if isReg {
			if s, ok := l.operandReg(e); ok {
				regs = append(regs, regMove{d, s})
				continue
			}
		}
		m := objMove{phi: p, dst: -1, get: operandGetter(l, e)}
		if !isReg {
			if s, ok := l.slotOf(p); ok {
				m.dst = s
			}
		}
		objs = append(objs, m)
	}
	if len(objs) == 0 {
		return regMoves(regs)
	}
	return func(fr *frame) {
		// 先读后写：对象类与寄存器类的源值都在任何写回之前取出
		var tr [8]uint64
		var to [8]value.Value
		trs, tos := tr[:], to[:]
		if len(regs) > len(tr) {
			trs = make([]uint64, len(regs))
		}
		if len(objs) > len(to) {
			tos = make([]value.Value, len(objs))
		}
		for i, m := range regs {
			trs[i] = fr.regs[m.s]
		}
		for i := range objs {
			tos[i] = objs[i].get(fr)
		}
		for i, m := range regs {
			fr.regs[m.d] = trs[i]
		}
		for i := range objs {
			m := &objs[i]
			if m.dst >= 0 {
				fr.env[m.dst] = tos[i]
			} else {
				fr.set(m.phi, tos[i])
			}
		}
	}
}

// regMoves 纯寄存器搬运：1~4 条展开为定长闭包（先读后写），更多走循环。
func regMoves(ms []regMove) func(fr *frame) {
	switch len(ms) {
	case 0:
		return nil
	case 1:
		d0, s0 := ms[0].d, ms[0].s
		return func(fr *frame) { r := fr.regs; r[d0] = r[s0] }
	case 2:
		d0, s0, d1, s1 := ms[0].d, ms[0].s, ms[1].d, ms[1].s
		return func(fr *frame) {
			r := fr.regs
			t0, t1 := r[s0], r[s1]
			r[d0], r[d1] = t0, t1
		}
	case 3:
		d0, s0, d1, s1, d2, s2 := ms[0].d, ms[0].s, ms[1].d, ms[1].s, ms[2].d, ms[2].s
		return func(fr *frame) {
			r := fr.regs
			t0, t1, t2 := r[s0], r[s1], r[s2]
			r[d0], r[d1], r[d2] = t0, t1, t2
		}
	case 4:
		d0, s0, d1, s1, d2, s2, d3, s3 := ms[0].d, ms[0].s, ms[1].d, ms[1].s, ms[2].d, ms[2].s, ms[3].d, ms[3].s
		return func(fr *frame) {
			r := fr.regs
			t0, t1, t2, t3 := r[s0], r[s1], r[s2], r[s3]
			r[d0], r[d1], r[d2], r[d3] = t0, t1, t2, t3
		}
	}
	return func(fr *frame) {
		var tmp [16]uint64
		ts := tmp[:]
		if len(ms) > len(tmp) {
			ts = make([]uint64, len(ms))
		}
		for i, m := range ms {
			ts[i] = fr.regs[m.s]
		}
		for i, m := range ms {
			fr.regs[m.d] = ts[i]
		}
	}
}

// soleUse v 是否只被 by 使用（忽略调试引用）。referrers 缺失时保守地返回 false。
func soleUse(v ssa.Value, by ssa.Instruction) bool {
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		if r == by {
			continue
		}
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		return false
	}
	return true
}

// flipCmp 交换比较两侧操作数时的等价运算符。
func flipCmp(op token.Token) token.Token {
	switch op {
	case token.LSS:
		return token.GTR
	case token.LEQ:
		return token.GEQ
	case token.GTR:
		return token.LSS
	case token.GEQ:
		return token.LEQ
	}
	return op // EQL / NEQ 对称
}

// compileFusedCond 把「标量比较」编译成返回 bool 的闭包，供块末 If 直接使用。
// 一侧是常量时取立即数（常量在左则交换两侧并翻转运算符）；两侧都是常量或类型类不一致时
// 返回 nil，由调用方保留独立的比较指令。
func compileFusedCond(ce *compileEnv, cmp *ssa.BinOp) func(fr *frame) bool {
	l := ce.lay()
	if l == nil {
		return nil
	}
	op := cmp.Op
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
	default:
		return nil
	}
	xt, yt := scalarOf(cmp.X.Type()), scalarOf(cmp.Y.Type())
	if !xt.isScalar() || xt != yt {
		return nil
	}
	x, y := cmp.X, cmp.Y
	xi, xImm := immOperand(x)
	yi, yImm := immOperand(y)
	if xImm && yImm {
		return nil
	}
	if xImm { // 常量放右侧
		x, y, xi, yi, yImm = y, x, yi, xi, true
		op = flipCmp(op)
	}
	a, ok := l.operandReg(x)
	if !ok {
		return nil
	}
	if yImm {
		return fusedCmpImm(op, xt, a, yi)
	}
	b, ok := l.operandReg(y)
	if !ok {
		return nil
	}
	return fusedCmp(op, xt, a, b)
}

func fusedCmp(op token.Token, t scalarType, a, b int) func(fr *frame) bool {
	switch t.kind {
	case skSigned:
		return fusedCmpSigned(op, a, b)
	case skUnsigned, skBool:
		return fusedCmpUnsigned(op, a, b)
	case skFloat64:
		return fusedCmpFloat64(op, a, b)
	case skFloat32:
		return fusedCmpFloat32(op, a, b)
	}
	return nil
}

func fusedCmpImm(op token.Token, t scalarType, a int, bits uint64) func(fr *frame) bool {
	switch t.kind {
	case skSigned:
		return fusedCmpSignedImm(op, a, int64(bits))
	case skUnsigned, skBool:
		return fusedCmpUnsignedImm(op, a, bits)
	case skFloat64:
		return fusedCmpFloat64Imm(op, a, math.Float64frombits(bits))
	case skFloat32:
		return fusedCmpFloat32Imm(op, a, math.Float32frombits(uint32(bits)))
	}
	return nil
}

func fusedCmpSigned(op token.Token, a, b int) func(fr *frame) bool {
	switch op {
	case token.EQL:
		return func(fr *frame) bool { r := fr.regs; return r[a] == r[b] }
	case token.NEQ:
		return func(fr *frame) bool { r := fr.regs; return r[a] != r[b] }
	case token.LSS:
		return func(fr *frame) bool { r := fr.regs; return int64(r[a]) < int64(r[b]) }
	case token.LEQ:
		return func(fr *frame) bool { r := fr.regs; return int64(r[a]) <= int64(r[b]) }
	case token.GTR:
		return func(fr *frame) bool { r := fr.regs; return int64(r[a]) > int64(r[b]) }
	case token.GEQ:
		return func(fr *frame) bool { r := fr.regs; return int64(r[a]) >= int64(r[b]) }
	}
	return nil
}

func fusedCmpSignedImm(op token.Token, a int, k int64) func(fr *frame) bool {
	switch op {
	case token.EQL:
		return func(fr *frame) bool { return int64(fr.regs[a]) == k }
	case token.NEQ:
		return func(fr *frame) bool { return int64(fr.regs[a]) != k }
	case token.LSS:
		return func(fr *frame) bool { return int64(fr.regs[a]) < k }
	case token.LEQ:
		return func(fr *frame) bool { return int64(fr.regs[a]) <= k }
	case token.GTR:
		return func(fr *frame) bool { return int64(fr.regs[a]) > k }
	case token.GEQ:
		return func(fr *frame) bool { return int64(fr.regs[a]) >= k }
	}
	return nil
}

func fusedCmpUnsigned(op token.Token, a, b int) func(fr *frame) bool {
	switch op {
	case token.EQL:
		return func(fr *frame) bool { r := fr.regs; return r[a] == r[b] }
	case token.NEQ:
		return func(fr *frame) bool { r := fr.regs; return r[a] != r[b] }
	case token.LSS:
		return func(fr *frame) bool { r := fr.regs; return r[a] < r[b] }
	case token.LEQ:
		return func(fr *frame) bool { r := fr.regs; return r[a] <= r[b] }
	case token.GTR:
		return func(fr *frame) bool { r := fr.regs; return r[a] > r[b] }
	case token.GEQ:
		return func(fr *frame) bool { r := fr.regs; return r[a] >= r[b] }
	}
	return nil
}

func fusedCmpUnsignedImm(op token.Token, a int, k uint64) func(fr *frame) bool {
	switch op {
	case token.EQL:
		return func(fr *frame) bool { return fr.regs[a] == k }
	case token.NEQ:
		return func(fr *frame) bool { return fr.regs[a] != k }
	case token.LSS:
		return func(fr *frame) bool { return fr.regs[a] < k }
	case token.LEQ:
		return func(fr *frame) bool { return fr.regs[a] <= k }
	case token.GTR:
		return func(fr *frame) bool { return fr.regs[a] > k }
	case token.GEQ:
		return func(fr *frame) bool { return fr.regs[a] >= k }
	}
	return nil
}

// 浮点比较必须按浮点语义（NaN 与任何值都不相等、±0 相等），不能按位比较。

func fusedCmpFloat64(op token.Token, a, b int) func(fr *frame) bool {
	f := math.Float64frombits
	switch op {
	case token.EQL:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) == f(r[b]) }
	case token.NEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) != f(r[b]) }
	case token.LSS:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) < f(r[b]) }
	case token.LEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) <= f(r[b]) }
	case token.GTR:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) > f(r[b]) }
	case token.GEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) >= f(r[b]) }
	}
	return nil
}

func fusedCmpFloat64Imm(op token.Token, a int, k float64) func(fr *frame) bool {
	f := math.Float64frombits
	switch op {
	case token.EQL:
		return func(fr *frame) bool { return f(fr.regs[a]) == k }
	case token.NEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) != k }
	case token.LSS:
		return func(fr *frame) bool { return f(fr.regs[a]) < k }
	case token.LEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) <= k }
	case token.GTR:
		return func(fr *frame) bool { return f(fr.regs[a]) > k }
	case token.GEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) >= k }
	}
	return nil
}

func fusedCmpFloat32(op token.Token, a, b int) func(fr *frame) bool {
	f := func(v uint64) float32 { return math.Float32frombits(uint32(v)) }
	switch op {
	case token.EQL:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) == f(r[b]) }
	case token.NEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) != f(r[b]) }
	case token.LSS:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) < f(r[b]) }
	case token.LEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) <= f(r[b]) }
	case token.GTR:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) > f(r[b]) }
	case token.GEQ:
		return func(fr *frame) bool { r := fr.regs; return f(r[a]) >= f(r[b]) }
	}
	return nil
}

func fusedCmpFloat32Imm(op token.Token, a int, k float32) func(fr *frame) bool {
	f := func(v uint64) float32 { return math.Float32frombits(uint32(v)) }
	switch op {
	case token.EQL:
		return func(fr *frame) bool { return f(fr.regs[a]) == k }
	case token.NEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) != k }
	case token.LSS:
		return func(fr *frame) bool { return f(fr.regs[a]) < k }
	case token.LEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) <= k }
	case token.GTR:
		return func(fr *frame) bool { return f(fr.regs[a]) > k }
	case token.GEQ:
		return func(fr *frame) bool { return f(fr.regs[a]) >= k }
	}
	return nil
}
