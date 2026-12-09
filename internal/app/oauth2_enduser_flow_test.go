// 文件说明：oauth2_enduser_flow_test.go — 真实 App + mock Google 的终端用户 OAuth2 与 owner_write 端到端测试
package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/prometheus/client_golang/prometheus"
)

func TestOAuth2EndUsersReadWriteOnlyOwnRows(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(true)
	cfg.Storage = config.StorageConfig{Database: config.StorageModeLocal, Files: config.StorageModeLocal, DataDir: dir + "/data"}
	cfg.Database.CacheDir = dir + "/cache"
	cfg.Auth.SessionSecret = "oauth2-e2e-session-secret"
	cfg.Auth.BootstrapPassword = "bootstrap-pass-1234"
	cfg.HTTP.PublicURL = "https://api.example.com"

	tokenUsers := map[string]string{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			code := r.Form.Get("code")
			accessToken := "access-" + code
			tokenUsers[accessToken] = code
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"`+accessToken+`"}`)
		case "/userinfo":
			subject := tokenUsers[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sub":"`+subject+`","email":"`+subject+`@example.com","name":"`+subject+`"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	oldProvider := auth.BuiltinOAuth2Providers[auth.OAuth2ProviderGoogle]
	auth.BuiltinOAuth2Providers[auth.OAuth2ProviderGoogle] = auth.ProviderEndpoint{
		AuthURL: provider.URL + "/auth", TokenURL: provider.URL + "/token", UserInfoURL: provider.URL + "/userinfo", Scope: "openid email profile",
	}
	defer func() { auth.BuiltinOAuth2Providers[auth.OAuth2ProviderGoogle] = oldProvider }()

	a, err := NewWithRegistry(context.Background(), cfg, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = a.Shutdown(ctx)
	}()
	ctx := context.Background()
	user, err := a.users.Create(ctx, auth.CreateUserInput{Username: "owner", Password: "password123", Role: auth.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	_, pair, err := a.sessions.Login(ctx, user.Username, "password123", "ua", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	project, err := a.catalog.Repository().GetPersonalProject(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := a.sessions.VerifyAccess(pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := a.sessions.PrincipalFromClaims(ctx, claims)
	if err != nil {
		t.Fatal(err)
	}
	databases, _, err := a.catalog.ListDatabases(ctx, principal, project.ID, catalog.Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	databaseID := ""
	if len(databases) > 0 {
		databaseID = databases[0].ID
	} else {
		created, err := a.catalog.CreateDatabase(ctx, catalog.CreateDatabaseInput{TenantID: project.TenantID, ProjectID: project.ID, Name: "main"})
		if err != nil {
			t.Fatal(err)
		}
		databaseID = created.ID
	}
	server := httptest.NewServer(a.Handler())
	defer server.Close()

	call := func(method, path, token string, body any) (int, []byte) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			encoded, _ := json.Marshal(body)
			reader = strings.NewReader(string(encoded))
		}
		req := httptest.NewRequest(method, server.URL+path, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	base := "/v1/projects/" + project.ID
	if code, body := call(http.MethodPut, base+"/end-users/oauth2/providers/google", pair.AccessToken, map[string]any{"enabled": true, "client_id": "google-client", "client_secret": "google-secret"}); code != http.StatusOK || strings.Contains(string(body), "google-secret") {
		t.Fatalf("provider config: %d %s", code, body)
	}
	if code, body := call(http.MethodPut, base+"/end-users/oauth2/settings", pair.AccessToken, map[string]any{"return_origins": []string{"https://app.example.com"}, "auto_signup": true}); code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, body)
	}
	collectionBase := base + "/databases/" + databaseID + "/data/collections"
	if code, body := call(http.MethodPost, collectionBase, pair.AccessToken, map[string]string{"name": "notes"}); code != http.StatusCreated {
		t.Fatalf("create collection: %d %s", code, body)
	}
	if code, body := call(http.MethodPut, collectionBase+"/notes/meta", pair.AccessToken, map[string]any{"name": "notes", "fields": []map[string]any{{"name": "title", "type": "text"}, {"name": "owner_id", "type": "text"}}}); code != http.StatusOK {
		t.Fatalf("schema: %d %s", code, body)
	}
	if code, body := call(http.MethodPut, collectionBase+"/notes/access", pair.AccessToken, map[string]any{"mode": "owner_write", "owner_field": "owner_id"}); code != http.StatusOK {
		t.Fatalf("access rule: %d %s", code, body)
	}

	login := func(name string) string {
		t.Helper()
		code, body := call(http.MethodPost, base+"/end-users/oauth2/start", "", map[string]string{"provider": "google", "return_url": "https://app.example.com/login"})
		if code != http.StatusOK {
			t.Fatalf("start %s: %d %s", name, code, body)
		}
		var started struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(body, &started)
		if started.State == "" {
			t.Fatalf("start state missing: %s", body)
		}
		code, body = call(http.MethodGet, base+"/end-users/oauth2/callback?state="+url.QueryEscape(started.State)+"&code="+url.QueryEscape(name), "", nil)
		if code != http.StatusOK || strings.Contains(string(body), "google-secret") || strings.Contains(string(body), "enduser-token") {
			t.Fatalf("callback %s: %d %s", name, code, body)
		}
		const marker = `"login_code":"`
		index := strings.Index(string(body), marker)
		if index < 0 {
			t.Fatalf("callback login code missing: %s", body)
		}
		remainder := string(body)[index+len(marker):]
		loginCode := remainder[:strings.Index(remainder, `"`)]
		code, body = call(http.MethodPost, base+"/end-users/oauth2/exchange", "", map[string]string{"login_code": loginCode, "state": started.State})
		if code != http.StatusOK || strings.Contains(string(body), "google-secret") {
			t.Fatalf("exchange %s: %d %s", name, code, body)
		}
		var session struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(body, &session)
		if session.Token == "" {
			t.Fatalf("exchange token missing: %s", body)
		}
		return session.Token
	}
	alice := login("alice")
	bob := login("bob")
	for _, item := range []struct {
		token string
		title string
	}{{alice, "alice-row"}, {bob, "bob-row"}} {
		code, body := call(http.MethodPost, collectionBase+"/notes/documents", item.token, map[string]string{"title": item.title, "owner_id": "user:forged"})
		if code != http.StatusCreated || !strings.Contains(string(body), `"owner_id":"enduser:`) {
			t.Fatalf("create %s: %d %s", item.title, code, body)
		}
	}
	for _, item := range []struct {
		token string
		mine  string
		other string
	}{{alice, "alice-row", "bob-row"}, {bob, "bob-row", "alice-row"}} {
		code, body := call(http.MethodGet, collectionBase+"/notes?count=1", item.token, nil)
		text := string(body)
		if code != http.StatusOK || !strings.Contains(text, `"total":1`) || !strings.Contains(text, item.mine) || strings.Contains(text, item.other) {
			t.Fatalf("owner isolation: %d %s", code, body)
		}
	}
	if code, _ := call(http.MethodPost, base+"/databases/"+databaseID+"/query", alice, map[string]string{"sql": "SELECT 1"}); code != http.StatusUnauthorized {
		t.Fatalf("end-user SQL must be 401, got %d", code)
	}
}
