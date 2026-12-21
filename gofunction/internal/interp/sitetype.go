// 文件说明：sitetype.go — 指令站点的 reflect.Type 惰性缓存（accelerate-gofunction-interpreter 任务 5.2）
//
// 用法
//
//	st := newSiteType(elemType)   // 编译期：只记录 go/types 类型，不解析
//	v := st.zero()                // 运行期：首次解析 reflect.Type 并缓存在站点上，之后只是一次原子读
//
// 调用架构
//
//	[上游] compilefast.go（Alloc / MakeSlice / MakeMap / MakeChan）、call.go（局部变量零值）
//	         │ 创建 / 调用
//	         ▼
//	[本文件] gofunction/internal/interp/sitetype.go
//	         │ 依赖
//	         ▼
//	[下游] type.go（typeChange）、gofunction/value
//
// 为什么不用 typeChangeCached：它的键是 go/types 指针，全局、无界、只增不删；
// 且 typeChange 内的 importer.GetExternalType 每次都做 types.TypeString（大量分配）。
// 站点缓存把解析结果挂在编译产物上，随 Program 一起回收，不增长全局表。
// 并发：值只写一次且写入的是同一个类型（幂等），读写均为原子操作。
//
// 主要符号
//
//	type siteType struct {…}
//	newSiteType(t types.Type) *siteType
//	(s *siteType) reflectType() reflect.Type
//	(s *siteType) zero() value.Value

package interp

import (
	"go/types"
	"reflect"
	"sync/atomic"

	"github.com/linkxzhou/SimpleBase/gofunction/value"
)

// siteType 一个指令站点绑定的类型。解析失败（typeChange panic）时不缓存，
// 每次执行重新 panic，与改造前的错误行为一致。
type siteType struct {
	t  types.Type
	rt atomic.Pointer[reflect.Type]
}

func newSiteType(t types.Type) *siteType { return &siteType{t: t} }

// reflectType 返回站点类型对应的 reflect.Type（首次调用时解析）。
func (s *siteType) reflectType() reflect.Type {
	if p := s.rt.Load(); p != nil {
		return *p
	}
	rt := typeChange(s.t)
	s.rt.Store(&rt)
	return rt
}

// zero 返回该类型的零值指针包装（等价于 zero(t)，调用方通过 Elem() 取值）。
func (s *siteType) zero() value.Value {
	return value.RValue{Value: reflect.New(s.reflectType())}
}
