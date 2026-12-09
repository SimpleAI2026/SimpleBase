// 文件说明：oauth2_route_docs_test.go — OAuth2 路由文档、示例与试跑边界测试
package api

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestOAuth2RouteDocsExamplesAndSafety(t *testing.T) {
	e := echo.New()
	paths := []string{
		"/v1/projects/:projectID/end-users/auth-methods",
		"/v1/projects/:projectID/end-users/oauth2/callback",
		"/v1/projects/:projectID/end-users/oauth2/providers",
		"/v1/projects/:projectID/end-users/oauth2/settings",
		"/v1/projects/:projectID/end-users",
	}
	for _, path := range paths {
		e.GET(path, func(c echo.Context) error { return nil })
	}
	e.POST("/v1/projects/:projectID/end-users/oauth2/start", func(c echo.Context) error { return nil })
	e.POST("/v1/projects/:projectID/end-users/oauth2/exchange", func(c echo.Context) error { return nil })
	e.PUT("/v1/projects/:projectID/end-users/oauth2/providers/:provider", func(c echo.Context) error { return nil })
	e.PUT("/v1/projects/:projectID/end-users/oauth2/settings", func(c echo.Context) error { return nil })
	e.DELETE("/v1/projects/:projectID/end-users/:endUserID/oauth2/identities/:provider", func(c echo.Context) error { return nil })
	document := buildOpenAPI(e.Routes())
	provider := document.Paths["/v1/projects/{projectID}/end-users/oauth2/providers/{provider}"]["put"]
	if len(provider.PasswordFields) != 1 || provider.PasswordFields[0] != "client_secret" {
		t.Fatalf("provider secret must be a password field: %+v", provider.PasswordFields)
	}
	callback := document.Paths["/v1/projects/{projectID}/end-users/oauth2/callback"]["get"]
	if callback.Tryable {
		t.Fatal("OAuth2 callback must not be tryable")
	}
	for _, path := range []string{
		"/v1/projects/{projectID}/end-users/auth-methods",
		"/v1/projects/{projectID}/end-users/oauth2/start",
		"/v1/projects/{projectID}/end-users/oauth2/callback",
		"/v1/projects/{projectID}/end-users/oauth2/exchange",
	} {
		for _, op := range document.Paths[path] {
			if len(op.Security) != 0 || op.Tags[0] != "iam" {
				t.Fatalf("public OAuth2 operation must be unauthenticated and classified as iam: %+v", op)
			}
		}
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(document); err != nil {
		t.Fatal(err)
	}
	body := encoded.String()
	for _, placeholder := range []string{"<CLIENT_SECRET>", "<STATE>", "<LOGIN_CODE>", "<AUTHORIZATION_CODE>", "<END_USER_TOKEN>"} {
		if !strings.Contains(body, placeholder) {
			t.Fatalf("OpenAPI examples missing %s", placeholder)
		}
	}
	if strings.Contains(body, "client-secret") {
		t.Fatal("OpenAPI contains a non-placeholder client secret")
	}
}
