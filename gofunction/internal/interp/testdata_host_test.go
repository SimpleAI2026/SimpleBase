// 文件说明：testdata_host_test.go — testdata 脚本用例使用的宿主绑定桩
//
// 用法
//
//	go test ./gofunction/internal/interp -run 'TestTestdataScripts'
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/internal/interp/testdata_host_test.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host
//
// 主要符号
//
//	type testdataHost
//	func (h *testdataHost) Query(ctx, sql, args)

package interp

import (
	"context"
	"errors"
	"strings"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
)

// testdataHost 是脚本级用例的宿主绑定桩：记录调用、模拟 SQL 守卫与只读拒绝。
type testdataHost struct {
	queries  []string
	readOnly bool
}

func (h *testdataHost) ProjectID() string { return "testdata" }

func (h *testdataHost) Query(_ context.Context, sql string, _ []any) ([]map[string]any, error) {
	if strings.Contains(sql, ";") {
		return nil, errors.New("sqlguard: multi-statement rejected")
	}
	if strings.Contains(sql, "\x00") {
		return nil, errors.New("sqlguard: NUL byte rejected")
	}
	h.queries = append(h.queries, sql)
	return []map[string]any{{"id": "row-1"}}, nil
}

func (h *testdataHost) Exec(_ context.Context, sql string, _ []any) (int64, error) {
	if h.readOnly {
		return 0, host.ErrForbidden
	}
	h.queries = append(h.queries, sql)
	return 1, nil
}

func (h *testdataHost) KVGet(_ context.Context, key string) (string, bool, error) {
	return "v", true, nil
}

func (h *testdataHost) KVSet(_ context.Context, _, _ string, _ int) error { return nil }

func (h *testdataHost) PutObject(_ context.Context, _ string, _ []byte, _ string) error { return nil }

func (h *testdataHost) GetObject(_ context.Context, _ string) ([]byte, error) {
	return []byte("payload"), nil
}
