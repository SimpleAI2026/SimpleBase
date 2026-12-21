// 文件说明：compilemap.go — map 的 Lookup / MapUpdate 与字符串 / 数组 Index 快路径（accelerate-gofunction-interpreter 任务 5.1/5.3）
//
// 用法
//
//	compileLookup(ce, instr) instrStep       // 取代 runLookup 的 step 化版本
//	compileMapUpdateFast(ce, instr) instrStep // compileMapUpdate 的强类型快路径，不适用时返回 nil
//
// 调用架构
//
//	[上游] compile.go（指令分派）、compilefast.go（compileMapUpdate）
//	         │ 调用
//	         ▼
//	[本文件] gofunction/internal/interp/compilemap.go
//	         │ 依赖
//	         ▼
//	[下游] compilecall.go（tupleTargets / retTarget）、scalar.go、gofunction/value
//
// 设计（design.md D8）
//
//	键 / 值类型恰为 int、string、float64、bool 的 map，编译期选定泛型闭包，运行期用一次类型断言
//	m.Interface().(map[K]V) 取得强类型 map 后直接读写（map 是指针形值，Interface() 不分配）；
//	断言失败（命名类型 map、含未导出字段的反射值等）、nil 接口一律回落反射路径，语义与文案不变。
//	comma-ok 的 Lookup 在全部使用者都是同块 Extract 时直接写进它们的落点，Extract 不再生成 step。
//	字符串 / 数组值的 Index（compileIndexFast）只处理「下标在范围内」的常规情形；
//	越界交回反射路径产生原有文案（reflect: string index out of range）。
//
// 主要符号
//
//	type fastKind / fastKindOf(t types.Type) fastKind
//	compileLookup(ce *compileEnv, instr *ssa.Lookup) instrStep
//	compileMapUpdateFast(ce *compileEnv, instr *ssa.MapUpdate) instrStep
//	compileIndexFast(ce *compileEnv, instr *ssa.Index, slow instrStep) instrStep
//	storeTarget(fr *frame, t retTarget, v value.Value)
//	reflectLookup(m reflect.Value, key value.Value) (value.Value, bool)

package interp

import (
	"go/types"
	"math"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// fastKind 快路径支持的 map 键 / 值基础类型（必须是未命名的预声明类型）。
type fastKind uint8

const (
	fkNone fastKind = iota
	fkInt
	fkString
	fkFloat64
	fkBool
)

// fastKindOf 只认「预声明类型本身」；命名类型（type K int）返回 fkNone，
// 因为其 reflect 类型不是 int，强类型 map 断言必然失败。
func fastKindOf(t types.Type) fastKind {
	b, ok := t.(*types.Basic)
	if !ok {
		return fkNone
	}
	switch b.Kind() {
	case types.Int:
		return fkInt
	case types.String:
		return fkString
	case types.Float64:
		return fkFloat64
	case types.Bool:
		return fkBool
	}
	return fkNone
}

// reflectLookup 反射版 map 取值：键不存在时返回元素类型零值与 false（与 runLookup 一致）。
func reflectLookup(m reflect.Value, key value.Value) (value.Value, bool) {
	mv := m.MapIndex(key.RValue())
	if !mv.IsValid() {
		return value.RValue{Value: reflect.Zero(m.Type().Elem())}, false
	}
	return value.RValue{Value: mv}, true
}

// storeTarget 把装箱值写入多返回值落点（寄存器经 codec 拆箱，槽位直接存）。
func storeTarget(fr *frame, t retTarget, v value.Value) {
	switch t.kind {
	case retReg:
		fr.regs[t.idx] = t.codec.unbox(v)
	case retSlot:
		fr.env[t.idx] = v
	}
}

// ---- 操作数读取器（强类型） ----

func intReader(l *funcLayout, v ssa.Value) func(*frame) int {
	if scalarOf(v.Type()) != (scalarType{skSigned, 64}) {
		return nil
	}
	r, ok := l.operandReg(v)
	if !ok {
		return nil
	}
	return func(fr *frame) int { return int(int64(fr.regs[r])) }
}

func float64Reader(l *funcLayout, v ssa.Value) func(*frame) float64 {
	if scalarOf(v.Type()) != (scalarType{skFloat64, 64}) {
		return nil
	}
	r, ok := l.operandReg(v)
	if !ok {
		return nil
	}
	return func(fr *frame) float64 { return math.Float64frombits(fr.regs[r]) }
}

func boolReader(l *funcLayout, v ssa.Value) func(*frame) bool {
	if scalarOf(v.Type()) != (scalarType{skBool, 8}) {
		return nil
	}
	r, ok := l.operandReg(v)
	if !ok {
		return nil
	}
	return func(fr *frame) bool { return fr.regs[r] != 0 }
}

func stringReader(l *funcLayout, v ssa.Value) func(*frame) string {
	if b, ok := v.Type().Underlying().(*types.Basic); !ok || b.Kind() != types.String {
		return nil
	}
	g := operandGetter(l, v)
	return func(fr *frame) string { return g(fr).RValue().String() }
}

// ---- 结果写入器（强类型 → 落点） ----

func intWriter(t retTarget) func(*frame, int) {
	switch t.kind {
	case retReg:
		i := t.idx
		return func(fr *frame, v int) { fr.regs[i] = uint64(int64(v)) }
	case retSlot:
		i := t.idx
		return func(fr *frame, v int) { fr.env[i] = value.ValueOf(v) }
	}
	return func(*frame, int) {}
}

func float64Writer(t retTarget) func(*frame, float64) {
	switch t.kind {
	case retReg:
		i := t.idx
		return func(fr *frame, v float64) { fr.regs[i] = math.Float64bits(v) }
	case retSlot:
		i := t.idx
		return func(fr *frame, v float64) { fr.env[i] = value.ValueOf(v) }
	}
	return func(*frame, float64) {}
}

func boolWriter(t retTarget) func(*frame, bool) {
	switch t.kind {
	case retReg:
		i := t.idx
		return func(fr *frame, v bool) {
			if v {
				fr.regs[i] = 1
			} else {
				fr.regs[i] = 0
			}
		}
	case retSlot:
		i := t.idx
		return func(fr *frame, v bool) { fr.env[i] = value.ValueOf(v) }
	}
	return func(*frame, bool) {}
}

func stringWriter(t retTarget) func(*frame, string) {
	switch t.kind {
	case retReg:
		// string 不是标量类，正常不会落到寄存器；保险起见走通用装箱路径
		i, c := t.idx, t.codec
		return func(fr *frame, v string) { fr.regs[i] = c.unbox(value.ValueOf(v)) }
	case retSlot:
		i := t.idx
		return func(fr *frame, v string) { fr.env[i] = value.ValueOf(v) }
	}
	return func(*frame, string) {}
}

// indexGetter 整数下标操作数读取器：寄存器操作数直接读位模式（有符号 / 无符号规范化后都能
// 直接转 int），其余经装箱值读取。
func indexGetter(l *funcLayout, v ssa.Value) func(*frame) int {
	if r, ok := l.operandReg(v); ok {
		return func(fr *frame) int { return int(fr.regs[r]) }
	}
	g := operandGetter(l, v)
	return func(fr *frame) int { return int(g(fr).Int()) }
}

// ---- Lookup ----

// lookupTargets 解析 Lookup 结果的落点。非 comma-ok：结果自身的寄存器 / 槽位；
// comma-ok：全部使用者都是同块 Extract 时取它们的落点（返回这些 Extract 以便融合）。
func lookupTargets(l *funcLayout, instr *ssa.Lookup) (val, ok retTarget, exs []*ssa.Extract, good bool) {
	if !instr.CommaOk {
		if r, has := l.regOf(instr); has {
			return retTarget{kind: retReg, idx: r, codec: l.regCodec[r]}, retTarget{}, nil, true
		}
		if s, has := trySlot(l, instr); has {
			return retTarget{kind: retSlot, idx: s}, retTarget{}, nil, true
		}
		return retTarget{}, retTarget{}, nil, false
	}
	dsts, exs := tupleTargets(l, instr)
	if dsts == nil || len(dsts) != 2 {
		return retTarget{}, retTarget{}, nil, false
	}
	return dsts[0], dsts[1], exs, true
}

func compileLookup(ce *compileEnv, instr *ssa.Lookup) instrStep {
	legacy := func(fr *frame) step { return runLookup(fr, instr) }
	l := ce.lay()
	if l == nil {
		return legacy
	}
	mt, ok := instr.X.Type().Underlying().(*types.Map)
	if !ok {
		return legacy
	}
	val, okT, exs, good := lookupTargets(l, instr)
	if !good {
		return legacy
	}
	gm := operandGetter(l, instr.X)
	gk := operandGetter(l, instr.Index)
	// 反射兜底：落点已解析、Extract 可能已被融合，所以兜底必须直接写落点。
	slow := func(fr *frame) step {
		v, found := reflectLookup(containerValue(gm(fr)), gk(fr))
		storeTarget(fr, val, v)
		if okT.kind != retSkip {
			storeTarget(fr, okT, value.ValueOf(found))
		}
		return stepNext
	}
	fused := func(st instrStep) instrStep {
		ce.markExtractsFused(exs)
		return st
	}
	if fastKindOf(mt.Key()) == fkNone || fastKindOf(mt.Elem()) == fkNone {
		return fused(slow)
	}
	kk, vk := fastKindOf(mt.Key()), fastKindOf(mt.Elem())
	var okW func(*frame, bool)
	if okT.kind != retSkip {
		okW = boolWriter(okT)
	}
	switch kk {
	case fkInt:
		key := intReader(l, instr.Index)
		if key == nil {
			return fused(slow)
		}
		switch vk {
		case fkInt:
			return fused(lookupStep[int, int](gm, key, intWriter(val), okW, slow))
		case fkString:
			return fused(lookupStep[int, string](gm, key, stringWriter(val), okW, slow))
		case fkFloat64:
			return fused(lookupStep[int, float64](gm, key, float64Writer(val), okW, slow))
		case fkBool:
			return fused(lookupStep[int, bool](gm, key, boolWriter(val), okW, slow))
		}
	case fkString:
		key := stringReader(l, instr.Index)
		if key == nil {
			return fused(slow)
		}
		switch vk {
		case fkInt:
			return fused(lookupStep[string, int](gm, key, intWriter(val), okW, slow))
		case fkString:
			return fused(lookupStep[string, string](gm, key, stringWriter(val), okW, slow))
		case fkFloat64:
			return fused(lookupStep[string, float64](gm, key, float64Writer(val), okW, slow))
		case fkBool:
			return fused(lookupStep[string, bool](gm, key, boolWriter(val), okW, slow))
		}
	}
	return fused(slow)
}

// lookupStep 强类型 map 取值：断言成功走直接读，否则整体交给反射兜底。
func lookupStep[K comparable, V any](
	gm func(*frame) value.Value,
	key func(*frame) K,
	putV func(*frame, V),
	putOK func(*frame, bool),
	slow instrStep,
) instrStep {
	if putOK == nil {
		return func(fr *frame) step {
			mv := containerValue(gm(fr))
			if mv.IsValid() && mv.CanInterface() {
				if mm, ok := mv.Interface().(map[K]V); ok {
					putV(fr, mm[key(fr)])
					return stepNext
				}
			}
			return slow(fr)
		}
	}
	return func(fr *frame) step {
		mv := containerValue(gm(fr))
		if mv.IsValid() && mv.CanInterface() {
			if mm, ok := mv.Interface().(map[K]V); ok {
				v, found := mm[key(fr)]
				putV(fr, v)
				putOK(fr, found)
				return stepNext
			}
		}
		return slow(fr)
	}
}

// compileIndexFast `*ssa.Index`（字符串下标、数组值下标）且结果是寄存器标量时的快路径：
// 下标在范围内直接读；越界 / 非常规值交回 slow（反射版），由反射产生原有的 panic 文案
// （reflect: string index out of range / reflect: array index out of range）。
// 不适用时返回 nil，调用方使用反射版。
func compileIndexFast(ce *compileEnv, instr *ssa.Index, slow instrStep) instrStep {
	l := ce.lay()
	if l == nil {
		return nil
	}
	d, hasReg := l.regOf(instr)
	idx := intReader(l, instr.Index)
	if !hasReg || idx == nil {
		return nil
	}
	gx := operandGetter(l, instr.X)
	if b, ok := instr.X.Type().Underlying().(*types.Basic); ok && b.Kind() == types.String {
		return func(fr *frame) step {
			rv := gx(fr).RValue()
			if rv.Kind() == reflect.String {
				str := rv.String()
				if i := idx(fr); uint(i) < uint(len(str)) {
					fr.regs[d] = uint64(str[i])
					return stepNext
				}
			}
			return slow(fr)
		}
	}
	if _, ok := instr.X.Type().Underlying().(*types.Array); ok {
		k := scalarOf(instr.Type()).kind
		if k == skNone {
			return nil
		}
		return func(fr *frame) step {
			rv := containerValue(gx(fr))
			if rv.Kind() == reflect.Array {
				if i := idx(fr); uint(i) < uint(rv.Len()) {
					fr.regs[d] = bitsOfRV(rv.Index(i), k)
					return stepNext
				}
			}
			return slow(fr)
		}
	}
	return nil
}

// ---- MapUpdate ----

// compileMapUpdateFast m[k] = v 的强类型快路径；类型不适用时返回 nil（调用方用反射版）。
func compileMapUpdateFast(ce *compileEnv, instr *ssa.MapUpdate) instrStep {
	l := ce.lay()
	if l == nil {
		return nil
	}
	mt, ok := instr.Map.Type().Underlying().(*types.Map)
	if !ok {
		return nil
	}
	kk, vk := fastKindOf(mt.Key()), fastKindOf(mt.Elem())
	if kk == fkNone || vk == fkNone {
		return nil
	}
	gm := operandGetter(l, instr.Map)
	gk := operandGetter(l, instr.Key)
	gv := operandGetter(l, instr.Value)
	// 反射兜底（含 nil map 写入：反射层产生原有的 "assignment to entry in nil map"）
	slow := func(fr *frame) step {
		containerValue(gm(fr)).SetMapIndex(gk(fr).RValue(), gv(fr).RValue())
		return stepNext
	}
	switch kk {
	case fkInt:
		key := intReader(l, instr.Key)
		if key == nil {
			return nil
		}
		switch vk {
		case fkInt:
			if v := intReader(l, instr.Value); v != nil {
				return updateStep[int, int](gm, key, v, slow)
			}
		case fkString:
			if v := stringReader(l, instr.Value); v != nil {
				return updateStep[int, string](gm, key, v, slow)
			}
		case fkFloat64:
			if v := float64Reader(l, instr.Value); v != nil {
				return updateStep[int, float64](gm, key, v, slow)
			}
		case fkBool:
			if v := boolReader(l, instr.Value); v != nil {
				return updateStep[int, bool](gm, key, v, slow)
			}
		}
	case fkString:
		key := stringReader(l, instr.Key)
		if key == nil {
			return nil
		}
		switch vk {
		case fkInt:
			if v := intReader(l, instr.Value); v != nil {
				return updateStep[string, int](gm, key, v, slow)
			}
		case fkString:
			if v := stringReader(l, instr.Value); v != nil {
				return updateStep[string, string](gm, key, v, slow)
			}
		case fkFloat64:
			if v := float64Reader(l, instr.Value); v != nil {
				return updateStep[string, float64](gm, key, v, slow)
			}
		case fkBool:
			if v := boolReader(l, instr.Value); v != nil {
				return updateStep[string, bool](gm, key, v, slow)
			}
		}
	}
	return nil
}

// updateStep 强类型 map 写入：仅在断言成功且 map 非 nil 时直接写；
// nil map / 类型不符交给反射兜底，保持原有 panic 文案。
func updateStep[K comparable, V any](
	gm func(*frame) value.Value,
	key func(*frame) K,
	val func(*frame) V,
	slow instrStep,
) instrStep {
	return func(fr *frame) step {
		mv := containerValue(gm(fr))
		if mv.IsValid() && mv.CanInterface() {
			if mm, ok := mv.Interface().(map[K]V); ok && mm != nil {
				mm[key(fr)] = val(fr)
				return stepNext
			}
		}
		return slow(fr)
	}
}

// compileSlice `x[lo:hi:max]`：编译期构造操作数读取器，运行期直接调用 reflect 的 Slice / Slice3
// （越界文案由 reflect 产生，与 runSlice 一致）。
func compileSlice(ce *compileEnv, instr *ssa.Slice) instrStep {
	legacy := func(fr *frame) step { return runSlice(fr, instr) }
	l := ce.lay()
	if l == nil {
		return legacy
	}
	s, ok := trySlot(l, instr)
	if !ok {
		return legacy
	}
	gx := operandGetter(l, instr.X)
	var lo, hi, mx func(*frame) int
	if instr.Low != nil {
		lo = indexGetter(l, instr.Low)
	}
	if instr.High != nil {
		hi = indexGetter(l, instr.High)
	}
	if instr.Max != nil {
		mx = indexGetter(l, instr.Max)
	}
	return func(fr *frame) step {
		x := containerValue(gx(fr))
		a, b := 0, x.Len()
		if lo != nil {
			a = lo(fr)
		}
		if hi != nil {
			b = hi(fr)
		}
		if mx != nil {
			fr.env[s] = value.RValue{Value: x.Slice3(a, b, mx(fr))}
		} else {
			fr.env[s] = value.RValue{Value: x.Slice(a, b)}
		}
		return stepNext
	}
}
