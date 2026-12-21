package datahttp

// helpers_test.go：子包内测试的最小 HTTP 夹具（与 api 同包测试的 doRequest 同形）。

import (
	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// setupBareEcho 构造bare Echo 并按需注入主体 / 项目上下文（与 api 同包测试同形）。
func setupBareEcho(injectPrincipal, injectProject bool, register func(*echo.Echo)) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := c.Request().Context()
			if injectPrincipal {
				ctx = httpkit.WithPrincipal(ctx, auth.Principal{
					APIKeyID: "key-test", TenantID: "tenant-1",
					ProjectIDs:  map[string]struct{}{"proj-1": {}},
					Permissions: map[auth.Permission]struct{}{auth.DatabaseRead: {}, auth.DatabaseWrite: {}, auth.DatabaseAdmin: {}},
				})
			}
			if injectProject {
				ctx = httpkit.WithProjectContext(ctx, httpkit.ProjectContext{ID: "proj-1", TenantID: "tenant-1"})
			}
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	register(e)
	return e
}
