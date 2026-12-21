// 文件说明：route_tree_coverage_test.go — INV-3 Echo 路由树的项目归属与鉴权覆盖
//
// 用法：go test ./internal/api -run TestRouteTreeCoverage
//
// 调用架构：本文件 → fullRouterDeps / NewRouter → 全路由黑盒探测。
package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

var coveragePublicProjectRoutes = map[string]bool{
	"/v1/projects/:projectID/end-users/signup":          true,
	"/v1/projects/:projectID/end-users/login":           true,
	"/v1/projects/:projectID/end-users/me":              true,
	"/v1/projects/:projectID/end-users/auth-methods":    true,
	"/v1/projects/:projectID/end-users/oauth2/start":    true,
	"/v1/projects/:projectID/end-users/oauth2/callback": true,
	"/v1/projects/:projectID/end-users/oauth2/exchange": true,
}

func TestRouteTreeCoverage(t *testing.T) {
	t.Run("项目上下文全覆盖", func(t *testing.T) {
		deps, key := fullRouterDeps(t)
		deps.Catalog = &stubCatalog{resolveErr: catalog.ErrNotFound}
		e := NewRouter(deps)
		checked := 0
		for _, route := range e.Routes() {
			if !strings.HasPrefix(route.Path, "/v1/projects/:projectID") || coveragePublicProjectRoutes[route.Path] || route.Method == echo.RouteNotFound || route.Method == "" {
				continue
			}
			checked++
			rec := coverageRequest(e, route.Path, route.Method, "missing-project", key)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s 绕过项目上下文: %d %s", route.Method, route.Path, rec.Code, rec.Body.String())
			}
		}
		if checked < 50 {
			t.Fatalf("路由覆盖样本异常: %d", checked)
		}
	})

	t.Run("权限守卫全覆盖", func(t *testing.T) {
		deps, _ := fullRouterDeps(t)
		rawKey := coverageInstallKey(&deps, nil)
		e := NewRouter(deps)
		for _, route := range e.Routes() {
			if !strings.HasPrefix(route.Path, "/v1/projects/:projectID") || coveragePublicProjectRoutes[route.Path] || route.Method == echo.RouteNotFound || route.Method == "" {
				continue
			}
			rec := coverageRequest(e, route.Path, route.Method, "proj-1", rawKey)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s 缺少权限守卫: %d %s", route.Method, route.Path, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("无权与不存在不可区分", func(t *testing.T) {
		deps, _ := fullRouterDeps(t)
		key := coverageInstallKey(&deps, []auth.Permission{auth.DatabaseRead})
		deps.Catalog = &stubCatalog{tenant: "tenant-1"}
		cross := coverageRequest(NewRouter(deps), "/v1/projects/other-project/databases", http.MethodGet, "", key)
		deps.Catalog = &stubCatalog{resolveErr: catalog.ErrNotFound}
		missing := coverageRequest(NewRouter(deps), "/v1/projects/other-project/databases", http.MethodGet, "", key)
		var crossBody, missingBody httpkit.APIErrorBody
		if json.Unmarshal(cross.Body.Bytes(), &crossBody) != nil || json.Unmarshal(missing.Body.Bytes(), &missingBody) != nil {
			t.Fatal("拒绝响应不是统一错误信封")
		}
		if cross.Code != http.StatusNotFound || cross.Code != missing.Code ||
			crossBody.Error.Code != missingBody.Error.Code || crossBody.Error.Message != missingBody.Error.Message {
			t.Fatalf("存在性泄露: cross=%d %s missing=%d %s", cross.Code, cross.Body.String(), missing.Code, missing.Body.String())
		}
	})
}

func coverageInstallKey(deps *Dependencies, permissions []auth.Permission) string {
	rawKey := "sk-coverage-abcdef"
	authService := auth.NewService(&memAuthRepo{}, "secret")
	deps.Auth = auth.NewService(&memAuthRepo{rec: auth.APIKeyRecord{
		ID: "coverage", TenantID: "tenant-1", ProjectIDs: []string{"proj-1"}, Permissions: permissions,
		KeyHash: authService.HashKey(rawKey),
	}}, "secret")
	return rawKey
}

func coverageRequest(e *echo.Echo, routePath, method, projectID, key string) *httptest.ResponseRecorder {
	path := routePath
	if projectID != "" {
		path = strings.Replace(path, ":projectID", projectID, 1)
	}
	path = strings.NewReplacer(
		":databaseID", "db1", ":collection", "c1", ":table", "t1", ":id", "id1",
		":keyID", "k1", ":agentID", "a1", ":threadID", "th1", ":runID", "r1",
		":turnID", "tu1", ":callID", "ca1", ":taskID", "ta1", ":scheduleID", "sc1",
		":name", "fn1", ":ver", "1", ":version", "1", ":export", "Run",
		":functionName", "Run", ":sandboxID", "sb1", ":dataSourceID", "ds1",
		":backupID", "b1", ":serverID", "s1",
	).Replace(path)
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}
