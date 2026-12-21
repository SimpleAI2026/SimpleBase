// 文件说明：compilefast.go — A1 槽位固化：指令操作数/结果槽位号编译期
// 捕获进执行闭包，运行期直接 env 切片索引，消除 fr.get/fr.set 的
// map[ssa.Value]int 哈希查找。
//
// 设计约束：
//   - 编译期解析 slot 的前提是「该值在本函数布局中注册过」。布局由
//     compileProgram → layoutOf 预热，函数结构此后不可变。
//   - 操作数可能是 *ssa.Const / *ssa.Global / *ssa.Function（不在布局内），
//     此时编译期整体回落慢路径（run 前缀通用函数），不做运行期判断。
//   - 结果槽位：产值指令必在布局中（slotOfMust 语义），编译期确定。
//   - 与 run 前缀通用实现语义完全一致；panic 位置信息仍由外层主循环
//     从 compiledBlock.instrs 取，不受此处拆分影响。
package interp

import (
	"fmt"
	"go/token"
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
	"golang.org/x/tools/go/ssa"
)

// trySlot 返回 v 的槽位号；未注册（ok=false）时调用方回落慢路径。
func trySlot(l *funcLayout, v ssa.Value) (int, bool) {
	if l == nil || v == nil {
		return 0, false
	}
	s, ok := l.slots[v]
	return s, ok
}

// slotGetterOf 把槽位号固化为读取闭包。
func slotGetterOf(s int) func(fr *frame) value.Value {
	return func(fr *frame) value.Value { return fr.env[s] }
}

// constGetter 为常量操作数生成读取闭包（A3 常量烤入）：
// 基础类型编译期求值捕获（SSA 常量不可变）；复合零值每次新建
// （保持 constValueCached 语义——复合常量共享可变内存是语义变化）。
func constGetter(c *ssa.Const) func(fr *frame) value.Value {
	if isBasicType(c.Type()) {
		v := constValue(c)
		return func(*frame) value.Value { return v }
	}
	return func(fr *frame) value.Value { return fr.constValueCached(c) }
}

// operandGetter 解析单操作数：槽位 → 常量 → 慢路径（Global/Function
// 及其他跨函数值）。第三返回值表示生成了慢路径闭包。
func operandGetter(l *funcLayout, v ssa.Value) func(fr *frame) value.Value {
	if s, ok := trySlot(l, v); ok {
		return slotGetterOf(s)
	}
	if r, ok := l.regOf(v); ok {
		// 标量值被对象类指令读取：边界装箱（快路径指令直接用寄存器，不经此处）
		box := l.regCodec[r].box
		return func(fr *frame) value.Value { return box(fr.regs[r]) }
	}
	if c, ok := v.(*ssa.Const); ok && c != nil {
		return constGetter(c)
	}
	key := v
	return func(fr *frame) value.Value { return fr.get(key) }
}

// compileUnOp 同 runUnOp：操作数经 getter 固化，结果槽位编译期解析。
func compileUnOp(ce *compileEnv, instr *ssa.UnOp) instrStep {
	if st := compileScalarUnOp(ce, instr); st != nil {
		return st // 标量一元运算：直接读写寄存器（scalarimm.go）
	}
	if st := compileScalarLoad(ce, instr); st != nil {
		return st // 标量经指针读取：零分配（memscalar.go）
	}
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	s, ok := trySlot(l, instr)
	if instr.Op == token.MUL && scalarOf(instr.Type()).kind == skNone {
		// 非标量解引用必须是值拷贝：视图会让 `a[0], a[1] = a[1], a[0]`
		// 这类先读后写的语句读到被覆盖的值（baseline.md §4.3）。
		// 标量结果落寄存器，fr.set 解箱时本就是拷贝。
		if !ok {
			return func(fr *frame) step {
				fr.set(instr, loadCopy(gx(fr)))
				return stepNext
			}
		}
		return func(fr *frame) step {
			fr.env[s] = loadCopy(gx(fr))
			return stepNext
		}
	}
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, unop(instr, gx(fr)))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = unop(instr, gx(fr))
		return stepNext
	}
}

// loadCopy 解引用并拷贝出独立副本（Go 的赋值语义）。
// 空指针解引用（Elem 无效）与不可导出来源的值保持原有视图行为，
// 让原有的 nil 解引用错误路径与权限边界不变。
func loadCopy(x value.Value) value.Value {
	e := x.RValue().Elem()
	if !e.IsValid() || !e.CanInterface() {
		return value.RValue{Value: e}
	}
	if e.Type() == stringType {
		// 未命名 string 不可变：快照就是它的值，不必 reflect.New 一个单元再 Set
		return value.RValue{Value: reflect.ValueOf(e.String())}
	}
	c := reflect.New(e.Type()).Elem()
	c.Set(e)
	return value.RValue{Value: c}
}

// compileBinOp 二元运算：标量寄存器快路径（scalarops.go）→ 字符串快路径（compilestr.go）
// → 通用 binop 链（指针 / 接口 / complex 等比较与运算）。操作数读取经 getter 固化。
func compileBinOp(ce *compileEnv, instr *ssa.BinOp) instrStep {
	if st := compileScalarBinOp(ce, instr); st != nil {
		return st // 标量寄存器快路径（scalarops.go）
	}
	if st := compileStringBinOp(ce, instr); st != nil {
		return st // 字符串 + / 比较快路径（compilestr.go）
	}
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	gy := operandGetter(l, instr.Y)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, binop(instr, gx(fr), gy(fr)))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = binop(instr, gx(fr), gy(fr))
		return stepNext
	}
}

func compileMakeInterface(ce *compileEnv, instr *ssa.MakeInterface) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, gx(fr))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = gx(fr)
		return stepNext
	}
}

func compileReturn(ce *compileEnv, instr *ssa.Return) instrStep {
	if st := compileScalarReturn(ce, instr); st != nil {
		return st // 单个标量返回值走寄存器通道（scalarops.go）
	}
	switch len(instr.Results) {
	case 0:
		return func(fr *frame) step {
			fr.block = nil
			return stepReturn
		}
	case 1:
		l := ce.lay()
		g := operandGetter(l, instr.Results[0])
		return func(fr *frame) step {
			fr.result = g(fr)
			fr.block = nil
			return stepReturn
		}
	default:
		l := ce.lay()
		gs := make([]func(fr *frame) value.Value, len(instr.Results))
		srcReg := make([]int, len(instr.Results)) // 标量结果的寄存器号；对象类为 -1
		for i, r := range instr.Results {
			gs[i] = operandGetter(l, r)
			srcReg[i] = -1
			if l != nil && scalarOf(r.Type()).isScalar() {
				if reg, ok := l.operandReg(r); ok {
					srcReg[i] = reg
				}
			}
		}
		return func(fr *frame) step {
			if dst := fr.retDst; dst != nil {
				// 调用点已预解析落点：结果直接写进调用方的寄存器 / 槽位（不构造元组）
				c := fr.caller
				for i := range dst {
					switch dst[i].kind {
					case retReg:
						c.regs[dst[i].idx] = fr.regs[srcReg[i]]
					case retSlot:
						c.env[dst[i].idx] = gs[i](fr)
					}
				}
				fr.block = nil
				return stepReturn
			}
			res := make([]value.Value, len(gs))
			for i, g := range gs {
				res[i] = g(fr)
			}
			fr.result = value.ValueOf(res)
			fr.block = nil
			return stepReturn
		}
	}
}

func compileIndexAddr(ce *compileEnv, instr *ssa.IndexAddr) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	gi := indexGetter(l, instr.Index)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, value.RValue{Value: containerValue(gx(fr)).Index(gi(fr)).Addr()})
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = value.RValue{Value: containerValue(gx(fr)).Index(gi(fr)).Addr()}
		return stepNext
	}
}

func compileIndex(ce *compileEnv, instr *ssa.Index) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	gi := indexGetter(l, instr.Index)
	s, ok := trySlot(l, instr)
	var slow instrStep
	if !ok {
		slow = func(fr *frame) step {
			fr.set(instr, value.RValue{Value: containerValue(gx(fr)).Index(gi(fr))})
			return stepNext
		}
	} else {
		slow = func(fr *frame) step {
			fr.env[s] = value.RValue{Value: containerValue(gx(fr)).Index(gi(fr))}
			return stepNext
		}
	}
	if st := compileIndexFast(ce, instr, slow); st != nil {
		return st // 字符串 / 数组值的标量下标快路径（compilemap.go）
	}
	return slow
}

func compileField(ce *compileEnv, instr *ssa.Field) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	idx := reflectFieldIndex(instr.X.Type(), instr.Field)
	if d, isReg := l.regOf(instr); isReg {
		// 标量字段：按位模式直接写寄存器，不经 RValue 装箱再拆箱；非结构体值回落通用 Field
		k := scalarOf(instr.Type()).kind
		return func(fr *frame) step {
			x := gx(fr)
			if rv := x.RValue(); rv.Kind() == reflect.Struct {
				fr.regs[d] = bitsOfRV(rv.Field(idx), k)
				return stepNext
			}
			fr.set(instr, x.Field(idx))
			return stepNext
		}
	}
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, gx(fr).Field(idx))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = gx(fr).Field(idx)
		return stepNext
	}
}

func compileFieldAddr(ce *compileEnv, instr *ssa.FieldAddr) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	idx := reflectFieldIndex(deref(instr.X.Type()), instr.Field)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, value.RValue{Value: gx(fr).RValue().Elem().Field(idx).Addr()})
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = value.RValue{Value: gx(fr).RValue().Elem().Field(idx).Addr()}
		return stepNext
	}
}

// compileStore 槽位固化 Store。Addr 为 Alloc/FreeVar（局部变量地址）
// 时读取与写入都走切片索引；Global/IndexAddr 保持原分支逻辑，
// 仅 Val 经 getter 固化。
func compileStore(ce *compileEnv, instr *ssa.Store) instrStep {
	if st := compileScalarStore(ce, instr); st != nil {
		return st // 标量经指针写入：零分配（memscalar.go）
	}
	l := ce.lay()
	gv := operandGetter(l, instr.Val)
	switch addr := instr.Addr.(type) {
	case *ssa.Alloc, *ssa.FreeVar:
		ps, ok := trySlot(l, instr.Addr)
		if !ok {
			return func(fr *frame) step { return runStore(fr, instr) }
		}
		gp := slotGetterOf(ps)
		return func(fr *frame) step {
			p := gp(fr)
			if p == nil || !p.IsValid() {
				panic(fmt.Sprintf("store: no address for %T: %v", addr, addr.Name()))
			}
			ptr := p.RValue()
			elem := ptr.Elem()
			src := gv(fr).RValue()
			if src.Type().AssignableTo(elem.Type()) {
				elem.Set(src)
			} else {
				elem.Set(src.Convert(elem.Type()))
			}
			return stepNext
		}
	default:
		key := instr.Addr
		if ia, ok := key.(*ssa.IndexAddr); ok {
			// 元素写入：下标与容器读取器在编译期构造（原先每次执行都重新构造）
			gx := operandGetter(l, ia.X)
			gi := indexGetter(l, ia.Index)
			return func(fr *frame) step {
				val := gv(fr)
				containerValue(gx(fr)).Index(gi(fr)).Set(val.RValue())
				return stepNext
			}
		}
		return func(fr *frame) step {
			val := gv(fr)
			switch addr := key.(type) {
			case *ssa.Global:
				fr.program.globalsMu.RLock()
				cell, ok := fr.program.globals[addr]
				fr.program.globalsMu.RUnlock()
				if !ok || cell == nil {
					panic(fmt.Sprintf("store: global %s not initialized", addr.Name()))
				}
				dst := (*cell).RValue()
				src := val.RValue()
				if dst.Kind() == reflect.Ptr {
					if src.Type().AssignableTo(dst.Elem().Type()) {
						dst.Elem().Set(src)
					} else {
						dst.Elem().Set(src.Convert(dst.Elem().Type()))
					}
				} else {
					fr.program.globalsMu.Lock()
					fr.program.globals[addr] = &val
					fr.program.globalsMu.Unlock()
				}
			default:
				addrVal := fr.get(key)
				if addrVal == nil || !addrVal.IsValid() {
					panic(fmt.Sprintf("store: no address for %T: %v", key, key.Name()))
				}
				rv := addrVal.RValue()
				if rv.Kind() != reflect.Ptr {
					panic(fmt.Sprintf("store: address is not pointer: %s", rv.Kind()))
				}
				rv.Elem().Set(val.RValue())
			}
			return stepNext
		}
	}
}

func compileMakeSlice(ce *compileEnv, instr *ssa.MakeSlice) instrStep {
	l := ce.lay()
	gl := operandGetter(l, instr.Len)
	gc := operandGetter(l, instr.Cap)
	st := newSiteType(instr.Type())
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, value.RValue{Value: reflect.MakeSlice(st.reflectType(), int(gl(fr).Int()), int(gc(fr).Int()))})
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = value.RValue{Value: reflect.MakeSlice(st.reflectType(), int(gl(fr).Int()), int(gc(fr).Int()))}
		return stepNext
	}
}

func compileMakeMap(ce *compileEnv, instr *ssa.MakeMap) instrStep {
	l := ce.lay()
	st := newSiteType(instr.Type())
	s, ok := trySlot(l, instr)
	if instr.Reserve == nil {
		if !ok {
			return func(fr *frame) step {
				fr.set(instr, value.RValue{Value: reflect.MakeMap(st.reflectType())})
				return stepNext
			}
		}
		return func(fr *frame) step {
			fr.env[s] = value.RValue{Value: reflect.MakeMap(st.reflectType())}
			return stepNext
		}
	}
	gr := operandGetter(l, instr.Reserve)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, value.RValue{Value: reflect.MakeMapWithSize(st.reflectType(), int(gr(fr).Int()))})
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = value.RValue{Value: reflect.MakeMapWithSize(st.reflectType(), int(gr(fr).Int()))}
		return stepNext
	}
}

func compileMapUpdate(ce *compileEnv, instr *ssa.MapUpdate) instrStep {
	if st := compileMapUpdateFast(ce, instr); st != nil {
		return st // 强类型 map 快路径（compilemap.go）
	}
	l := ce.lay()
	gm := operandGetter(l, instr.Map)
	gk := operandGetter(l, instr.Key)
	gv := operandGetter(l, instr.Value)
	return func(fr *frame) step {
		m := containerValue(gm(fr))
		m.SetMapIndex(gk(fr).RValue(), gv(fr).RValue())
		return stepNext
	}
}

func compileExtract(ce *compileEnv, instr *ssa.Extract) instrStep {
	l := ce.lay()
	gt := operandGetter(l, instr.Tuple)
	idx := instr.Index
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			item := gt(fr).Index(idx)
			if v, ok := item.Interface().(value.Value); ok {
				fr.set(instr, v)
				return stepNext
			}
			fr.set(instr, item)
			return stepNext
		}
	}
	return func(fr *frame) step {
		item := gt(fr).Index(idx)
		if v, ok := item.Interface().(value.Value); ok {
			fr.env[s] = v
			return stepNext
		}
		fr.env[s] = item
		return stepNext
	}
}

func compileConvert(ce *compileEnv, instr *ssa.Convert) instrStep {
	if st := compileScalarConvert(ce, instr); st != nil {
		return st // 标量 ↔ 标量：寄存器内原生转换（scalarconv.go）
	}
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, convSlow(gx(fr).Interface(), instr.Type()))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = convSlow(gx(fr).Interface(), instr.Type())
		return stepNext
	}
}

func compileNext(ce *compileEnv, instr *ssa.Next) instrStep {
	if ce != nil && ce.nextPlans[instr] != nil {
		p := ce.nextPlans[instr]
		return compileNextFused(ce, instr, p) // 融合：直接写 Extract 落点（compilerange.go）
	}
	l := ce.lay()
	gi := operandGetter(l, instr.Iter)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, gi(fr).(*value.MapIter).Next())
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = gi(fr).(*value.MapIter).Next()
		return stepNext
	}
}

func compileChangeType(ce *compileEnv, instr *ssa.ChangeType) instrStep {
	if st := compileScalarChangeType(ce, instr); st != nil {
		return st
	}
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, gx(fr))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = gx(fr)
		return stepNext
	}
}

func compileChangeInterface(ce *compileEnv, instr *ssa.ChangeInterface) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, gx(fr))
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = gx(fr)
		return stepNext
	}
}

func compileMakeChan(ce *compileEnv, instr *ssa.MakeChan) instrStep {
	l := ce.lay()
	gs := operandGetter(l, instr.Size)
	st := newSiteType(instr.Type())
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step {
			fr.set(instr, value.RValue{Value: reflect.MakeChan(st.reflectType(), int(gs(fr).Int()))})
			return stepNext
		}
	}
	return func(fr *frame) step {
		fr.env[s] = value.RValue{Value: reflect.MakeChan(st.reflectType(), int(gs(fr).Int()))}
		return stepNext
	}
}

func compileSend(ce *compileEnv, instr *ssa.Send) instrStep {
	l := ce.lay()
	gc := operandGetter(l, instr.Chan)
	gx := operandGetter(l, instr.X)
	return func(fr *frame) step {
		containerValue(gc(fr)).Send(gx(fr).RValue())
		return stepNext
	}
}

func compilePanic(ce *compileEnv, instr *ssa.Panic) instrStep {
	l := ce.lay()
	gx := operandGetter(l, instr.X)
	return func(fr *frame) step {
		panic(gx(fr).Interface())
	}
}

// compileAlloc 同 runAlloc（仅一条指令体，直接复用逻辑并固化槽位写入）。
func compileAlloc(ce *compileEnv, instr *ssa.Alloc) instrStep {
	l := ce.lay()
	s, ok := trySlot(l, instr)
	if !ok {
		return func(fr *frame) step { return runAlloc(fr, instr) }
	}
	st := newSiteType(deref(instr.Type()))
	return func(fr *frame) step {
		fr.env[s] = st.zero()
		return stepNext
	}
}
