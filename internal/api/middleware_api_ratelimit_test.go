// 文件说明：middleware_api_ratelimit_test.go — internal/api 的单元测试（TestAPIRateLimitMiddleware 等）
//
// 用法
//
//	go test ./internal/api -run 'TestAPIRateLimit'
//
// 调用架构
//
//	[上游] 无（单元测试）
//	         │
//	         ▼
//	[本文件] internal/api/middleware_api_ratelimit_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] middleware_ratelimit.go, middleware_http_test.go
//	[关键引用] TestAPIRateLimitMiddleware ← 本文件
//
// 主要符号
//
//	TestAPIRateLimitMiddleware(t *testing.T)
//	TestAPIRateLimitExemptions(t *testing.T)

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
)

// newAPILimitTestServer 构造一个挂了 API 限频中间件的 Echo：每秒 perSecond 次、每分钟 perMinute 次。
func newAPILimitTestServer(enabled bool, perSecond, perMinute int) (*echo.Echo, *ratelimit.Service) {
	svc := ratelimit.NewService(ratelimit.Config{Enabled: enabled, DefaultPerSecond: perSecond, DefaultPerMinute: perMinute}, 0, nil)
	e := echo.New()
	e.Use(apiRateLimitMiddleware(svc, nil, true))
	e.POST("/v1/projects/:projectID/kv", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	return e, svc
}

func serveWithPrincipal(e *echo.Echo, p *auth.Principal) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/p1/kv", nil)
	if p != nil {
		req = req.WithContext(httpkit.WithPrincipal(req.Context(), *p))
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestAPIRateLimitMiddleware(t *testing.T) {
	e, svc := newAPILimitTestServer(true, 2, 100)
	if !svc.Enabled() {
		t.Fatal("service must be enabled")
	}
	key := auth.Principal{APIKeyID: "key-1"}

	// 每秒 2 次：前两次放行，第三次 429 并带 Retry-After。
	for i, want := range []int{http.StatusNoContent, http.StatusNoContent, http.StatusTooManyRequests} {
		rec := serveWithPrincipal(e, &key)
		if rec.Code != want {
			t.Fatalf("call %d: got %d want %d", i, rec.Code, want)
		}
		if want == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
			t.Fatal("missing Retry-After")
		}
	}

	// 不同令牌相互独立。
	other := auth.Principal{APIKeyID: "key-2"}
	if rec := serveWithPrincipal(e, &other); rec.Code != http.StatusNoContent {
		t.Fatalf("other key must be independent, got %d", rec.Code)
	}

	// 云助手委托令牌豁免：超过上限仍放行。
	delegated := auth.Principal{APIKeyID: "deleg", Delegated: true}
	for i := 0; i < 5; i++ {
		if rec := serveWithPrincipal(e, &delegated); rec.Code != http.StatusNoContent {
			t.Fatalf("delegated call %d: want allowed, got %d", i, rec.Code)
		}
	}

	// 登录态按 UserID 计数；未认证退化为 IP。
	user := auth.Principal{UserID: "u1"}
	if rec := serveWithPrincipal(e, &user); rec.Code != http.StatusNoContent {
		t.Fatalf("user token: want allowed, got %d", rec.Code)
	}
}

func TestAPIRateLimitDisabled(t *testing.T) {
	e, _ := newAPILimitTestServer(false, 1, 10)
	key := auth.Principal{APIKeyID: "key-1"}
	for i := 0; i < 5; i++ {
		if rec := serveWithPrincipal(e, &key); rec.Code != http.StatusNoContent {
			t.Fatalf("call %d: disabled limit must not block, got %d", i, rec.Code)
		}
	}
}

func TestAPIRateLimitExemptions(t *testing.T) {
	svc := ratelimit.NewService(ratelimit.Config{Enabled: true, DefaultPerSecond: 1, DefaultPerMinute: 1}, 0, nil)
	e := echo.New()
	e.Use(apiRateLimitMiddleware(svc, nil, true))
	ok := func(c echo.Context) error { return c.NoContent(http.StatusNoContent) }
	e.POST("/v1/auth/login", ok)
	e.GET("/v1/openapi.json", ok)
	e.GET("/health/live", ok)
	e.GET("/v1/projects/:projectID/realtime", ok)

	for _, path := range []string{"/v1/auth/login", "/v1/openapi.json", "/health/live", "/v1/projects/p1/realtime"} {
		method := http.MethodGet
		if path == "/v1/auth/login" {
			method = http.MethodPost
		}
		for i := 0; i < 3; i++ {
			req := httptest.NewRequest(method, path, nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("%s call %d: exempt path must not be limited, got %d", path, i, rec.Code)
			}
		}
	}
}

func TestAPIRateLimitCountsByRouteTemplate(t *testing.T) {
	// 同一路由模板下的不同具体路径共用一个桶（按模板计数，不按具体路径）。
	svc := ratelimit.NewService(ratelimit.Config{Enabled: true, DefaultPerSecond: 1, DefaultPerMinute: 10}, 0, nil)
	e := echo.New()
	e.Use(apiRateLimitMiddleware(svc, nil, true))
	e.GET("/v1/projects/:projectID/data/collections/:collection/documents/:id", func(c echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})
	key := auth.Principal{APIKeyID: "key-1"}
	for i, id := range []string{"1", "2", "3"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/projects/p1/data/collections/posts/documents/"+id, nil)
		req = req.WithContext(httpkit.WithPrincipal(req.Context(), key))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		want := http.StatusNoContent
		if i > 0 {
			want = http.StatusTooManyRequests
		}
		if rec.Code != want {
			t.Fatalf("call %d (id=%s): got %d want %d", i, id, rec.Code, want)
		}
	}
}

func TestAPIRateLimitProjectsIndependent(t *testing.T) {
	// 不同项目的同一个 API 相互独立。
	e, _ := newAPILimitTestServer(true, 1, 10)
	key := auth.Principal{APIKeyID: "key-1"}
	for i, project := range []string{"p1", "p2"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/projects/"+project+"/kv", nil)
		req = req.WithContext(httpkit.WithPrincipal(req.Context(), key))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("project %s (call %d): want allowed, got %d", project, i, rec.Code)
		}
	}
}

func TestRateLimitRulesValidateAgainstCompleteRouter(t *testing.T) {
	deps, key := fullRouterDeps(t)
	e := NewRouter(deps)
	for _, path := range []string{
		"/v1/projects/{projectID}/databases",
		"/go/{projectID}/{name}/{functionName}",
	} {
		body := `{"method":"POST","path":"` + path + `","per_second":5,"per_minute":50}`
		req := httptest.NewRequest(http.MethodPut, "/v1/projects/proj-1/rate-limits", strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("put %s: got %d body=%s", path, rec.Code, rec.Body.String())
		}
	}

	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		var req *http.Request
		if method == http.MethodPut {
			body := `{"method":"POST","path":"/v1/auth/login","per_second":5,"per_minute":50}`
			req = httptest.NewRequest(method, "/v1/projects/proj-1/rate-limits", strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		} else {
			req = httptest.NewRequest(method, "/v1/projects/proj-1/rate-limits?method=POST&path=%2Fv1%2Fauth%2Flogin", nil)
		}
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s non-project route: got %d body=%s", method, rec.Code, rec.Body.String())
		}
	}
}

func TestRateLimitSharesStoreAcrossV1AndGo(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Config.Limits.RateLimit = config.RateLimitConfig{
		Enabled: true,
		Burst:   1,
		Rules: []config.RateLimitRule{{
			Match: "/**", Key: config.RateLimitKeyPrincipal, Max: 1, Window: time.Minute,
		}},
	}
	deps.RateLimits = ratelimit.NewService(ratelimit.Config{Enabled: false, DefaultPerSecond: 60, DefaultPerMinute: 300}, 0, nil)
	e := NewRouter(deps)

	request := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	if rec := request(http.MethodGet, "/v1/projects/proj-1/databases"); rec.Code != http.StatusOK {
		t.Fatalf("first v1 request: got %d body=%s", rec.Code, rec.Body.String())
	}
	rec := request(http.MethodPost, "/go/proj-1/fn/Hello")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second go request must share the v1 bucket: got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}

func TestRateLimitRoutesRequireProjectAdmin(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Auth = auth.NewService(&memAuthRepo{rec: auth.APIKeyRecord{
		ID: "read-only", KeyHash: deps.Auth.HashKey(key), TenantID: "tenant-1",
		ProjectIDs: []string{"proj-1"}, Permissions: []auth.Permission{auth.DatabaseRead},
	}}, "secret")
	e := NewRouter(deps)

	request := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := request(http.MethodGet, "/v1/projects/proj-1/rate-limits", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"can_manage":false`) {
		t.Fatalf("read-only key get: got %d body=%s", rec.Code, rec.Body.String())
	}
	body := `{"method":"GET","path":"/v1/projects/{projectID}/databases","per_second":1,"per_minute":10}`
	if rec := request(http.MethodPut, "/v1/projects/proj-1/rate-limits", body); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only key put: got %d body=%s", rec.Code, rec.Body.String())
	}
	target := "/v1/projects/proj-1/rate-limits?method=GET&path=%2Fv1%2Fprojects%2F%7BprojectID%7D%2Fdatabases"
	if rec := request(http.MethodDelete, target, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only key delete: got %d body=%s", rec.Code, rec.Body.String())
	}
}
