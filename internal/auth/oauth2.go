// 文件说明：oauth2.go — 项目级 OAuth2 登录领域服务（add-project-oauth2-provider）
//
// 用法
//
//	svc := auth.NewOAuth2Service(repo, endUsers, nil)
//	start, err := svc.Start(ctx, projectID, "google", returnUrl, callbackURL)
//	cb, err := svc.Callback(ctx, projectID, state, code, "")
//	result, err := svc.Exchange(ctx, projectID, cb.LoginCode, state)
//
// 调用架构
//
//	[上游] internal/api/iamhttp（OAuth2 handler）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/auth/oauth2.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方；仓储由 internal/systemdb 提供 SQL 实现
//	[同包] enduser.go（终端用户创建与会话签发）
//
// 主要符号
//
//	type OAuth2Repository interface {…}
//	type OAuth2Provider / OAuth2Settings / OAuth2Identity / OAuth2Flow
//	type OAuth2TokenExchanger interface {…} / OAuth2HTTPExchanger
//	NewOAuth2Service / EnabledProviders / Start / Callback / Exchange
//	ListProviders / UpdateProvider / GetSettings / UpdateSettings
//	DeleteIdentity / CleanupExpiredFlows
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OAuth2 领域错误。
var (
	ErrOAuth2ProviderDisabled    = errors.New("auth: oauth2 provider disabled")
	ErrOAuth2ProviderUnknown     = errors.New("auth: oauth2 provider unknown")
	ErrOAuth2ReturnURLNotAllowed = errors.New("auth: oauth2 return url not allowed")
	ErrOAuth2FlowInvalid         = errors.New("auth: oauth2 flow invalid")
	ErrOAuth2LoginCodeInvalid    = errors.New("auth: oauth2 login code invalid")
	ErrOAuth2ExchangeFailed      = errors.New("auth: oauth2 exchange failed")
	ErrOAuth2SignupDisabled      = errors.New("auth: oauth2 signup disabled")
	ErrOAuth2TooManyPending      = errors.New("auth: oauth2 too many pending flows")
	ErrOAuth2SettingsInvalid     = errors.New("auth: oauth2 settings invalid")
	// ErrOAuth2NotFound 表示请求的 OAuth2 记录不存在（provider / settings / identity / flow）。
	ErrOAuth2NotFound = errors.New("auth: oauth2 record not found")
)

// OAuth2ProviderGoogle 是 P0 唯一内置 provider。
const OAuth2ProviderGoogle = "google"

// oauth2FlowTTL 是授权流程有效期。
const oauth2FlowTTL = 10 * time.Minute

// OAuth2MaxPendingFlows 是每项目未完成授权流程上限。
const OAuth2MaxPendingFlows = 200

// OAuth2MaxReturnOrigins 是回跳白名单上限。
const OAuth2MaxReturnOrigins = 20

// OAuth2Provider 是项目级 provider 配置；ClientSecret 只在服务端使用。
type OAuth2Provider struct {
	ProjectID    string
	Provider     string
	Enabled      bool
	ClientID     string
	ClientSecret string
	UpdatedAt    time.Time
}

// Configured 表示 client id 与 secret 均已填写。
func (p OAuth2Provider) Configured() bool {
	return strings.TrimSpace(p.ClientID) != "" && strings.TrimSpace(p.ClientSecret) != ""
}

// OAuth2Settings 是项目级 OAuth2 设置（回跳白名单 + 自动注册开关）。
type OAuth2Settings struct {
	ProjectID     string
	ReturnOrigins []string
	AutoSignup    bool
	UpdatedAt     time.Time
}

// OAuth2Identity 是终端用户与 provider 身份的关联。
type OAuth2Identity struct {
	ID             string
	ProjectID      string
	EndUserID      string
	Provider       string
	ProviderUserID string
	Email          string
	CreatedAt      time.Time
}

// OAuth2Flow 是授权流程状态；AuthCode / CodeVerifier / LoginCodeHash 不出服务端。
type OAuth2Flow struct {
	State        string
	ProjectID    string
	Provider     string
	CodeVerifier string
	ReturnURL    string
	// RedirectURI 是发起授权时提交给 provider 的回调地址，兑换时必须原样回传。
	RedirectURI   string
	AuthCode      string
	LoginCodeHash string
	Status        string // pending | exchanged | failed
	ExpiresAt     time.Time
}

// OAuth2 flow 状态。
const (
	OAuth2FlowPending   = "pending"
	OAuth2FlowExchanged = "exchanged"
	OAuth2FlowFailed    = "failed"
)

// OAuth2Repository 是 OAuth2 状态的仓储接口（systemdb 提供 SQL 实现）。
// 流程的 RedirectURI 随 CreateFlow 落库，兑换时原样回传给 provider。
type OAuth2Repository interface {
	GetProvider(ctx context.Context, projectID, provider string) (OAuth2Provider, error)
	ListProviders(ctx context.Context, projectID string) ([]OAuth2Provider, error)
	PutProvider(ctx context.Context, p OAuth2Provider) error
	GetSettings(ctx context.Context, projectID string) (OAuth2Settings, error)
	PutSettings(ctx context.Context, s OAuth2Settings) error
	GetIdentity(ctx context.Context, projectID, provider, providerUserID string) (OAuth2Identity, error)
	CreateIdentity(ctx context.Context, ident OAuth2Identity) error
	ListIdentities(ctx context.Context, projectID string) ([]OAuth2Identity, error)
	DeleteIdentity(ctx context.Context, projectID, endUserID, provider string) error
	CreateFlow(ctx context.Context, f OAuth2Flow) error
	GetFlow(ctx context.Context, state string) (OAuth2Flow, error)
	UpdateFlow(ctx context.Context, f OAuth2Flow) error
	CountPendingFlows(ctx context.Context, projectID string, now time.Time) (int64, error)
	DeleteExpiredFlows(ctx context.Context, before time.Time) (int64, error)
}

// ProviderEndpoint 是内置 provider 的 OAuth2 端点。
type ProviderEndpoint struct {
	AuthURL     string
	TokenURL    string
	UserInfoURL string
	Scope       string
}

// BuiltinOAuth2Providers 是 P0 内置 provider 端点表。
var BuiltinOAuth2Providers = map[string]ProviderEndpoint{
	OAuth2ProviderGoogle: {
		AuthURL:     "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:    "https://oauth2.googleapis.com/token",
		UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Scope:       "openid email profile",
	},
}

// OAuth2Token 是 provider token 端点返回的访问令牌。
type OAuth2Token struct {
	AccessToken string
}

// OAuth2UserInfo 是 provider 用户信息端点的归一化结果。
type OAuth2UserInfo struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// OAuth2TokenExchanger 抽象与 provider 的 token 交换与用户信息读取（测试用替身）。
type OAuth2TokenExchanger interface {
	Exchange(ctx context.Context, ep ProviderEndpoint, clientID, clientSecret, code, redirectURI, codeVerifier string) (OAuth2Token, error)
	UserInfo(ctx context.Context, ep ProviderEndpoint, accessToken string) (OAuth2UserInfo, error)
}

// OAuth2StartResult 是发起授权的响应。
type OAuth2StartResult struct {
	AuthURL   string
	State     string
	ExpiresIn int64
}

// OAuth2CallbackResult 是回调结果；LoginCode 只回给前端一次。
type OAuth2CallbackResult struct {
	State     string
	LoginCode string
	ReturnURL string
	// Failed 表示 provider 返回了错误或 state 无效；此时不生成 LoginCode。
	Failed bool
}

// OAuth2ExchangeResult 是兑换结果。
type OAuth2ExchangeResult struct {
	Token     string
	ExpiresIn int64
	Provider  string
	IsNew     bool
	User      EndUser
}

// OAuth2ProviderUpdate 是 provider 配置更新入参；指针为 nil 表示保留原值。
type OAuth2ProviderUpdate struct {
	Enabled      *bool
	ClientID     *string
	ClientSecret *string
}

// OAuth2Service 是项目级 OAuth2 领域服务。
type OAuth2Service struct {
	repo   OAuth2Repository
	users  *EndUserService
	http   OAuth2TokenExchanger
	now    func() time.Time
	random func([]byte) (int, error)
}

// NewOAuth2Service 构造 OAuth2 服务。users 为 nil 时只可管理配置，不能登录。
func NewOAuth2Service(repo OAuth2Repository, users *EndUserService, exchanger OAuth2TokenExchanger) *OAuth2Service {
	if exchanger == nil {
		exchanger = NewOAuth2HTTPExchanger()
	}
	return &OAuth2Service{
		repo:   repo,
		users:  users,
		http:   exchanger,
		now:    time.Now,
		random: rand.Reader.Read,
	}
}

// Enabled 表示登录链路是否可用（终端用户服务与 provider 交换器均已装配）。
func (s *OAuth2Service) Enabled() bool { return s != nil && s.users != nil && s.http != nil }

// EnabledProviders 返回已启用且配置完整的 provider 名列表。
func (s *OAuth2Service) EnabledProviders(ctx context.Context, projectID string) ([]string, error) {
	providers, err := s.repo.ListProviders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		if p.Enabled && p.Configured() {
			names = append(names, p.Provider)
		}
	}
	sortStrings(names)
	return names, nil
}

// Start 发起授权：校验 provider 与回跳白名单，检查未完成流程上限，
// 生成 state 与 PKCE，保存流程并返回授权地址。
func (s *OAuth2Service) Start(ctx context.Context, projectID, provider, returnURL, callbackURL string) (OAuth2StartResult, error) {
	ep, ok := BuiltinOAuth2Providers[provider]
	if !ok {
		return OAuth2StartResult{}, ErrOAuth2ProviderUnknown
	}
	cfg, err := s.repo.GetProvider(ctx, projectID, provider)
	if err != nil {
		return OAuth2StartResult{}, err
	}
	if !cfg.Enabled || !cfg.Configured() {
		return OAuth2StartResult{}, ErrOAuth2ProviderDisabled
	}
	settings, err := s.repo.GetSettings(ctx, projectID)
	if err != nil {
		return OAuth2StartResult{}, err
	}
	if !returnOriginAllowed(settings.ReturnOrigins, returnURL) {
		return OAuth2StartResult{}, ErrOAuth2ReturnURLNotAllowed
	}
	if n, err := s.repo.CountPendingFlows(ctx, projectID, s.now()); err != nil {
		return OAuth2StartResult{}, err
	} else if n >= OAuth2MaxPendingFlows {
		return OAuth2StartResult{}, ErrOAuth2TooManyPending
	}
	state, err := s.randomToken(32)
	if err != nil {
		return OAuth2StartResult{}, err
	}
	verifier, err := s.randomToken(64)
	if err != nil {
		return OAuth2StartResult{}, err
	}
	now := s.now().UTC()
	query := url.Values{}
	query.Set("client_id", cfg.ClientID)
	query.Set("redirect_uri", callbackURL)
	query.Set("response_type", "code")
	query.Set("scope", ep.Scope)
	query.Set("state", state)
	query.Set("code_challenge", pkceChallenge(verifier))
	query.Set("code_challenge_method", "S256")
	flow := OAuth2Flow{
		State:        state,
		ProjectID:    projectID,
		Provider:     provider,
		CodeVerifier: verifier,
		ReturnURL:    strings.TrimSpace(returnURL),
		RedirectURI:  callbackURL,
		Status:       OAuth2FlowPending,
		ExpiresAt:    now.Add(oauth2FlowTTL),
	}
	if err := s.repo.CreateFlow(ctx, flow); err != nil {
		return OAuth2StartResult{}, err
	}
	return OAuth2StartResult{
		AuthURL:   ep.AuthURL + "?" + query.Encode(),
		State:     state,
		ExpiresIn: int64(oauth2FlowTTL.Seconds()),
	}, nil
}

// Callback 处理 provider 重定向：校验 state，保存授权 code，生成一次性 login_code。
// state 无效时返回 ErrOAuth2FlowInvalid，不生成 login_code。
func (s *OAuth2Service) Callback(ctx context.Context, projectID, state, code, providerError string) (OAuth2CallbackResult, error) {
	if strings.TrimSpace(state) == "" {
		return OAuth2CallbackResult{Failed: true}, ErrOAuth2FlowInvalid
	}
	flow, err := s.repo.GetFlow(ctx, state)
	if err != nil {
		return OAuth2CallbackResult{Failed: true}, ErrOAuth2FlowInvalid
	}
	if flow.ProjectID != projectID || flow.Status != OAuth2FlowPending || flow.AuthCode != "" || flow.LoginCodeHash != "" || !s.now().Before(flow.ExpiresAt) {
		return OAuth2CallbackResult{State: state, Failed: true}, ErrOAuth2FlowInvalid
	}
	if providerError != "" || strings.TrimSpace(code) == "" {
		flow.Status = OAuth2FlowFailed
		_ = s.repo.UpdateFlow(ctx, flow)
		return OAuth2CallbackResult{State: state, ReturnURL: flow.ReturnURL, Failed: true}, ErrOAuth2FlowInvalid
	}
	loginCode, err := s.randomToken(32)
	if err != nil {
		return OAuth2CallbackResult{State: state, Failed: true}, err
	}
	flow.AuthCode = code
	flow.LoginCodeHash = hashLoginCode(loginCode)
	if err := s.repo.UpdateFlow(ctx, flow); err != nil {
		return OAuth2CallbackResult{State: state, Failed: true}, err
	}
	return OAuth2CallbackResult{State: state, LoginCode: loginCode, ReturnURL: flow.ReturnURL}, nil
}

// Exchange 用 login_code + state 换取终端用户会话。
// 流程在校验通过后立即置为 exchanged，即使与 provider 通信失败也不可重放。
func (s *OAuth2Service) Exchange(ctx context.Context, projectID, loginCode, state string) (OAuth2ExchangeResult, error) {
	if !s.Enabled() {
		return OAuth2ExchangeResult{}, ErrOAuth2ExchangeFailed
	}
	if strings.TrimSpace(state) == "" || strings.TrimSpace(loginCode) == "" {
		return OAuth2ExchangeResult{}, ErrOAuth2LoginCodeInvalid
	}
	flow, err := s.repo.GetFlow(ctx, state)
	if err != nil {
		return OAuth2ExchangeResult{}, ErrOAuth2LoginCodeInvalid
	}
	if flow.ProjectID != projectID || flow.Status != OAuth2FlowPending || !s.now().Before(flow.ExpiresAt) {
		return OAuth2ExchangeResult{}, ErrOAuth2LoginCodeInvalid
	}
	if flow.LoginCodeHash == "" || flow.LoginCodeHash != hashLoginCode(loginCode) {
		return OAuth2ExchangeResult{}, ErrOAuth2LoginCodeInvalid
	}
	flow.Status = OAuth2FlowExchanged
	if err := s.repo.UpdateFlow(ctx, flow); err != nil {
		return OAuth2ExchangeResult{}, err
	}
	cfg, err := s.repo.GetProvider(ctx, projectID, flow.Provider)
	if err != nil {
		return OAuth2ExchangeResult{}, err
	}
	ep, ok := BuiltinOAuth2Providers[flow.Provider]
	if !ok || !cfg.Configured() {
		return OAuth2ExchangeResult{}, ErrOAuth2ExchangeFailed
	}
	token, err := s.http.Exchange(ctx, ep, cfg.ClientID, cfg.ClientSecret, flow.AuthCode, flow.RedirectURI, flow.CodeVerifier)
	if err != nil {
		return OAuth2ExchangeResult{}, ErrOAuth2ExchangeFailed
	}
	info, err := s.http.UserInfo(ctx, ep, token.AccessToken)
	if err != nil || strings.TrimSpace(info.Subject) == "" {
		return OAuth2ExchangeResult{}, ErrOAuth2ExchangeFailed
	}
	ident, err := s.repo.GetIdentity(ctx, projectID, flow.Provider, info.Subject)
	var user EndUser
	isNew := false
	switch {
	case err == nil:
		user, err = s.users.GetByID(ctx, ident.EndUserID)
		if err != nil {
			return OAuth2ExchangeResult{}, err
		}
	case errors.Is(err, ErrOAuth2NotFound):
		settings, serr := s.repo.GetSettings(ctx, projectID)
		if serr != nil {
			return OAuth2ExchangeResult{}, serr
		}
		if !settings.AutoSignup {
			return OAuth2ExchangeResult{}, ErrOAuth2SignupDisabled
		}
		user, err = s.users.SignupOAuth(ctx, projectID, flow.Provider, info)
		if err != nil {
			return OAuth2ExchangeResult{}, err
		}
		if err := s.repo.CreateIdentity(ctx, OAuth2Identity{
			ID:             newID(),
			ProjectID:      projectID,
			EndUserID:      user.ID,
			Provider:       flow.Provider,
			ProviderUserID: info.Subject,
			Email:          info.Email,
			CreatedAt:      s.now().UTC(),
		}); err != nil {
			return OAuth2ExchangeResult{}, err
		}
		isNew = true
	default:
		return OAuth2ExchangeResult{}, err
	}
	if user.Status != "active" {
		return OAuth2ExchangeResult{}, ErrEndUserDisabled
	}
	signed, err := s.users.IssueToken(user)
	if err != nil {
		return OAuth2ExchangeResult{}, err
	}
	return OAuth2ExchangeResult{
		Token:     signed,
		ExpiresIn: int64(EndUserTokenTTL.Seconds()),
		Provider:  flow.Provider,
		IsNew:     isNew,
		User:      user,
	}, nil
}

// ListProviders 返回项目全部内置 provider 的配置（含未配置项，按名排序）。
func (s *OAuth2Service) ListProviders(ctx context.Context, projectID string) ([]OAuth2Provider, error) {
	stored, err := s.repo.ListProviders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]OAuth2Provider, len(stored))
	for _, p := range stored {
		byName[p.Provider] = p
	}
	out := make([]OAuth2Provider, 0, len(BuiltinOAuth2Providers))
	for name := range BuiltinOAuth2Providers {
		if p, ok := byName[name]; ok {
			out = append(out, p)
			continue
		}
		out = append(out, OAuth2Provider{ProjectID: projectID, Provider: name})
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Provider < out[j-1].Provider; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// UpdateProvider 更新 provider 配置；nil 字段表示保留原值，空 secret 表示不替换。
// 第二个返回值表示本次是否写入了新的 secret（供审计记录）。
func (s *OAuth2Service) UpdateProvider(ctx context.Context, projectID, provider string, in OAuth2ProviderUpdate) (OAuth2Provider, bool, error) {
	if _, ok := BuiltinOAuth2Providers[provider]; !ok {
		return OAuth2Provider{}, false, ErrOAuth2ProviderUnknown
	}
	current, err := s.repo.GetProvider(ctx, projectID, provider)
	if err != nil && !errors.Is(err, ErrOAuth2NotFound) {
		return OAuth2Provider{}, false, err
	}
	secretChanged := false
	if in.Enabled != nil {
		current.Enabled = *in.Enabled
	}
	if in.ClientID != nil {
		current.ClientID = strings.TrimSpace(*in.ClientID)
	}
	if in.ClientSecret != nil && strings.TrimSpace(*in.ClientSecret) != "" {
		current.ClientSecret = strings.TrimSpace(*in.ClientSecret)
		secretChanged = true
	}
	current.ProjectID = projectID
	current.Provider = provider
	current.UpdatedAt = s.now().UTC()
	if current.Enabled && !current.Configured() {
		return OAuth2Provider{}, false, ErrOAuth2ProviderDisabled
	}
	if err := s.repo.PutProvider(ctx, current); err != nil {
		return OAuth2Provider{}, false, err
	}
	return current, secretChanged, nil
}

// GetSettings 返回项目 OAuth2 设置；无记录时返回默认（空白名单、允许自动注册）。
func (s *OAuth2Service) GetSettings(ctx context.Context, projectID string) (OAuth2Settings, error) {
	settings, err := s.repo.GetSettings(ctx, projectID)
	if errors.Is(err, ErrOAuth2NotFound) {
		return OAuth2Settings{ProjectID: projectID, AutoSignup: true, ReturnOrigins: []string{}}, nil
	}
	if err != nil {
		return OAuth2Settings{}, err
	}
	return settings, nil
}

// UpdateSettings 校验并保存回跳白名单与自动注册开关。
func (s *OAuth2Service) UpdateSettings(ctx context.Context, projectID string, origins []string, autoSignup bool) (OAuth2Settings, error) {
	if len(origins) > OAuth2MaxReturnOrigins {
		return OAuth2Settings{}, fmt.Errorf("%w: too many origins", ErrOAuth2SettingsInvalid)
	}
	cleaned := make([]string, 0, len(origins))
	seen := map[string]struct{}{}
	for _, raw := range origins {
		origin, err := normalizeOrigin(raw)
		if err != nil {
			return OAuth2Settings{}, fmt.Errorf("%w: %v", ErrOAuth2SettingsInvalid, err)
		}
		if _, dup := seen[origin]; dup {
			continue
		}
		seen[origin] = struct{}{}
		cleaned = append(cleaned, origin)
	}
	settings := OAuth2Settings{
		ProjectID:     projectID,
		ReturnOrigins: cleaned,
		AutoSignup:    autoSignup,
		UpdatedAt:     s.now().UTC(),
	}
	if err := s.repo.PutSettings(ctx, settings); err != nil {
		return OAuth2Settings{}, err
	}
	return settings, nil
}

// DeleteIdentity 解除终端用户与 provider 的关联。
func (s *OAuth2Service) DeleteIdentity(ctx context.Context, projectID, endUserID, provider string) error {
	return s.repo.DeleteIdentity(ctx, projectID, endUserID, provider)
}

// ListIdentities 列出项目全部 OAuth 身份关联（管理接口用）。
func (s *OAuth2Service) ListIdentities(ctx context.Context, projectID string) ([]OAuth2Identity, error) {
	return s.repo.ListIdentities(ctx, projectID)
}

// CleanupExpiredFlows 删除过期授权流程，供维护任务调用。
func (s *OAuth2Service) CleanupExpiredFlows(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredFlows(ctx, s.now().UTC())
}

func (s *OAuth2Service) randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := s.random(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func hashLoginCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// normalizeOrigin 把 URL 规整为 scheme://host[:port]（小写，不带路径 / 查询 / 片段）。
func normalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("invalid origin")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("origin scheme must be http or https")
	}
	if u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", errors.New("origin must be scheme://host[:port] only")
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}

// returnOriginAllowed 判断 return_url 的 origin 是否精确命中白名单。
func returnOriginAllowed(origins []string, returnURL string) bool {
	u, err := url.Parse(strings.TrimSpace(returnURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	origin := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	for _, allowed := range origins {
		if allowed == origin {
			return true
		}
	}
	return false
}

// OAuth2HTTPExchanger 是基于标准库的 provider token / 用户信息客户端。
type OAuth2HTTPExchanger struct {
	Client *http.Client
}

// NewOAuth2HTTPExchanger 构造带超时的默认交换器。
func NewOAuth2HTTPExchanger() OAuth2HTTPExchanger {
	return OAuth2HTTPExchanger{Client: &http.Client{Timeout: 10 * time.Second}}
}

// Exchange 以授权 code + PKCE verifier 换取 access token。
func (e OAuth2HTTPExchanger) Exchange(ctx context.Context, ep ProviderEndpoint, clientID, clientSecret, code, redirectURI, codeVerifier string) (OAuth2Token, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return OAuth2Token{}, ErrOAuth2ExchangeFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := e.client().Do(req)
	if err != nil {
		return OAuth2Token{}, ErrOAuth2ExchangeFailed
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return OAuth2Token{}, ErrOAuth2ExchangeFailed
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.AccessToken == "" {
		return OAuth2Token{}, ErrOAuth2ExchangeFailed
	}
	return OAuth2Token{AccessToken: payload.AccessToken}, nil
}

// UserInfo 用 access token 读取 provider 用户信息并归一化。
func (e OAuth2HTTPExchanger) UserInfo(ctx context.Context, ep ProviderEndpoint, accessToken string) (OAuth2UserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.UserInfoURL, nil)
	if err != nil {
		return OAuth2UserInfo{}, ErrOAuth2ExchangeFailed
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := e.client().Do(req)
	if err != nil {
		return OAuth2UserInfo{}, ErrOAuth2ExchangeFailed
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode != http.StatusOK {
		return OAuth2UserInfo{}, ErrOAuth2ExchangeFailed
	}
	var payload struct {
		Subject  string `json:"sub"`
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return OAuth2UserInfo{}, ErrOAuth2ExchangeFailed
	}
	return OAuth2UserInfo{
		Subject:       payload.Subject,
		Email:         payload.Email,
		EmailVerified: payload.Verified,
		Name:          payload.Name,
	}, nil
}

func (e OAuth2HTTPExchanger) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}
	return http.DefaultClient
}
