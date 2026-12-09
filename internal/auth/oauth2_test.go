// 文件说明：oauth2_test.go — 项目级 OAuth2 登录领域服务测试
// （add-project-oauth2-provider：白名单、流程一次性、停用拒绝、secret 保留）
package auth

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type memOAuth2Repo struct {
	providers  map[string]OAuth2Provider
	settings   map[string]OAuth2Settings
	identities []OAuth2Identity
	flows      map[string]OAuth2Flow
}

func newMemOAuth2Repo() *memOAuth2Repo {
	return &memOAuth2Repo{
		providers: map[string]OAuth2Provider{},
		settings:  map[string]OAuth2Settings{},
		flows:     map[string]OAuth2Flow{},
	}
}

func (r *memOAuth2Repo) GetProvider(_ context.Context, projectID, provider string) (OAuth2Provider, error) {
	p, ok := r.providers[projectID+"/"+provider]
	if !ok {
		return OAuth2Provider{ProjectID: projectID, Provider: provider}, ErrOAuth2NotFound
	}
	return p, nil
}

func (r *memOAuth2Repo) ListProviders(_ context.Context, projectID string) ([]OAuth2Provider, error) {
	var out []OAuth2Provider
	for _, p := range r.providers {
		if p.ProjectID == projectID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *memOAuth2Repo) PutProvider(_ context.Context, p OAuth2Provider) error {
	r.providers[p.ProjectID+"/"+p.Provider] = p
	return nil
}

func (r *memOAuth2Repo) GetSettings(_ context.Context, projectID string) (OAuth2Settings, error) {
	s, ok := r.settings[projectID]
	if !ok {
		return OAuth2Settings{}, ErrOAuth2NotFound
	}
	return s, nil
}

func (r *memOAuth2Repo) PutSettings(_ context.Context, s OAuth2Settings) error {
	r.settings[s.ProjectID] = s
	return nil
}

func (r *memOAuth2Repo) GetIdentity(_ context.Context, projectID, provider, providerUserID string) (OAuth2Identity, error) {
	for _, ident := range r.identities {
		if ident.ProjectID == projectID && ident.Provider == provider && ident.ProviderUserID == providerUserID {
			return ident, nil
		}
	}
	return OAuth2Identity{}, ErrOAuth2NotFound
}

func (r *memOAuth2Repo) CreateIdentity(_ context.Context, ident OAuth2Identity) error {
	r.identities = append(r.identities, ident)
	return nil
}

func (r *memOAuth2Repo) ListIdentities(_ context.Context, projectID string) ([]OAuth2Identity, error) {
	var out []OAuth2Identity
	for _, ident := range r.identities {
		if ident.ProjectID == projectID {
			out = append(out, ident)
		}
	}
	return out, nil
}

func (r *memOAuth2Repo) DeleteIdentity(_ context.Context, projectID, endUserID, provider string) error {
	for i, ident := range r.identities {
		if ident.ProjectID == projectID && ident.EndUserID == endUserID && ident.Provider == provider {
			r.identities = append(r.identities[:i], r.identities[i+1:]...)
			return nil
		}
	}
	return ErrOAuth2NotFound
}

func (r *memOAuth2Repo) CreateFlow(_ context.Context, f OAuth2Flow) error {
	if _, exists := r.flows[f.State]; exists {
		return errors.New("state exists")
	}
	r.flows[f.State] = f
	return nil
}

func (r *memOAuth2Repo) GetFlow(_ context.Context, state string) (OAuth2Flow, error) {
	f, ok := r.flows[state]
	if !ok {
		return OAuth2Flow{}, ErrOAuth2NotFound
	}
	return f, nil
}

func (r *memOAuth2Repo) UpdateFlow(_ context.Context, f OAuth2Flow) error {
	r.flows[f.State] = f
	return nil
}

func (r *memOAuth2Repo) CountPendingFlows(_ context.Context, projectID string, now time.Time) (int64, error) {
	var n int64
	for _, f := range r.flows {
		if f.ProjectID == projectID && f.Status == OAuth2FlowPending && f.ExpiresAt.After(now) {
			n++
		}
	}
	return n, nil
}

func (r *memOAuth2Repo) DeleteExpiredFlows(_ context.Context, before time.Time) (int64, error) {
	var n int64
	for state, f := range r.flows {
		if !f.ExpiresAt.After(before) {
			delete(r.flows, state)
			n++
		}
	}
	return n, nil
}

// fakeExchanger 是 provider token / 用户信息端点的替身。
type fakeExchanger struct {
	subject string
	mu      sync.Mutex
	calls   int
}

func (f *fakeExchanger) Exchange(context.Context, ProviderEndpoint, string, string, string, string, string) (OAuth2Token, error) {
	return OAuth2Token{AccessToken: "access-token"}, nil
}

func (f *fakeExchanger) UserInfo(context.Context, ProviderEndpoint, string) (OAuth2UserInfo, error) {
	return OAuth2UserInfo{Subject: f.subject, Email: "user@example.com", Name: "User"}, nil
}

func newOAuth2TestService(t *testing.T) (*OAuth2Service, *memOAuth2Repo, *fakeExchanger, *memEndUserRepo) {
	t.Helper()
	repo := newMemOAuth2Repo()
	userRepo := &memEndUserRepo{items: map[string]EndUser{}}
	users := NewEndUserService(userRepo, "test-secret")
	exchanger := &fakeExchanger{subject: "google-user-1"}
	svc := NewOAuth2Service(repo, users, exchanger)
	return svc, repo, exchanger, userRepo
}

func enableGoogle(t *testing.T, repo *memOAuth2Repo, projectID string) {
	t.Helper()
	repo.providers[projectID+"/google"] = OAuth2Provider{
		ProjectID: projectID, Provider: "google", Enabled: true,
		ClientID: "client-id", ClientSecret: "client-secret",
	}
	repo.settings[projectID] = OAuth2Settings{
		ProjectID: projectID, ReturnOrigins: []string{"https://app.example.com"}, AutoSignup: true,
	}
}

func TestOAuth2StartRejectsReturnURLOutsideWhitelist(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	_, err := svc.Start(context.Background(), "p1", "google", "https://evil.example.com/login", "https://api.example.com/cb")
	if !errors.Is(err, ErrOAuth2ReturnURLNotAllowed) {
		t.Fatalf("want ErrOAuth2ReturnURLNotAllowed, got %v", err)
	}
	if len(repo.flows) != 0 {
		t.Fatalf("flow must not be created, got %d", len(repo.flows))
	}
}

func TestOAuth2StartRejectsDisabledProvider(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	p := repo.providers["p1/google"]
	p.Enabled = false
	repo.providers["p1/google"] = p
	_, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if !errors.Is(err, ErrOAuth2ProviderDisabled) {
		t.Fatalf("want ErrOAuth2ProviderDisabled, got %v", err)
	}
}

func TestOAuth2FullFlowIssuesEndUserToken(t *testing.T) {
	svc, repo, _, userRepo := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	start, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.AuthURL)
	if u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") == "" {
		t.Fatalf("auth url must carry S256 code challenge: %s", start.AuthURL)
	}
	if strings.Contains(start.AuthURL, "code_verifier") {
		t.Fatalf("auth url must not carry code verifier")
	}
	cb, err := svc.Callback(context.Background(), "p1", start.State, "auth-code", "")
	if err != nil {
		t.Fatal(err)
	}
	if cb.LoginCode == "" {
		t.Fatalf("callback must return login code")
	}
	result, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State)
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsNew || result.Token == "" || result.Provider != "google" {
		t.Fatalf("unexpected exchange result: %+v", result)
	}
	claims, err := VerifyEndUserToken("test-secret", result.Token, "p1")
	if err != nil || claims.Audience != "enduser" || claims.Type != "enduser" {
		t.Fatalf("token must be enduser token in project p1: %v %+v", err, claims)
	}
	if len(userRepo.items) != 1 {
		t.Fatalf("expected one end user, got %d", len(userRepo.items))
	}
	if len(repo.identities) != 1 || repo.identities[0].ProviderUserID != "google-user-1" {
		t.Fatalf("identity must be recorded: %+v", repo.identities)
	}
	start2, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if err != nil {
		t.Fatal(err)
	}
	cb2, err := svc.Callback(context.Background(), "p1", start2.State, "auth-code-2", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.Exchange(context.Background(), "p1", cb2.LoginCode, start2.State)
	if err != nil {
		t.Fatal(err)
	}
	if again.IsNew || again.User.ID != result.User.ID || len(userRepo.items) != 1 || len(repo.identities) != 1 {
		t.Fatalf("repeat login must reuse the linked user: first=%+v again=%+v", result, again)
	}
}

func TestOAuth2ExchangeRejectsReplay(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	start, _ := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	cb, err := svc.Callback(context.Background(), "p1", start.State, "auth-code", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State); !errors.Is(err, ErrOAuth2LoginCodeInvalid) {
		t.Fatalf("replay must be rejected, got %v", err)
	}
}

func TestOAuth2CallbackRejectsCrossProjectState(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	start, _ := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if _, err := svc.Callback(context.Background(), "p2", start.State, "auth-code", ""); !errors.Is(err, ErrOAuth2FlowInvalid) {
		t.Fatalf("cross-project state must be rejected, got %v", err)
	}
}

func TestOAuth2ExchangeRejectsDisabledEndUser(t *testing.T) {
	svc, repo, _, userRepo := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	start, _ := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	cb, _ := svc.Callback(context.Background(), "p1", start.State, "auth-code", "")
	first, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State)
	if err != nil {
		t.Fatal(err)
	}
	for k, u := range userRepo.items {
		u.Status = "disabled"
		userRepo.items[k] = u
	}
	_ = first
	start2, _ := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	cb2, _ := svc.Callback(context.Background(), "p1", start2.State, "auth-code", "")
	if _, err := svc.Exchange(context.Background(), "p1", cb2.LoginCode, start2.State); !errors.Is(err, ErrEndUserDisabled) {
		t.Fatalf("disabled end user must not get a session, got %v", err)
	}
}

func TestOAuth2SignupDisabledRejectsNewUser(t *testing.T) {
	svc, repo, exchanger, userRepo := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	s := repo.settings["p1"]
	s.AutoSignup = false
	repo.settings["p1"] = s
	exchanger.subject = "brand-new-user"
	start, _ := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	cb, _ := svc.Callback(context.Background(), "p1", start.State, "auth-code", "")
	if _, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State); !errors.Is(err, ErrOAuth2SignupDisabled) {
		t.Fatalf("want ErrOAuth2SignupDisabled, got %v", err)
	}
	if len(userRepo.items) != 0 {
		t.Fatalf("no end user must be created")
	}
}

func TestOAuth2UpdateProviderKeepsSecretWhenOmitted(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	newID := "new-client-id"
	saved, secretChanged, err := svc.UpdateProvider(context.Background(), "p1", "google", OAuth2ProviderUpdate{ClientID: &newID})
	if err != nil {
		t.Fatal(err)
	}
	if secretChanged || saved.ClientSecret != "client-secret" || saved.ClientID != "new-client-id" {
		t.Fatalf("secret must be kept when omitted: %+v changed=%v", saved, secretChanged)
	}
}

func TestOAuth2PendingFlowLimit(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	for i := 0; i < OAuth2MaxPendingFlows; i++ {
		if _, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb"); !errors.Is(err, ErrOAuth2TooManyPending) {
		t.Fatalf("want ErrOAuth2TooManyPending, got %v", err)
	}
}

func TestOAuth2NewProjectDefaults(t *testing.T) {
	svc, _, _, _ := newOAuth2TestService(t)
	providers, err := svc.ListProviders(context.Background(), "new-project")
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].Provider != OAuth2ProviderGoogle || providers[0].Enabled || providers[0].Configured() {
		t.Fatalf("new project providers must be readable and disabled: %+v", providers)
	}
	enabled, err := svc.EnabledProviders(context.Background(), "new-project")
	if err != nil || len(enabled) != 0 {
		t.Fatalf("new project must not enable OAuth2: providers=%v err=%v", enabled, err)
	}
	settings, err := svc.GetSettings(context.Background(), "new-project")
	if err != nil || !settings.AutoSignup || len(settings.ReturnOrigins) != 0 {
		t.Fatalf("unexpected default settings: %+v err=%v", settings, err)
	}
}

func TestOAuth2RejectsExpiredAndReplayedState(t *testing.T) {
	svc, repo, _, _ := newOAuth2TestService(t)
	enableGoogle(t, repo, "p1")
	start, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Callback(context.Background(), "p1", start.State, "auth-code", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Callback(context.Background(), "p1", start.State, "auth-code", ""); !errors.Is(err, ErrOAuth2FlowInvalid) {
		t.Fatalf("state replay must be rejected, got %v", err)
	}
	expired, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Now().Add(oauth2FlowTTL + time.Second) }
	if _, err := svc.Callback(context.Background(), "p1", expired.State, "auth-code", ""); !errors.Is(err, ErrOAuth2FlowInvalid) {
		t.Fatalf("expired state must be rejected, got %v", err)
	}
	removed, err := svc.CleanupExpiredFlows(context.Background())
	if err != nil || removed != 2 || len(repo.flows) != 0 {
		t.Fatalf("expired flows must be cleaned: removed=%d left=%d err=%v", removed, len(repo.flows), err)
	}
}

type failingOAuth2Exchanger struct{ err error }

func (f failingOAuth2Exchanger) Exchange(context.Context, ProviderEndpoint, string, string, string, string, string) (OAuth2Token, error) {
	return OAuth2Token{}, f.err
}

func (f failingOAuth2Exchanger) UserInfo(context.Context, ProviderEndpoint, string) (OAuth2UserInfo, error) {
	return OAuth2UserInfo{}, f.err
}

func TestOAuth2ExchangeProviderFailure(t *testing.T) {
	svc, repo, _, userRepo := newOAuth2TestService(t)
	svc.http = failingOAuth2Exchanger{err: errors.New("provider unavailable")}
	enableGoogle(t, repo, "p1")
	start, err := svc.Start(context.Background(), "p1", "google", "https://app.example.com/login", "https://api.example.com/cb")
	if err != nil {
		t.Fatal(err)
	}
	cb, err := svc.Callback(context.Background(), "p1", start.State, "auth-code", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Exchange(context.Background(), "p1", cb.LoginCode, start.State); !errors.Is(err, ErrOAuth2ExchangeFailed) {
		t.Fatalf("provider failure must map to exchange failure, got %v", err)
	}
	if len(userRepo.items) != 0 {
		t.Fatal("provider failure must not create an end user")
	}
}
