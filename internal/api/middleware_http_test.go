// 文件说明：middleware_http_test.go — internal/api 的单元测试（TestSecurityHeadersAndGzipSkip、TestRateLimiter429AndExpiry 等）
//
// 用法
//
//	go test ./internal/api -run 'TestSecurityHeadersAndGzipSkip|TestRateLimiter429AndExpiry|TestTrustedIPExtractor|TestCollectionImportBodyLimit'
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/middleware_http_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//
// 主要符号
//
//	TestSecurityHeadersAndGzipSkip(t *testing.T)
//	TestRateLimiter429AndExpiry(t *testing.T)
//	TestTrustedIPExtractor(t *testing.T)
//	TestCollectionImportBodyLimit(t *testing.T)

package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
)

func TestSecurityHeadersAndGzipSkip(t *testing.T) {
	e := echo.New()
	e.Use(securityHeadersMiddleware(config.Config{}))
	e.Use(gzipMiddleware())
	e.GET("/v1/projects/p/realtime", func(c echo.Context) error {
		c.Response().Header().Set(echo.HeaderContentType, "text/event-stream")
		return c.String(http.StatusOK, "data: ok\n\n")
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/projects/p/realtime", nil)
	req.Header.Set(echo.HeaderAcceptEncoding, "gzip")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get(echo.HeaderContentEncoding) != "" {
		t.Fatalf("unexpected headers: %#v", rec.Header())
	}
}

func TestRateLimiter429AndExpiry(t *testing.T) {
	now := time.Unix(0, 0)
	limiter := newRateLimiterWithStore(config.RateLimitConfig{Enabled: true, Rules: []config.RateLimitRule{{Match: "/v1/auth/login", Max: 1, Window: time.Minute}}}, nil,
		ratelimit.NewStore(0, func() time.Time { return now }))
	e := echo.New()
	e.Use(limiter.middleware(preAuthStage))
	e.POST("/v1/auth/login", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	for i, want := range []int{http.StatusNoContent, http.StatusNoContent, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("call %d: got %d want %d", i, rec.Code, want)
		}
		if want == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
			t.Fatal("missing Retry-After")
		}
	}
	// 空闲桶在 10 分钟后被回收：桶数触顶时先清理再判定。
	store := limiter.store
	// 预置一个过期桶：通过直接取令牌的方式创建，再把时钟拨到 1 小时后。
	store.Take("stale", 1, 1)
	now = now.Add(time.Hour)
	for i := 0; i < 256; i++ {
		store.Take("warm", 1000000, 1000000)
	}
	if store.Len() != 1 {
		t.Fatalf("stale bucket not removed, len=%d", store.Len())
	}
}

func TestTrustedIPExtractor(t *testing.T) {
	e := echo.New()
	e.IPExtractor = trustedIPExtractor(nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if c.RealIP() == "203.0.113.9" {
		t.Fatal("untrusted XFF was accepted")
	}
}

func TestCollectionImportBodyLimit(t *testing.T) {
	e := echo.New()
	e.POST("/import", func(c echo.Context) error {
		if _, err := io.Copy(io.Discard, c.Request().Body); err != nil {
			return err
		}
		return c.NoContent(http.StatusCreated)
	}, middleware.BodyLimit(bodyLimit(32)))
	req := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(`{"title":"this body exceeds the configured limit"}`))
	req.Header.Set(echo.HeaderContentType, "application/x-ndjson")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
