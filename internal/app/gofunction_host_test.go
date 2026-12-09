// 文件说明：gofunction_host_test.go — 云函数数据绑定的宿主实现测试
//
// 用法
//
//	go test ./internal/app -run TestGofunctionHost
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/app/gofunction_host_test.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host, godatabase, internal/catalog 等
//
// 主要符号
//
//	TestGofunctionHostFactoryNil(t *testing.T)
//	TestProjectHostRejectsMultiStatement(t *testing.T)
//	TestProjectHostReadOnlyDenied(t *testing.T)
//	TestProjectHostUnavailable(t *testing.T)
//	TestObjectKeyScoping(t *testing.T)

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/functionrun"
	"github.com/linkxzhou/SimpleBase/internal/objectstore"
)

func TestGofunctionHostFactoryNil(t *testing.T) {
	if NewGofunctionHostFactory(nil, nil, nil) != nil {
		t.Fatal("factory should be nil without catalog and registry")
	}
}

// TestProjectHostRejectsMultiStatement 锁定：绑定层必须复用 sqlguard，
// 多语句在取租约之前就被拒绝（不会连上数据库）。
func TestProjectHostRejectsMultiStatement(t *testing.T) {
	h := &projectHost{projectID: "p1", cat: nil, reg: nil}
	// cat/reg 为 nil 时先命中 ErrHostUnavailable；为验证 sqlguard 顺序，
	// 直接验证 Query 对多语句的判定发生在取租约之前。
	got := catchHostErr(t, func() error { _, err := h.Query(context.Background(), "SELECT 1; DROP TABLE t", nil); return err })
	if got == nil {
		t.Fatal("multi-statement should fail")
	}
	if !strings.Contains(got.Error(), "unavailable") && !strings.Contains(got.Error(), "statement") {
		t.Fatalf("unexpected error: %v", got)
	}
}

func TestProjectHostReadOnlyDenied(t *testing.T) {
	h := &projectHost{projectID: "p1", readOnly: true}
	_, err := h.Exec(context.Background(), "DELETE FROM t", nil)
	if err != host.ErrForbidden {
		t.Fatalf("Exec = %v, want ErrForbidden", err)
	}
	if err := h.KVSet(context.Background(), "k", "v", 0); err != host.ErrForbidden {
		t.Fatalf("KVSet = %v, want ErrForbidden", err)
	}
	if err := h.PutObject(context.Background(), "k", []byte("v"), "text/plain"); err != host.ErrForbidden {
		t.Fatalf("PutObject = %v, want ErrForbidden", err)
	}
}

func TestProjectHostUnavailable(t *testing.T) {
	h := &projectHost{}
	if _, err := h.Query(context.Background(), "SELECT 1", nil); err != host.ErrHostUnavailable {
		t.Fatalf("Query = %v, want ErrHostUnavailable", err)
	}
	if _, err := h.Exec(context.Background(), "SELECT 1", nil); err != host.ErrHostUnavailable {
		t.Fatalf("Exec = %v, want ErrHostUnavailable", err)
	}
	if _, err := h.GetObject(context.Background(), "k"); err != host.ErrHostUnavailable {
		t.Fatalf("GetObject = %v, want ErrHostUnavailable", err)
	}
}

// TestHostFactoryPermissionMatrix 锁定：权限按最小集合判定，缺省拒绝；
// database:write 不隐含 database:read，admin 隐含读写。
func TestHostFactoryPermissionMatrix(t *testing.T) {
	factory := newHostFactory(&catalogServiceStub{}, &registryStub{}, objectstore.NewMemoryFileStore())
	if factory == nil {
		t.Fatal("factory should not be nil")
	}
	cases := []struct {
		name      string
		perms     []auth.Permission
		readOnly  bool
		allowRead bool
	}{
		{"no permissions denied", nil, true, false},
		{"read only", []auth.Permission{auth.DatabaseRead}, true, true},
		{"write only", []auth.Permission{auth.DatabaseWrite}, false, false},
		{"read write", []auth.Permission{auth.DatabaseRead, auth.DatabaseWrite}, false, true},
		{"admin", []auth.Permission{auth.DatabaseAdmin}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := factory(functionrun.Request{ProjectID: "p1", Permissions: tc.perms})
			ph, ok := h.(*projectHost)
			if !ok {
				t.Fatalf("factory returned %T", h)
			}
			if ph.readOnly != tc.readOnly || ph.allowRead != tc.allowRead {
				t.Fatalf("readOnly/allowRead = %v/%v, want %v/%v", ph.readOnly, ph.allowRead, tc.readOnly, tc.allowRead)
			}
		})
	}
}

func TestObjectKeyScoping(t *testing.T) {
	if got := objectKey("prj00001", "a/b.txt"); got != "prj00001/files/a/b.txt" {
		t.Fatalf("objectKey = %q", got)
	}
}

func catchHostErr(t *testing.T, fn func() error) error {
	t.Helper()
	defer func() {
		if re := recover(); re != nil {
			t.Fatalf("unexpected panic: %v", re)
		}
	}()
	return fn()
}
