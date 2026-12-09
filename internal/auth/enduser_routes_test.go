// 文件说明：enduser_routes_test.go — 终端用户集合路由模板白名单测试
package auth

import (
	"net/http"
	"testing"
)

func TestEndUserCollectionRouteWhitelist(t *testing.T) {
	const root = "/v1/projects/:projectID/databases/:databaseID/data/collections/:collection"
	for _, test := range []struct{ method, path string }{
		{http.MethodGet, root},
		{http.MethodPost, root + "/documents"},
		{http.MethodGet, root + "/documents/:id"},
		{http.MethodPut, root + "/documents/:id"},
		{http.MethodPatch, root + "/documents/:id"},
		{http.MethodDelete, root + "/documents/:id"},
	} {
		if !IsEndUserCollectionRoute(test.method, test.path) {
			t.Fatalf("allowed route rejected: %s %s", test.method, test.path)
		}
	}
	for _, test := range []struct{ method, path string }{
		{http.MethodPost, root},
		{http.MethodGet, root + "/documents"},
		{http.MethodPost, root + "/documents/batch"},
		{http.MethodGet, root + "/access"},
		{http.MethodGet, "/v1/projects/:projectID/realtime"},
	} {
		if IsEndUserCollectionRoute(test.method, test.path) {
			t.Fatalf("route must remain platform-only: %s %s", test.method, test.path)
		}
	}
}
