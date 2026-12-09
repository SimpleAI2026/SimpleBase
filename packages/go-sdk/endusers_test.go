// 文件说明：endusers_test.go — Go SDK 终端用户 OAuth2 与派生客户端协议测试
package gosdk

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndUsersOAuth2Protocol(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			if r.Method != http.MethodGet || r.URL.Path != "/v1/projects/p1/end-users/auth-methods" {
				t.Errorf("auth methods: %s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"password":{"enabled":true},"oauth2":{"enabled":true,"providers":[{"name":"google","display_name":"Google"}]}}`)
		case 2:
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if r.Method != http.MethodPost || r.URL.Path != "/v1/projects/p1/end-users/oauth2/exchange" || body["login_code"] != "<LOGIN_CODE>" || body["state"] != "<STATE>" {
				t.Errorf("exchange: %s %s %+v", r.Method, r.URL.Path, body)
			}
			_, _ = io.WriteString(w, `{"token":"<END_USER_TOKEN>","expires_in":86400,"provider":"google","is_new":false,"user":{"id":"eu1","display_name":"Alice"}}`)
		case 3:
			if r.Method != http.MethodGet || r.URL.Path != "/v1/projects/p1/end-users/me" || r.Header.Get("Authorization") != "Bearer <END_USER_TOKEN>" {
				t.Errorf("me: %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(w, `{"id":"eu1","project_id":"p1","sub":"alice"}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client, err := NewClient(Options{URL: server.URL, APIKey: "admin-key", ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	methods, err := client.EndUsers().AuthMethods(ctx)
	if err != nil || !methods.OAuth2.Enabled || len(methods.OAuth2.Providers) != 1 {
		t.Fatalf("auth methods: %+v err=%v", methods, err)
	}
	session, err := client.EndUsers().ExchangeOAuth2(ctx, "<LOGIN_CODE>", "<STATE>")
	if err != nil || session.User.ID != "eu1" {
		t.Fatalf("exchange: %+v err=%v", session, err)
	}
	me, err := client.EndUsers().Me(ctx, session.Token)
	if err != nil || me.ID != "eu1" || me.ProjectID != "p1" {
		t.Fatalf("me: %+v err=%v", me, err)
	}
	if _, err := client.EndUsers().ExchangeOAuth2(ctx, "", "<STATE>"); err == nil {
		t.Fatal("empty login code accepted")
	}
}

func TestEndUserClientAndProviderManagement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/documents"):
			if r.Header.Get("Authorization") != "Bearer end-user-token" {
				t.Errorf("end-user token missing: %q", r.Header.Get("Authorization"))
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"doc1","owner_id":"enduser:eu1"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/oauth2/providers"):
			_, _ = io.WriteString(w, `{"providers":[{"name":"google","enabled":true,"secret_configured":true}],"callback_url":"https://api.example.com/callback","return_origins":[],"auto_signup":true}`)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/oauth2/providers/google"):
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "secret") || !strings.Contains(string(body), `"client_id":"new-client"`) {
				t.Errorf("provider update must not carry a secret: %s", body)
			}
			_, _ = io.WriteString(w, `{"name":"google","client_id":"new-client","secret_configured":true}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client, err := NewClient(Options{URL: server.URL, APIKey: "admin-key", ProjectID: "p1", DatabaseID: "db1"})
	if err != nil {
		t.Fatal(err)
	}
	endUserClient, err := client.WithEndUserToken("end-user-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := endUserClient.InsertDocument(context.Background(), "Notes", Document{"title": "hello"}); err != nil {
		t.Fatal(err)
	}
	providers, err := client.EndUsers().ListOAuthProviders(context.Background())
	if err != nil || len(providers.Providers) != 1 || !providers.Providers[0].SecretConfigured {
		t.Fatalf("providers: %+v err=%v", providers, err)
	}
	clientID := "new-client"
	updated, err := client.EndUsers().UpdateOAuthProvider(context.Background(), "google", OAuthProviderUpdate{ClientID: &clientID})
	if err != nil || updated.ClientID != clientID {
		t.Fatalf("update: %+v err=%v", updated, err)
	}
	if _, err := client.WithEndUserToken(" "); err == nil {
		t.Fatal("empty end-user token accepted")
	}
}

func TestEndUsersUsesUnifiedAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"oauth2_login_code_invalid","message":"invalid","request_id":"rid-oauth"}}`)
	}))
	defer server.Close()
	client, err := NewClient(Options{URL: server.URL, APIKey: "key", ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.EndUsers().ExchangeOAuth2(context.Background(), "code", "state")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest || apiErr.Code != "oauth2_login_code_invalid" || apiErr.RequestID != "rid-oauth" {
		t.Fatalf("error=%#v", err)
	}
}
