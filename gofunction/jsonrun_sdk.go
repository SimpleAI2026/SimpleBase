// 文件说明：jsonrun_sdk.go — gofunction 对外暴露带宿主绑定的执行入口
//
// 用法
//
//	RunJSONWithOptions(ctx, seqid, fname, source, funcName, body, opts)  // 注入宿主绑定后执行
//	type Options struct{ Host host.Host }  // Options 配置一次执行
//
// 调用架构
//
//	[上游] internal/functionrun, internal/app 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/jsonrun_sdk.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/internal/interp
//	[同包] jsonrun.go
//
// 主要符号
//
//	type Options
//	func RunJSONWithOptions(ctx context.Context, seqid, fname, source, funcName string, body []byte, opts Options) ([]byte, error)

package gofunction

import (
	"context"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/gofunction/internal/interp"
)

// Host 与 HostRows 转发宿主绑定契约，调用方只需导入模块根门面。
type (
	Host     = host.Host
	HostRows = host.Rows
)

var (
	ErrHostUnavailable = host.ErrHostUnavailable
	ErrForbidden       = host.ErrForbidden
)

// Options 配置一次云函数执行的可选宿主绑定。
type Options struct {
	// Host 是本次调用的数据绑定（simplebase/sdk 的后端），可为 nil。
	Host Host
}

// RunJSONWithOptions 编译并执行 funcName，并注入宿主数据绑定。
// 与 RunJSON 共用编译缓存；绑定只存在于本次 Context，不会跨请求共享。
func RunJSONWithOptions(ctx context.Context, seqid, fname, source, funcName string, body []byte, opts Options) ([]byte, error) {
	return interp.RunJSONWithOptions(ctx, seqid, fname, source, funcName, body, interp.RunOptions{Host: opts.Host})
}
