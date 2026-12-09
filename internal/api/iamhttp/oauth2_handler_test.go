// 文件说明：oauth2_handler_test.go — OAuth2 管理响应的 secret 脱敏测试
package iamhttp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/internal/auth"
)

func TestOAuth2ProviderResponseOmitsSecret(t *testing.T) {
	views := providerViews([]auth.OAuth2Provider{{
		ProjectID: "p1", Provider: auth.OAuth2ProviderGoogle, Enabled: true,
		ClientID: "client-id", ClientSecret: "must-not-leak",
	}}, false)
	encoded, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	if strings.Contains(body, "must-not-leak") || strings.Contains(body, "client_secret") {
		t.Fatalf("provider response leaked secret: %s", body)
	}
	if !strings.Contains(body, `"secret_configured":true`) {
		t.Fatalf("provider response must only expose secret_configured: %s", body)
	}
}
