// 文件说明：routes_guards.go — /v1 路由共用的权限闸门集合
//
// 用法
//
//	g := newRouteGuards(deps); p.GET("/x", h.X, g.require(auth.DatabaseRead), g.writeGate)
//
// 调用架构
//
//	NewRouter（router.go）→ mountV1Routes / mountAgentRoutes / mountGoFunctionAndCronRoutes 共用同一份 routeGuards
//	权限闸门统一经 routeGuards（routes_guards.go），禁止在路由块里直接写 auth.Require。
//
// 主要符号
//
//	type routeGuards struct {…}；func newRouteGuards(deps Dependencies) routeGuards

package api

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// routeGuards 把三种路由闸门收成一个值，替代「闭包逐个当参数传」。
//
//   - require：不带 delegable，路由对委托令牌默认拒绝（planv6.0 D1）。
//   - delegable：在 require 基础上标记路由可被委托令牌访问（planv6.0 §3.1 表）。
//   - writeGate：统一写门禁（纵深防御）。只读实例当前不启动系统库、不挂这些路由；
//     若未来只读实例也打开系统库，缺少这层门禁的写接口会立即变成可写漏洞。
//     写路由是否漏挂由 writeGateRoutes 驱动测试保证。
//
// require 与 delegable 都先经 policyGate，API Key policy 对所有挂了它们的路由生效。
type routeGuards struct {
	require   func(auth.Permission) echo.MiddlewareFunc
	delegable func(auth.Permission) echo.MiddlewareFunc
	writeGate echo.MiddlewareFunc
}

func newRouteGuards(deps Dependencies) routeGuards {
	return routeGuards{
		require: func(perm auth.Permission) echo.MiddlewareFunc {
			return func(next echo.HandlerFunc) echo.HandlerFunc {
				return policyGate(endUserOrRequire(perm, httpkit.PrincipalFromContext, nil)(next))
			}
		},
		delegable: func(perm auth.Permission) echo.MiddlewareFunc {
			return func(next echo.HandlerFunc) echo.HandlerFunc {
				return policyGate(endUserOrRequire(perm, httpkit.PrincipalFromContext, auth.DelegationMark())(next))
			}
		},
		writeGate: func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c echo.Context) error {
				if !deps.Config.Instance.Writable {
					return httpkit.WriteError(c, godatabase.ErrWriterUnavailable)
				}
				return next(c)
			}
		},
	}
}

// endUserOrRequire 对终端用户主体放行权限位检查，其余主体沿用平台权限校验。
//
// 终端用户主体只可能由 EndUserDataGuard 注入，而该守卫只挂在 6 个集合文档路由上；
// 终端用户没有平台权限位，其数据边界完全由 handler 内的行级规则约束
// （规则关闭时 403 enduser_row_rule_required）。delegable 为 nil 时等价 Require。
func endUserOrRequire(perm auth.Permission, extract func(ctx context.Context) (auth.Principal, bool), delegable echo.MiddlewareFunc) echo.MiddlewareFunc {
	check := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			p, ok := extract(c.Request().Context())
			if ok && IsEndUserPrincipal(p) {
				return next(c)
			}
			if !ok {
				return echo.NewHTTPError(http.StatusUnauthorized, "authentication required")
			}
			if !p.HasPermission(perm) {
				return echo.NewHTTPError(http.StatusForbidden, "permission denied")
			}
			if p.Delegated && c.Get(auth.DelegableContextKey) != true {
				return echo.NewHTTPError(http.StatusForbidden, "delegated principal cannot access this route")
			}
			return next(c)
		}
	}
	if delegable == nil {
		return check
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return delegable(check(next))
	}
}
