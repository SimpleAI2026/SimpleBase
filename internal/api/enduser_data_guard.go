// 文件说明：enduser_data_guard.go — 集合文档路由的终端用户双主体守卫
// （add-project-oauth2-provider 决策 8）
//
// 用法
//
//	guard := api.EndUserDataGuard(secret, lookup)
//	p.GET("/databases/:databaseID/data/collections/:collection", dh.ListDocuments, guard, g.delegable(auth.DatabaseRead))
//
// 调用架构
//
//	[上游] internal/api（routes_v1 的 6 个集合文档路由）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/enduser_data_guard.go
//	         │ 依赖
//	         ▼
//	[下游] internal/auth（终端用户 token 校验）、internal/api/httpkit（主体注入）
//
// 主要符号
//
//	func EndUserDataGuard(secret string, lookup EndUserStatusLookup) echo.MiddlewareFunc
//	type EndUserStatusLookup func(ctx context.Context, id string) (active bool, err error)
//	IsEndUserPrincipal(p auth.Principal) bool
package api

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// endUserMiddleware 把可选的守卫转成中间件切片；守卫为 nil 时返回空切片（路由行为不变）。
func endUserMiddleware(guard echo.MiddlewareFunc) []echo.MiddlewareFunc {
	if guard == nil {
		return nil
	}
	return []echo.MiddlewareFunc{guard}
}

// endUserStatusLookup 用终端用户服务构造状态复核函数：存在且 status=active 才放行。
func endUserStatusLookup(users *auth.EndUserService) EndUserStatusLookup {
	return func(ctx context.Context, id string) (bool, error) {
		u, err := users.GetByID(ctx, id)
		if err != nil {
			return false, nil
		}
		return u.Status == "active", nil
	}
}

// EndUserStatusLookup 按 id 复核终端用户是否仍存在且未停用。
// token 有效期 24h 且无 refresh，必须在每次请求时复核，停用才能立即生效。
type EndUserStatusLookup func(ctx context.Context, id string) (active bool, err error)

// endUserPrincipalRole 是终端用户主体的角色标记；终端用户没有平台角色，用它在行级判定中区分主体。
const endUserPrincipalRole auth.Role = "enduser"

// IsEndUserPrincipal 判断主体是否为终端用户（由 EndUserDataGuard 注入）。
func IsEndUserPrincipal(p auth.Principal) bool {
	return p.Role == endUserPrincipalRole && p.UserID != ""
}

// EndUserPrincipalID 返回终端用户主体的终端用户 id（非终端用户主体返回空串）。
func EndUserPrincipalID(p auth.Principal) string {
	if !IsEndUserPrincipal(p) {
		return ""
	}
	return p.UserID
}

// EndUserDataGuard 构造集合文档路由的双主体守卫：
//
//   - Bearer 是 aud=enduser 的有效终端用户 token 且项目与路径一致：注入终端用户主体
//     （无任何平台权限，Actor 为 enduser:<id>），并复核终端用户未停用；
//   - 其他情况：交给下一个中间件（平台鉴权链），行为不变。
//
// 只挂在集合文档的列表 / 按 id 读取 / 创建 / 更新 / 补丁 / 删除 6 个路由上；
// 其余路由继续由平台鉴权链拒绝 aud=enduser。
func EndUserDataGuard(secret string, lookup EndUserStatusLookup) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			raw, err := auth.ExtractBearerToken(c.Request().Header.Get(echo.HeaderAuthorization))
			if err != nil || !auth.LooksLikeJWT(raw) {
				return next(c)
			}
			projectID := c.Param("projectID")
			claims, verr := auth.VerifyEndUserToken(secret, raw, projectID)
			if verr != nil {
				// 不是本项目的终端用户 token：交回平台鉴权链，由它返回 401 / 403。
				return next(c)
			}
			if lookup != nil {
				active, lerr := lookup(c.Request().Context(), claims.Subject)
				if lerr != nil || !active {
					return echo.NewHTTPError(http.StatusUnauthorized, "invalid or expired token")
				}
			}
			principal := auth.Principal{
				UserID:   claims.Subject,
				Role:     endUserPrincipalRole,
				TenantID: httpkit.ProjectOf(c).TenantID,
				// ProjectIDs 显式包含路径项目：CanAccessProject 对终端用户成立，但不授予任何平台权限。
				ProjectIDs:  map[string]struct{}{projectID: {}},
				Permissions: nil,
			}
			ctx := httpkit.WithPrincipal(c.Request().Context(), principal)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}
