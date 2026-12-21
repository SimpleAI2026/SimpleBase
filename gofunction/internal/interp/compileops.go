// 文件说明：compileops.go — 标量结果的转换器（编译期按目标类型选定）
//
// 用法
//
//	intConverter / uintConverter / floatConverter：按目标 reflect.Type 在编译期选定
//	  「原生数值 → value.Value」转换函数，运行期不再做 PkgPath / Kind 判断
//	同包调用：scalar.go（寄存器位模式装箱回 value.Value 时选用）
//
// 调用架构
//
//	scalar.go scalarCodec（编译期选定装箱函数）
//	         │ 解析目标类型
//	         ▼
//	[本文件] compileops.go：返回绑定好目标类型的转换函数
//	         │
//	         ▼
//	valuecache.go intValue / boolValue（小整数单例）
//
// 主要符号
//
//	intConverter(rt reflect.Type) func(int64) value.Value
//	uintConverter(rt reflect.Type) func(uint64) value.Value
//	floatConverter(rt reflect.Type) func(float64) value.Value

package interp

import (
	"reflect"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
)

// intConverter 返回 int64 → rt 的转换函数。
//
// 守卫 rt.PkgPath() == "" 不可省略：Go 中不存在「无名整型」，PkgPath 为空
// 即唯一对应预声明类型；命名类型（time.Weekday/Duration 等，Kind 可能同为
// Int/Int64）必须走 Convert 保持类型标识，否则 switch 比较、方法集、接口
// 断言全部失配（见 convIntTyped）。判断在编译期做一次。
func intConverter(rt reflect.Type) func(int64) value.Value {
	if rt.PkgPath() == "" {
		switch rt.Kind() {
		case reflect.Int:
			return intValue // 小整数走单例缓存（P3-2）
		case reflect.Int64:
			return func(r int64) value.Value { return value.RValue{Value: reflect.ValueOf(r)} }
		case reflect.Int32:
			return func(r int64) value.Value { return value.RValue{Value: reflect.ValueOf(int32(r))} }
		case reflect.Int16:
			return func(r int64) value.Value { return value.RValue{Value: reflect.ValueOf(int16(r))} }
		case reflect.Int8:
			return func(r int64) value.Value { return value.RValue{Value: reflect.ValueOf(int8(r))} }
		}
	}
	return func(r int64) value.Value { return value.RValue{Value: reflect.ValueOf(r).Convert(rt)} }
}

// uintConverter 同 intConverter，用于无符号结果。
func uintConverter(rt reflect.Type) func(uint64) value.Value {
	if rt.PkgPath() == "" {
		switch rt.Kind() {
		case reflect.Uint:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(uint(r))} }
		case reflect.Uint64:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(r)} }
		case reflect.Uint32:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(uint32(r))} }
		case reflect.Uint16:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(uint16(r))} }
		case reflect.Uint8:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(uint8(r))} }
		case reflect.Uintptr:
			return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(uintptr(r))} }
		}
	}
	return func(r uint64) value.Value { return value.RValue{Value: reflect.ValueOf(r).Convert(rt)} }
}

// floatConverter 同 intConverter，用于浮点结果。
func floatConverter(rt reflect.Type) func(float64) value.Value {
	if rt.PkgPath() == "" {
		switch rt.Kind() {
		case reflect.Float64:
			return func(r float64) value.Value { return value.RValue{Value: reflect.ValueOf(r)} }
		case reflect.Float32:
			return func(r float64) value.Value { return value.RValue{Value: reflect.ValueOf(float32(r))} }
		}
	}
	return func(r float64) value.Value { return value.RValue{Value: reflect.ValueOf(r).Convert(rt)} }
}
