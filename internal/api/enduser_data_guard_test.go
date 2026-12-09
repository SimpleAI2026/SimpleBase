// 文件说明：enduser_data_guard_test.go — 终端用户六路由白名单、跨项目与平台通道拒绝测试
package api

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

func TestEndUserDataGuardRouteWhitelistLocked(t *testing.T) {
	parsed, err := parser.ParseFile(token.NewFileSet(), "routes_v1.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	ast.Inspect(parsed, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		method := selector.Sel.Name
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return true
		}
		path, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			return true
		}
		guarded := false
		for _, arg := range call.Args[1:] {
			ast.Inspect(arg, func(child ast.Node) bool {
				if ident, ok := child.(*ast.Ident); ok && ident.Name == "endUserMiddleware" {
					guarded = true
				}
				return true
			})
		}
		if guarded {
			seen[method+" "+path.Value] = true
		}
		return true
	})
	got := make([]string, 0, len(seen))
	for key := range seen {
		got = append(got, key)
	}
	sort.Strings(got)
	want := []string{
		`DELETE "/databases/:databaseID/data/collections/:collection/documents/:id"`,
		`GET "/databases/:databaseID/data/collections/:collection"`,
		`GET "/databases/:databaseID/data/collections/:collection/documents/:id"`,
		`PATCH "/databases/:databaseID/data/collections/:collection/documents/:id"`,
		`POST "/databases/:databaseID/data/collections/:collection/documents"`,
		`PUT "/databases/:databaseID/data/collections/:collection/documents/:id"`,
	}
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("end-user route whitelist changed: got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("end-user route whitelist changed: got %v want %v", got, want)
		}
	}
}

func TestEndUserDataGuardRejectsCrossProjectAndDisabledUser(t *testing.T) {
	const secret = "test-secret"
	newToken := func(projectID string) string {
		now := time.Now()
		value, err := auth.SignJWT(secret, auth.JWTClaims{
			Issuer: "simplebase", Subject: "eu-1", Audience: "enduser", Type: "enduser", ProjectID: projectID,
			IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	active := true
	e := echo.New()
	guard := EndUserDataGuard(secret, func(context.Context, string) (bool, error) { return active, nil })
	e.GET("/v1/projects/:projectID/data", func(c echo.Context) error {
		principal, ok := httpkit.PrincipalFromContext(c.Request().Context())
		if !ok || !IsEndUserPrincipal(principal) {
			return echo.NewHTTPError(http.StatusUnauthorized, "invalid or expired token")
		}
		return c.String(http.StatusOK, principal.Actor())
	}, guard)

	req := httptest.NewRequest(http.MethodGet, "/v1/projects/p1/data", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+newToken("p1"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "enduser:eu-1" {
		t.Fatalf("same-project end user rejected: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/projects/p2/data", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+newToken("p1"))
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cross-project token must be 401, got %d", rec.Code)
	}
	active = false
	req = httptest.NewRequest(http.MethodGet, "/v1/projects/p1/data", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+newToken("p1"))
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled end user must be 401, got %d", rec.Code)
	}
}

func TestEndUserTokenRejectedByPlatformChannels(t *testing.T) {
	env := newSkillRouterEnv(t)
	now := time.Now()
	value, err := auth.SignJWT("test-secret", auth.JWTClaims{
		Issuer: "simplebase", Subject: "eu-1", Audience: "enduser", Type: "enduser", ProjectID: "proj-1",
		IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	group := e.Group("/v1", env.deps.authMW())
	handler := func(c echo.Context) error { return c.NoContent(http.StatusNoContent) }
	group.POST("/projects/:projectID/databases/:databaseID/query", handler)
	group.POST("/projects/:projectID/databases/:databaseID/execute", handler)
	group.POST("/projects/:projectID/kv", handler)
	group.GET("/projects/:projectID/realtime", handler)
	group.GET("/projects/:projectID/databases/:databaseID/data/collections", handler)
	group.POST("/projects/:projectID/databases/:databaseID/data/collections", handler)
	group.GET("/projects/:projectID/databases/:databaseID/data/collections/:collection/export", handler)
	group.GET("/projects/:projectID/databases/:databaseID/data/collections/:collection/aggregate", handler)
	group.POST("/projects/:projectID/databases/:databaseID/data/collections/:collection/documents/batch", handler)
	for _, route := range e.Routes() {
		req := httptest.NewRequest(route.Method, route.Path, nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+value)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s must reject end-user token: %d", route.Method, route.Path, rec.Code)
		}
	}
}
