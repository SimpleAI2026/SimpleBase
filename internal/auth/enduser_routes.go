// 文件说明：enduser_routes.go — 终端用户可进入双主体守卫的六条集合文档路由模板
package auth

import "net/http"

// IsEndUserCollectionRoute 判断平台鉴权是否应让终端用户 token 进入后续双主体守卫。
// 这里不注入平台 Principal，也不授予权限；最终准入仍由路由上的 EndUserDataGuard 与行级规则决定。
func IsEndUserCollectionRoute(method, path string) bool {
	const root = "/v1/projects/:projectID/databases/:databaseID/data/collections/:collection"
	switch {
	case method == http.MethodGet && path == root:
		return true
	case method == http.MethodPost && path == root+"/documents":
		return true
	case method == http.MethodGet && path == root+"/documents/:id":
		return true
	case method == http.MethodPut && path == root+"/documents/:id":
		return true
	case method == http.MethodPatch && path == root+"/documents/:id":
		return true
	case method == http.MethodDelete && path == root+"/documents/:id":
		return true
	default:
		return false
	}
}
