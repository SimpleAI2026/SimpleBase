// 文件说明：sqlguard.go — gofunction/testdata 中 SQL 守卫拒绝场景的脚本级用例
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestTestdataScripts/sqlguard'
//
// 调用架构
//
//	[上游] 仅测试引用：gofunction/internal/interp
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/testdata/sqlguard.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host（经宿主注入，桩内做校验）
//	[同包] sdk.go
//
// 主要符号
//
//	func RejectMultiStatement(req map[string]any) interface{}
//	func RejectNUL(req map[string]any) interface{}
//	func RejectWriteOnReadOnly(req map[string]any) interface{}

//go:build ignore

package main

import (
	"strings"

	"simplebase/sdk"
)

// RejectMultiStatement 提交分号分隔的多条语句，期望被拒绝。
func RejectMultiStatement(req map[string]any) interface{} {
	_, err := sdk.Query("SELECT 1; DROP TABLE tasks", nil)
	if err == nil {
		return "accepted"
	}
	if strings.Contains(err.Error(), "multi") || strings.Contains(err.Error(), "statement") {
		return "rejected"
	}
	return err.Error()
}

// RejectNUL 提交含 NUL 字节的语句，期望被拒绝。
func RejectNUL(req map[string]any) interface{} {
	_, err := sdk.Query("SELECT 1\x00", nil)
	if err == nil {
		return "accepted"
	}
	return "rejected"
}

// RejectWriteOnReadOnly 只读主体提交写入，期望被拒绝。
func RejectWriteOnReadOnly(req map[string]any) interface{} {
	_, err := sdk.Exec("DELETE FROM tasks", nil)
	if err == nil {
		return "accepted"
	}
	if strings.Contains(err.Error(), "permission") {
		return "rejected"
	}
	return err.Error()
}
