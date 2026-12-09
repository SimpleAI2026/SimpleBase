// 文件说明：sdk.go — gofunction/testdata 中宿主数据 SDK 的脚本级用例
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestTestdataScripts/sdk'
//
// 调用架构
//
//	[上游] 仅测试引用：gofunction/internal/interp
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/testdata/sdk.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host（经宿主注入）
//	[同包] main.go, generics.go 等
//
// 主要符号
//
//	func Query(req map[string]any) interface{}
//	func Exec(req map[string]any) interface{}
//	func KV(req map[string]any) interface{}
//	func Object(req map[string]any) interface{}
//	func Unavailable(req map[string]any) interface{}

//go:build ignore

package main

import "simplebase/sdk"

// Query 经数据 SDK 查询并返回首行首列。
func Query(req map[string]any) interface{} {
	rows, err := sdk.Query(req["sql"].(string), nil)
	if err != nil {
		return err.Error()
	}
	if len(rows) == 0 {
		return "empty"
	}
	return rows[0]["id"]
}

// Exec 经数据 SDK 执行写入并返回影响行数。
func Exec(req map[string]any) interface{} {
	n, err := sdk.Exec(req["sql"].(string), nil)
	if err != nil {
		return err.Error()
	}
	return n
}

// KV 经数据 SDK 读写键值。
func KV(req map[string]any) interface{} {
	if err := sdk.KVSet("k", "v", 0); err != nil {
		return err.Error()
	}
	v, ok, err := sdk.KVGet("k")
	if err != nil {
		return err.Error()
	}
	if !ok {
		return "missing"
	}
	return v
}

// Object 经数据 SDK 写入并读回对象。
func Object(req map[string]any) interface{} {
	if err := sdk.PutObject("probe.json", []byte("payload"), "application/json"); err != nil {
		return err.Error()
	}
	data, err := sdk.GetObject("probe.json")
	if err != nil {
		return err.Error()
	}
	return string(data)
}

// Unavailable 在未注入绑定时返回明确的不可用错误。
func Unavailable(req map[string]any) interface{} {
	_, err := sdk.Query("SELECT 1", nil)
	if err == nil {
		return "unexpected success"
	}
	return err.Error()
}
