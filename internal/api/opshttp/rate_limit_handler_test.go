// 文件说明：rate_limit_handler_test.go — internal/api/opshttp 的单元测试（TestRateLimitHandlerGetPutRemove、TestRateLimitHandlerValidation 等）
//
// 用法
//
//	go test ./internal/api/opshttp -run 'TestRateLimitHandler'
//
// 调用架构
//
//	[上游] 无（单元测试）
//	         │
//	         ▼
//	[本文件] internal/api/opshttp/rate_limit_handler_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] helpers_test.go, quota_audit_handler_test.go, system_handlers.go
//	[关键引用] TestRateLimitHandlerGetPutRemove ← 本文件
//
// 主要符号
//
//	TestRateLimitHandlerGetPutRemove(t *testing.T)
//	TestRateLimitHandlerValidation(t *testing.T)
//	TestRateLimitHandlerReadOnly(t *testing.T)
//	TestRateLimitHandlerAuditMetadataOnly(t *testing.T)

package opshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
)

// newRateLimitTestRouter 构造挂了限频规则路由的 Echo：路径参数 projectID=p1。
func newRateLimitTestRouter(t *testing.T, writable bool, routeExists func(string, string) bool, audit httpkit.AuditService) (*echo.Echo, *ratelimit.Service) {
	return newRateLimitTestRouterWithPermissions(t, writable, routeExists, audit, auth.ProjectAdmin)
}

func newRateLimitTestRouterWithPermissions(t *testing.T, writable bool, routeExists func(string, string) bool, audit httpkit.AuditService, permissions ...auth.Permission) (*echo.Echo, *ratelimit.Service) {
	t.Helper()
	store := openSystemAPI(t)
	svc := ratelimit.NewService(ratelimit.Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, 0, nil)
	h := NewRateLimitHandler(store, svc, routeExists, writable, audit)
	permissionSet := make(map[auth.Permission]struct{}, len(permissions))
	for _, permission := range permissions {
		permissionSet[permission] = struct{}{}
	}
	e := echo.New()
	e.HideBanner = true
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := httpkit.WithPrincipal(c.Request().Context(), auth.Principal{APIKeyID: "key-1", Permissions: permissionSet})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	e.HTTPErrorHandler = func(err error, c echo.Context) {
		_ = httpkit.WriteError(c, err)
	}
	g := e.Group("/v1/projects/:projectID")
	g.GET("/rate-limits", h.Get)
	g.PUT("/rate-limits", h.Put)
	g.DELETE("/rate-limits", h.Remove)
	return e, svc
}

func knownRoute(method, path string) bool {
	return method == "POST" && path == "/v1/projects/{projectID}/kv"
}

func TestRateLimitHandlerGetPutRemove(t *testing.T) {
	e, svc := newRateLimitTestRouter(t, true, knownRoute, nil)

	// 初始：没有规则，返回默认值与上限。
	rec := doRequest(e, http.MethodGet, "/v1/projects/p1/rate-limits", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var got rateLimitsDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Defaults.PerSecond != 60 || got.Defaults.PerMinute != 300 {
		t.Fatalf("defaults = %+v", got)
	}
	if !got.CanManage {
		t.Fatal("project admin on a writable instance must be allowed to manage rules")
	}
	if got.Max.PerSecond == 0 || len(got.Rules) != 0 {
		t.Fatalf("max/rules = %+v", got)
	}

	// PUT：写入规则后服务缓存立即生效。
	rec = doRequest(e, http.MethodPut, "/v1/projects/p1/rate-limits", map[string]any{
		"method": "post", "path": "/v1/projects/{projectID}/kv", "per_second": 5, "per_minute": 50,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	limit, source := svc.Effective(ratelimit.APIKey{ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv"})
	if limit != (ratelimit.Limit{PerSecond: 5, PerMinute: 50}) || source != ratelimit.SourceProject {
		t.Fatalf("service cache not updated: %+v / %s", limit, source)
	}

	// 再 PUT 同一个 API：替换而不是新增。
	rec = doRequest(e, http.MethodPut, "/v1/projects/p1/rate-limits", map[string]any{
		"method": "POST", "path": "/v1/projects/{projectID}/kv", "per_second": 8, "per_minute": 80,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put 2: %d", rec.Code)
	}
	rec = doRequest(e, http.MethodGet, "/v1/projects/p1/rate-limits", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got.Rules) != 1 || got.Rules[0].PerSecond != 8 {
		t.Fatalf("rules after upsert = %+v", got.Rules)
	}

	// DELETE：恢复默认。
	rec = doRequest(e, http.MethodDelete, "/v1/projects/p1/rate-limits?method=POST&path=%2Fv1%2Fprojects%2F%7BprojectID%7D%2Fkv", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, source := svc.Effective(ratelimit.APIKey{ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv"}); source != ratelimit.SourceDefault {
		t.Fatalf("after delete source = %s", source)
	}
	// 不存在时幂等。
	rec = doRequest(e, http.MethodDelete, "/v1/projects/p1/rate-limits?method=POST&path=%2Fv1%2Fprojects%2F%7BprojectID%7D%2Fkv", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete missing: %d", rec.Code)
	}
}

func TestRateLimitHandlerValidation(t *testing.T) {
	e, _ := newRateLimitTestRouter(t, true, knownRoute, nil)
	cases := []struct {
		name string
		body map[string]any
	}{
		{"unknown method", map[string]any{"method": "TRACE", "path": "/v1/projects/{projectID}/kv", "per_second": 1, "per_minute": 10}},
		{"relative path", map[string]any{"method": "POST", "path": "kv", "per_second": 1, "per_minute": 10}},
		{"unknown route", map[string]any{"method": "GET", "path": "/v1/projects/{projectID}/kv", "per_second": 1, "per_minute": 10}},
		{"zero per second", map[string]any{"method": "POST", "path": "/v1/projects/{projectID}/kv", "per_second": 0, "per_minute": 10}},
		{"minute less than second", map[string]any{"method": "POST", "path": "/v1/projects/{projectID}/kv", "per_second": 100, "per_minute": 50}},
	}
	for _, tc := range cases {
		rec := doRequest(e, http.MethodPut, "/v1/projects/p1/rate-limits", tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d want 400 (%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
	// DELETE 缺参数。
	rec := doRequest(e, http.MethodDelete, "/v1/projects/p1/rate-limits", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without params: got %d want 400", rec.Code)
	}
}

func TestRateLimitHandlerReadOnly(t *testing.T) {
	e, svc := newRateLimitTestRouter(t, false, knownRoute, nil)
	rec := doRequest(e, http.MethodPut, "/v1/projects/p1/rate-limits", map[string]any{
		"method": "POST", "path": "/v1/projects/{projectID}/kv", "per_second": 1, "per_minute": 10,
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("read-only put: got %d want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "writer_unavailable") {
		t.Fatalf("read-only put body = %s", rec.Body.String())
	}
	if _, source := svc.Effective(ratelimit.APIKey{ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv"}); source != ratelimit.SourceDefault {
		t.Fatal("read-only put must not change service cache")
	}
	rec = doRequest(e, http.MethodDelete, "/v1/projects/p1/rate-limits?method=POST&path=%2Fv1%2Fprojects%2F%7BprojectID%7D%2Fkv", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("read-only delete: got %d want 503", rec.Code)
	}
	rec = doRequest(e, http.MethodGet, "/v1/projects/p1/rate-limits", nil)
	var got rateLimitsDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.CanManage {
		t.Fatal("read-only instance must not be reported as manageable")
	}
}

func TestRateLimitHandlerReadOnlyKeyCapability(t *testing.T) {
	e, _ := newRateLimitTestRouterWithPermissions(t, true, knownRoute, nil, auth.DatabaseRead)
	rec := doRequest(e, http.MethodGet, "/v1/projects/p1/rate-limits", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var got rateLimitsDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.CanManage {
		t.Fatal("database:read API key must not be reported as a rule manager")
	}
}

func TestRateLimitHandlerAuditMetadataOnly(t *testing.T) {
	audit := &fakeAudit{}
	e, _ := newRateLimitTestRouter(t, true, knownRoute, audit)
	doRequest(e, http.MethodPut, "/v1/projects/p1/rate-limits", map[string]any{
		"method": "POST", "path": "/v1/projects/{projectID}/kv", "per_second": 5, "per_minute": 50,
	})
	if audit.last.Kind != "rate_limit.put" || audit.last.Status != "ok" {
		t.Fatalf("audit = %+v", audit.last)
	}
	if !strings.Contains(audit.last.Detail, "POST /v1/projects/{projectID}/kv 5/50") {
		t.Fatalf("audit detail = %q", audit.last.Detail)
	}
	// 审计只记元数据：不含请求体里的其他内容。
	if strings.Contains(audit.last.Detail, "per_second") {
		t.Fatalf("audit detail must not echo raw body: %q", audit.last.Detail)
	}
	_ = context.Background()
}
