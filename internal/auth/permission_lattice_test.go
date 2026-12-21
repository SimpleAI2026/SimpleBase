// 文件说明：permission_lattice_test.go — INV-3 权限格、委托子集与 typed-nil 认证测试
//
// 用法：go test ./internal/auth -run 'TestPermissionLattice|TestTypedNilSessionAuthenticator'
//
// 调用架构：本文件 → Principal / IssueDelegation / AuthMiddlewareWithDelegation。
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func TestPermissionLattice(t *testing.T) {
	all := []Permission{DatabaseRead, DatabaseWrite, DatabaseAdmin, LLMInvoke, ProjectAdmin}
	for mask := 0; mask < 1<<len(all); mask++ {
		set := map[Permission]struct{}{}
		for i, permission := range all {
			if mask&(1<<i) != 0 {
				set[permission] = struct{}{}
			}
		}
		principal := Principal{Permissions: set}
		_, hasAdmin := set[DatabaseAdmin]
		_, hasWrite := set[DatabaseWrite]
		_, hasRead := set[DatabaseRead]
		if got := principal.HasPermission(DatabaseRead); got != (hasRead || hasAdmin) {
			t.Fatalf("mask=%05b read=%v", mask, got)
		}
		if got := principal.HasPermission(DatabaseWrite); got != (hasWrite || hasAdmin) {
			t.Fatalf("mask=%05b write=%v", mask, got)
		}
		for _, permission := range all {
			before := principal.HasPermission(permission)
			_, hadProjectAdmin := set[ProjectAdmin]
			set[ProjectAdmin] = struct{}{}
			if before && !principal.HasPermission(permission) {
				t.Fatalf("mask=%05b 增加权限后丢失 %s", mask, permission)
			}
			if !hadProjectAdmin {
				delete(set, ProjectAdmin)
			}
		}

		now := time.Unix(1700000000, 0)
		caller := Principal{TenantID: "tenant-1", Permissions: set}
		token, err := IssueDelegation("secret", caller, "project-1", "run-1", time.Minute, now)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := VerifyJWT("secret", token, now)
		if err != nil {
			t.Fatal(err)
		}
		delegated, err := PrincipalFromDelegation(claims)
		if err != nil {
			t.Fatal(err)
		}
		for _, permission := range all {
			if delegated.HasPermission(permission) && !caller.HasPermission(permission) {
				t.Fatalf("mask=%05b 委托权限 %s 超出调用方", mask, permission)
			}
		}
	}
}

func TestDelegationRouteGate(t *testing.T) {
	principal := Principal{Delegated: true, Permissions: map[Permission]struct{}{DatabaseRead: {}}}
	extract := func(context.Context) (Principal, bool) { return principal, true }
	for _, test := range []struct {
		name      string
		delegable echo.MiddlewareFunc
		want      int
	}{
		{name: "默认拒绝", want: http.StatusForbidden},
		{name: "显式标记放行", delegable: DelegationMark(), want: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/v1/projects/p1/databases", nil)
			c := e.NewContext(req, httptest.NewRecorder())
			handler := RequireDelegable(DatabaseRead, extract, test.delegable)(func(echo.Context) error { return nil })
			err := handler(c)
			if test.want == 0 && err != nil {
				t.Fatal(err)
			}
			if test.want != 0 {
				var httpErr *echo.HTTPError
				if !errors.As(err, &httpErr) || httpErr.Code != test.want {
					t.Fatalf("错误 = %v，want HTTP %d", err, test.want)
				}
			}
		})
	}
}

type typedNilSession struct{}

func (*typedNilSession) VerifyAccess(string) (JWTClaims, error) {
	panic("typed-nil VerifyAccess 被调用")
}

func (*typedNilSession) PrincipalFromClaims(context.Context, JWTClaims) (Principal, error) {
	panic("typed-nil PrincipalFromClaims 被调用")
}

func TestTypedNilSessionAuthenticator(t *testing.T) {
	var sessions *typedNilSession
	inject := func(ctx context.Context, _ Principal) context.Context { return ctx }
	middleware := AuthMiddlewareWithDelegation(sessions, nil, inject, "secret", nil)
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer a.b.c")
	c := e.NewContext(req, httptest.NewRecorder())
	err := middleware(func(echo.Context) error { return nil })(c)
	var httpErr *echo.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Code != http.StatusUnauthorized {
		t.Fatalf("typed-nil 认证器应返回 401: %v", err)
	}
}
