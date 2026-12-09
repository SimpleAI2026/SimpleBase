// 文件说明：host_test.go — gofunction/host 的接口契约测试
//
// 用法
//
//	go test ./gofunction/host
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/host/host_test.go
//
// 主要符号
//
//	TestSentinels(t *testing.T)

package host

import (
	"errors"
	"testing"
)

func TestSentinels(t *testing.T) {
	for _, err := range []error{ErrHostUnavailable, ErrForbidden, ErrCrossProject} {
		if err == nil || err.Error() == "" {
			t.Fatalf("sentinel %v must carry a message", err)
		}
	}
	if !errors.Is(ErrForbidden, ErrForbidden) {
		t.Fatal("sentinel must compare equal to itself")
	}
	// Rows 是匿名切片别名：调用方可直接构造，无需反射类型对象。
	rows := Rows{{"id": "1"}}
	if len(rows) != 1 || rows[0]["id"] != "1" {
		t.Fatalf("Rows literal = %#v", rows)
	}
}
