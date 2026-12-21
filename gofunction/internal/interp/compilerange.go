// 文件说明：compilerange.go — 字符串 / map 的 range（ssa.Range + ssa.Next + Extract）融合快路径（任务 5.1/5.3）
//
// 用法
//
//	planRanges(ce, fn)                       // compile() 在编译各块之前调用一次
//	compileRange(ce, instr) instrStep        // Range：融合时创建 *rangeIter，否则走 runRange
//	compileNextFused(ce, instr, plan) step   // Next：把 ok / key / val 直接写进各 Extract 的落点
//
// 调用架构
//
//	[上游] compile.go（compile() 预处理、指令分派）、compilefast.go（compileNext）
//	         │ 调用
//	         ▼
//	[本文件] gofunction/internal/interp/compilerange.go
//	         │ 依赖
//	         ▼
//	[下游] compilecall.go（retTarget）、memscalar.go（bitsOfRV）、gofunction/value
//
// 背景：go/ssa 只对 string 与 map 生成 Range / Next；slice / array 的 range 已被降为下标循环。
// SSA 里 Next 的结果是 (ok, key, val) 三元组，ok 的 Extract 在循环头块，key / val 的 Extract 在循环体块，
// 因此不能沿用「同块 Extract」的 tupleTargets；这里在 compile() 预处理阶段（所有块编译之前）
// 统一决定落点并标记这些 Extract 已融合。每个 SSA 值有独立的寄存器 / 槽位，
// 在循环头提前写入 key / val 不会与其他值冲突；迭代结束（ok=false）时不写 key / val。
//
// 语义修正（与改造前的差异，均为让行为向 Go 靠拢）
//
//	string：key 是字节偏移（原实现给的是 rune 序号，含多字节字符时与 Go 不一致）；
//	        非法 UTF-8 字节产出 U+FFFD 且宽度为 1，与 Go 一致。
//	map：迭代期间已被删除、尚未到达的键不再产出（原实现会产出该键与无效零值）。
//
// 只有「Range 的全部使用者都是已制定计划的 Next」时才融合；否则保持原 MapIter 路径。
//
// 主要符号
//
//	type rangeIter / nextPlan
//	planRanges(ce *compileEnv, fn *ssa.Function)
//	compileRange(ce *compileEnv, instr *ssa.Range) instrStep
//	compileNextFused(ce *compileEnv, instr *ssa.Next, p *nextPlan) instrStep

package interp

import (
	"go/types"
	"reflect"
	"unicode/utf8"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// rangeIter 融合 range 的迭代状态。嵌入一个空 MapIter 仅为满足 value.Value 接口
// （env 槽位的元素类型）；真正的状态都在本结构体里。
type rangeIter struct {
	*value.MapIter
	isStr bool
	str   string
	pos   int // string：字节偏移；map：下一个待取的键下标
	m     reflect.Value
	keys  []reflect.Value
}

// nextPlan 一条 Next 的融合计划：三个分量的落点（retSkip 表示该分量没有使用者）。
type nextPlan struct {
	ok, key, val retTarget
	keyT, valT   types.Type
	isStr        bool
}

// rangeKindOf 返回 range 表达式是否为字符串 / map；其他返回 ok=false。
func rangeKindOf(t types.Type) (isStr, ok bool) {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Kind() == types.String {
			return true, true
		}
	case *types.Map:
		return false, true
	}
	return false, false
}

// extractTarget 一个 Extract 的落点（寄存器优先，其次槽位）。
func extractTarget(l *funcLayout, ex *ssa.Extract) (retTarget, bool) {
	if r, ok := l.regOf(ex); ok {
		return retTarget{kind: retReg, idx: r, codec: l.regCodec[r]}, true
	}
	if s, ok := trySlot(l, ex); ok {
		return retTarget{kind: retSlot, idx: s}, true
	}
	return retTarget{}, false
}

// planRanges 在编译各块之前，为可融合的 Range / Next / Extract 制定计划并标记 Extract 已融合。
func planRanges(ce *compileEnv, fn *ssa.Function) {
	l := ce.lay()
	if l == nil {
		return
	}
	type cand struct {
		plan *nextPlan
		exs  []*ssa.Extract
	}
	cands := map[*ssa.Next]*cand{}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			nx, ok := ins.(*ssa.Next)
			if !ok {
				continue
			}
			rng, ok := nx.Iter.(*ssa.Range)
			if !ok {
				continue
			}
			isStr, ok := rangeKindOf(rng.X.Type())
			if !ok {
				continue
			}
			tt, ok := nx.Type().(*types.Tuple)
			if !ok || tt.Len() != 3 {
				continue
			}
			refs := nx.Referrers()
			if refs == nil {
				continue
			}
			p := &nextPlan{keyT: tt.At(1).Type(), valT: tt.At(2).Type(), isStr: isStr}
			var exs []*ssa.Extract
			good := true
			for _, r := range *refs {
				if _, ok := r.(*ssa.DebugRef); ok {
					continue
				}
				ex, ok := r.(*ssa.Extract)
				if !ok || ex.Index > 2 {
					good = false
					break
				}
				t, ok := extractTarget(l, ex)
				if !ok {
					good = false
					break
				}
				switch ex.Index {
				case 0:
					p.ok = t
				case 1:
					p.key = t
				default:
					p.val = t
				}
				exs = append(exs, ex)
			}
			// ok 分量必须有落点（循环条件）；其余分量允许缺省
			if !good || p.ok.kind == retSkip {
				continue
			}
			cands[nx] = &cand{plan: p, exs: exs}
		}
	}
	// 以 Range 为单位提交：它的全部 Next 使用者都有计划才融合
	committed := map[*ssa.Range]bool{}
	for nx := range cands {
		rng := nx.Iter.(*ssa.Range)
		if _, done := committed[rng]; done {
			continue
		}
		all := true
		if refs := rng.Referrers(); refs != nil {
			for _, r := range *refs {
				if _, ok := r.(*ssa.DebugRef); ok {
					continue
				}
				n2, ok := r.(*ssa.Next)
				if !ok || cands[n2] == nil {
					all = false
					break
				}
			}
		}
		if _, ok := trySlot(l, rng); !ok {
			all = false
		}
		committed[rng] = all
	}
	for nx, c := range cands {
		if !committed[nx.Iter.(*ssa.Range)] {
			continue
		}
		if ce.nextPlans == nil {
			ce.nextPlans = map[*ssa.Next]*nextPlan{}
			ce.rangeFused = map[*ssa.Range]bool{}
		}
		ce.nextPlans[nx] = c.plan
		ce.rangeFused[nx.Iter.(*ssa.Range)] = true
		ce.markExtractsFused(c.exs)
	}
}

// compileRange Range 指令：已融合时创建 *rangeIter（不预解码 []rune），否则保持原路径。
func compileRange(ce *compileEnv, instr *ssa.Range) instrStep {
	if ce == nil || !ce.rangeFused[instr] {
		return func(fr *frame) step { return runRange(fr, instr) }
	}
	l := ce.lay()
	s, _ := trySlot(l, instr)
	gx := operandGetter(l, instr.X)
	return func(fr *frame) step {
		rv := containerValue(gx(fr))
		it := &rangeIter{MapIter: &value.MapIter{}}
		if rv.Kind() == reflect.String {
			it.isStr = true
			it.str = rv.String()
		} else {
			it.m = rv
			it.keys = rv.MapKeys()
		}
		fr.env[s] = it
		return stepNext
	}
}

// rvTargetWriter 把 reflect.Value 写进落点：标量按位模式写寄存器，其余装箱写槽位。
func rvTargetWriter(t retTarget, typ types.Type) func(*frame, reflect.Value) {
	switch t.kind {
	case retReg:
		k, i := scalarOf(typ).kind, t.idx
		return func(fr *frame, rv reflect.Value) { fr.regs[i] = bitsOfRV(rv, k) }
	case retSlot:
		i := t.idx
		return func(fr *frame, rv reflect.Value) { fr.env[i] = value.RValue{Value: rv} }
	}
	return nil
}

func setBool(fr *frame, t retTarget, ok bool) {
	switch t.kind {
	case retReg:
		fr.regs[t.idx] = b2u(ok)
	case retSlot:
		fr.env[t.idx] = value.ValueOf(ok)
	}
}

// compileNextFused 取下一个元素并直接写入 ok / key / val 的落点。
func compileNextFused(ce *compileEnv, instr *ssa.Next, p *nextPlan) instrStep {
	l := ce.lay()
	gi := operandGetter(l, instr.Iter)
	okT := p.ok
	if p.isStr {
		keyT, valT := p.key, p.val
		return func(fr *frame) step {
			it := gi(fr).(*rangeIter)
			if it.pos >= len(it.str) {
				setBool(fr, okT, false)
				return stepNext
			}
			r, w := rune(it.str[it.pos]), 1
			if r >= utf8.RuneSelf {
				r, w = utf8.DecodeRuneInString(it.str[it.pos:])
			}
			if keyT.kind == retReg {
				fr.regs[keyT.idx] = uint64(int64(it.pos))
			} else if keyT.kind == retSlot {
				fr.env[keyT.idx] = value.ValueOf(it.pos)
			}
			if valT.kind == retReg {
				fr.regs[valT.idx] = uint64(int64(r))
			} else if valT.kind == retSlot {
				fr.env[valT.idx] = value.ValueOf(r)
			}
			it.pos += w
			setBool(fr, okT, true)
			return stepNext
		}
	}
	putKey, putVal := rvTargetWriter(p.key, p.keyT), rvTargetWriter(p.val, p.valT)
	return func(fr *frame) step {
		it := gi(fr).(*rangeIter)
		for it.pos < len(it.keys) {
			key := it.keys[it.pos]
			it.pos++
			var val reflect.Value
			if putVal != nil {
				val = it.m.MapIndex(key)
				if !val.IsValid() {
					continue // 迭代期间已被删除的键不再产出
				}
			} else if !it.m.MapIndex(key).IsValid() {
				continue
			}
			if putKey != nil {
				putKey(fr, key)
			}
			if putVal != nil {
				putVal(fr, val)
			}
			setBool(fr, okT, true)
			return stepNext
		}
		setBool(fr, okT, false)
		return stepNext
	}
}
