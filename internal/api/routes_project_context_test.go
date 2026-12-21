package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// TestAllProjectRoutesEnforceProjectContext 动态遍历完整路由表，确保每条 /v1/projects/:projectID/...
// 路由都经过 projectContextMiddlewareEcho（仅文档豁免的 end-users 公开入口除外）。
func TestAllProjectRoutesEnforceProjectContext(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Catalog = &stubCatalog{resolveErr: catalog.ErrNotFound}
	e := NewRouter(deps)

	publicEndUserRoutes := map[string]bool{
		"/v1/projects/:projectID/end-users/signup":          true,
		"/v1/projects/:projectID/end-users/login":           true,
		"/v1/projects/:projectID/end-users/me":              true,
		"/v1/projects/:projectID/end-users/auth-methods":    true,
		"/v1/projects/:projectID/end-users/oauth2/start":    true,
		"/v1/projects/:projectID/end-users/oauth2/callback": true,
		"/v1/projects/:projectID/end-users/oauth2/exchange": true,
	}

	checked := 0
	for _, r := range e.Routes() {
		if !strings.HasPrefix(r.Path, "/v1/projects/:projectID") || publicEndUserRoutes[r.Path] {
			continue
		}
		if r.Method == echo.RouteNotFound || r.Method == "" {
			continue
		}
		checked++
		path := strings.NewReplacer(
			":projectID", "missing-proj",
			":databaseID", "db1",
			":collection", "c1",
			":table", "t1",
			":id", "id1",
			":keyID", "k1",
			":agentID", "a1",
			":threadID", "th1",
			":runID", "r1",
			":turnID", "tu1",
			":callID", "ca1",
			":taskID", "ta1",
			":scheduleID", "sc1",
			":name", "fn1",
			":ver", "1",
			":version", "1",
			":export", "Run",
			":functionName", "Run",
			":sandboxID", "sb1",
			":dataSourceID", "ds1",
			":backupID", "b1",
			":serverID", "s1",
		).Replace(r.Path)
		req := httptest.NewRequest(r.Method, path, strings.NewReader("{}"))
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s bypassed projectContextMiddlewareEcho: status=%d body=%s", r.Method, r.Path, rec.Code, rec.Body.String())
		}
	}
	if checked == 0 {
		t.Fatal("expected at least one /v1/projects/:projectID route")
	}
}
