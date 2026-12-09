// 文件说明：std_sdk.go — gofunction/packages 的 simplebase/sdk 宿主绑定
//
// 用法
//
//	脚本侧：import "simplebase/sdk"；sdk.Query("SELECT ...") 等
//	同包调用：funcObj() → packages.go
//
// 调用架构
//
//	[上游] gofunction/internal/interp（首参注入 host）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/packages/std_sdk.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host
//	[同包] packages.go
//	[关键引用] funcObj() ← packages.go
//
// 主要符号
//
//	stdSDK()

package packages

import (
	"context"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/gofunction/importer"
)

// declared 类型给出脚本侧可见的签名（不含宿主绑定首参）。
var (
	declaredProjectID = func() string { return "" }
	declaredQuery     = func(sql string, args []any) ([]map[string]any, error) { return nil, nil }
	declaredExec      = func(sql string, args []any) (int64, error) { return 0, nil }
	declaredKVGet     = func(key string) (string, bool, error) { return "", false, nil }
	declaredKVSet     = func(key, value string, ttlSeconds int) error { return nil }
	declaredPutObject = func(key string, data []byte, contentType string) error { return nil }
	declaredGetObject = func(key string) ([]byte, error) { return nil, nil }
)

// sdkPath 是脚本导入数据 SDK 时使用的路径。
const sdkPath = "simplebase/sdk"

// stdSDK 注册 simplebase/sdk 的全部导出函数。
//
// 每个函数的第 0 个形参都是 host.Host：interp 在调用前把本次 Context 携带
// 的绑定注入到该位置，脚本按普通函数调用（见 design §1.2 首参注入）。
// 绑定为 nil 时函数返回 host.ErrHostUnavailable，不返回空值冒充成功。
func stdSDK() []*importer.Object {
	return []*importer.Object{
		hostedFuncObj("ProjectID", sdkProjectID, declaredProjectID),
		hostedFuncObj("Query", sdkQuery, declaredQuery),
		hostedFuncObj("Exec", sdkExec, declaredExec),
		hostedFuncObj("KVGet", sdkKVGet, declaredKVGet),
		hostedFuncObj("KVSet", sdkKVSet, declaredKVSet),
		hostedFuncObj("PutObject", sdkPutObject, declaredPutObject),
		hostedFuncObj("GetObject", sdkGetObject, declaredGetObject),
		constObj("ErrHostUnavailable", host.ErrHostUnavailable.Error()),
		constObj("ErrForbidden", host.ErrForbidden.Error()),
	}
}

func sdkProjectID(h host.Host) string {
	if h == nil {
		return ""
	}
	return h.ProjectID()
}

func sdkQuery(h host.Host, sql string, args []any) ([]map[string]any, error) {
	if h == nil {
		return nil, host.ErrHostUnavailable
	}
	return h.Query(context.Background(), sql, args)
}

func sdkExec(h host.Host, sql string, args []any) (int64, error) {
	if h == nil {
		return 0, host.ErrHostUnavailable
	}
	return h.Exec(context.Background(), sql, args)
}

func sdkKVGet(h host.Host, key string) (string, bool, error) {
	if h == nil {
		return "", false, host.ErrHostUnavailable
	}
	return h.KVGet(context.Background(), key)
}

func sdkKVSet(h host.Host, key, value string, ttlSeconds int) error {
	if h == nil {
		return host.ErrHostUnavailable
	}
	return h.KVSet(context.Background(), key, value, ttlSeconds)
}

func sdkPutObject(h host.Host, key string, data []byte, contentType string) error {
	if h == nil {
		return host.ErrHostUnavailable
	}
	return h.PutObject(context.Background(), key, data, contentType)
}

func sdkGetObject(h host.Host, key string) ([]byte, error) {
	if h == nil {
		return nil, host.ErrHostUnavailable
	}
	return h.GetObject(context.Background(), key)
}
