// 文件说明：oauth2_handler.go — 项目级 OAuth2 登录的 HTTP 入口（add-project-oauth2-provider）
//
// 用法
//
//	h := iamhttp.NewOAuth2Handler(svc, publicURL).WithEndUsers(users).WithAudit(audit)
//	公开（挂 mountPublicAuthRoutes）：
//	  GET  /v1/projects/:projectID/end-users/auth-methods
//	  POST /v1/projects/:projectID/end-users/oauth2/start
//	  GET  /v1/projects/:projectID/end-users/oauth2/callback
//	  POST /v1/projects/:projectID/end-users/oauth2/exchange
//	管理（挂 /v1 平台鉴权组，要求 project:admin）：
//	  GET    .../end-users/oauth2/providers
//	  PUT    .../end-users/oauth2/providers/:provider
//	  GET|PUT .../end-users/oauth2/settings
//	  GET    .../end-users
//	  DELETE .../end-users/:endUserID/oauth2/identities/:provider
//
// 调用架构
//
//	[上游] internal/api（router / routes_v1）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/iamhttp/oauth2_handler.go
//	         │ 依赖
//	         ▼
//	[下游] internal/auth（OAuth2 领域服务）、internal/api/httpkit
//
// 主要符号
//
//	type OAuth2Handler struct{…}
//	NewOAuth2Handler / AuthMethods / Start / Callback / Exchange
//	ListProviders / UpdateProvider / GetSettings / PutSettings
//	ListEndUsers / DeleteIdentity / CallbackURL
package iamhttp

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// OAuth2Handler 处理项目级 OAuth2 登录与管理接口。
type OAuth2Handler struct {
	svc       *auth.OAuth2Service
	endUsers  *auth.EndUserService
	publicURL string
	audit     httpkit.AuditService
}

// NewOAuth2Handler 构造。publicURL 是配置的对外基址（http.public_url），可为空。
func NewOAuth2Handler(svc *auth.OAuth2Service, publicURL string) *OAuth2Handler {
	return &OAuth2Handler{svc: svc, publicURL: strings.TrimSpace(publicURL)}
}

// WithEndUsers 注入终端用户服务（管理接口分页列出终端用户用）。
func (h *OAuth2Handler) WithEndUsers(users *auth.EndUserService) *OAuth2Handler {
	h.endUsers = users
	return h
}

// WithAudit 注入审计服务（可为 nil）。
func (h *OAuth2Handler) WithAudit(a httpkit.AuditService) *OAuth2Handler {
	h.audit = a
	return h
}

// CallbackURL 返回应登记到 provider 控制台的回调地址。
// 基址优先取配置的对外基址；未配置时回退请求自身（仅用于展示，不参与鉴权）。
func (h *OAuth2Handler) CallbackURL(c echo.Context) string {
	base := h.publicURL
	if base == "" {
		base = httpkit.PublicBaseURL(c, "", "")
	}
	return strings.TrimRight(base, "/") + callbackPath(c.Param("projectID"))
}

func callbackPath(projectID string) string {
	return "/v1/projects/" + url.PathEscape(projectID) + "/end-users/oauth2/callback"
}

type oauth2ProviderView struct {
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	Enabled          bool   `json:"enabled"`
	Configured       bool   `json:"configured"`
	ClientID         string `json:"client_id,omitempty"`
	SecretConfigured bool   `json:"secret_configured"`
}

func providerViews(providers []auth.OAuth2Provider, publicOnly bool) []oauth2ProviderView {
	out := make([]oauth2ProviderView, 0, len(providers))
	for _, p := range providers {
		if publicOnly && (!p.Enabled || !p.Configured()) {
			continue
		}
		v := oauth2ProviderView{
			Name:             p.Provider,
			DisplayName:      providerDisplayName(p.Provider),
			Enabled:          p.Enabled,
			Configured:       p.Configured(),
			SecretConfigured: strings.TrimSpace(p.ClientSecret) != "",
		}
		if !publicOnly {
			v.ClientID = p.ClientID
		}
		out = append(out, v)
	}
	return out
}

func providerDisplayName(name string) string {
	switch name {
	case auth.OAuth2ProviderGoogle:
		return "Google"
	case "":
		return name
	default:
		// 内置 provider 只有 google；其余名字只做首字母大写（strings.Title 已弃用）。
		return strings.ToUpper(name[:1]) + name[1:]
	}
}

// AuthMethods: GET /v1/projects/:projectID/end-users/auth-methods（免认证）。
// 只返回 provider 名与显示名，不含 client id / secret / state / PKCE。
func (h *OAuth2Handler) AuthMethods(c echo.Context) error {
	projectID := c.Param("projectID")
	providers, err := h.svc.ListProviders(c.Request().Context(), projectID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	enabled := providerViews(providers, true)
	return c.JSON(http.StatusOK, map[string]any{
		"password": map[string]any{"enabled": true},
		"oauth2": map[string]any{
			"enabled":   len(enabled) > 0,
			"providers": enabled,
		},
	})
}

type oauth2StartRequest struct {
	Provider  string `json:"provider"`
	ReturnURL string `json:"return_url"`
}

// Start: POST /v1/projects/:projectID/end-users/oauth2/start（免认证）。
func (h *OAuth2Handler) Start(c echo.Context) error {
	projectID := c.Param("projectID")
	var req oauth2StartRequest
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	req.Provider = strings.TrimSpace(req.Provider)
	if req.Provider == "" || strings.TrimSpace(req.ReturnURL) == "" {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "provider and return_url required"))
	}
	start, err := h.svc.Start(c.Request().Context(), projectID, req.Provider, req.ReturnURL, h.CallbackURL(c))
	if err != nil {
		return h.startError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"provider":   req.Provider,
		"auth_url":   start.AuthURL,
		"state":      start.State,
		"expires_in": start.ExpiresIn,
	})
}

func (h *OAuth2Handler) startError(c echo.Context, err error) error {
	rid := httpkit.RequestID(c)
	switch {
	case errors.Is(err, auth.ErrOAuth2ProviderUnknown), errors.Is(err, auth.ErrOAuth2ProviderDisabled):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "oauth2_provider_disabled", "oauth2 provider is not enabled", rid))
	case errors.Is(err, auth.ErrOAuth2ReturnURLNotAllowed):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "oauth2_return_url_not_allowed", "return url is not allowed", rid))
	case errors.Is(err, auth.ErrOAuth2TooManyPending):
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusTooManyRequests, "oauth2_too_many_pending", "too many pending oauth2 flows", rid))
	default:
		return httpkit.WriteError(c, err)
	}
}

type oauth2CallbackPageData struct {
	// PayloadJSON 是回传给前端的 JSON（只含 type / state / login_code / error）。
	PayloadJSON template.JS
	// OriginJSON 是 postMessage 的目标 origin 的 JSON 字符串字面量（带引号）。
	OriginJSON template.JS
	// RedirectJSON 是回跳地址的 JSON 字符串字面量；空串表示无可回跳地址。
	RedirectJSON template.JS
}

// oauth2CallbackPage 是回调页模板：优先 postMessage 回传，opener 为空时用 fragment 跳转。
// 三个变量都由服务端 json.Marshal 生成，不把任何查询串原始文本拼进 HTML / 脚本。
var oauth2CallbackPage = template.Must(template.New("oauth2-callback").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><title>Sign in</title></head>
<body>
<noscript>JavaScript is required to finish signing in.</noscript>
<script>
(function () {
  var result = {{.PayloadJSON}};
  var targetOrigin = {{.OriginJSON}};
  var redirect = {{.RedirectJSON}};
  var delivered = false;
  function finish() {
    if (delivered) { return; }
    delivered = true;
    if (redirect) { window.location.replace(redirect); }
  }
  try {
    if (window.opener && !window.opener.closed) {
      window.opener.postMessage(result, targetOrigin);
      setTimeout(finish, 50);
      return;
    }
  } catch (e) { /* fall through to redirect */ }
  finish();
})();
</script>
</body></html>
`))

type oauth2CallbackPayload struct {
	Type      string `json:"type"`
	State     string `json:"state"`
	LoginCode string `json:"login_code,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Callback: GET /v1/projects/:projectID/end-users/oauth2/callback（provider 重定向到达）。
// 回调页把 login_code 与 state 交给前端；会话 token 绝不出现在 URL、页面或 postMessage 中。
func (h *OAuth2Handler) Callback(c echo.Context) error {
	projectID := c.Param("projectID")
	state := strings.TrimSpace(c.QueryParam("state"))
	code := strings.TrimSpace(c.QueryParam("code"))
	providerError := strings.TrimSpace(c.QueryParam("error"))
	result, err := h.svc.Callback(c.Request().Context(), projectID, state, code, providerError)

	payload := oauth2CallbackPayload{Type: "simplebase.oauth2", State: state}
	redirect := ""
	if err != nil {
		payload.Error = "oauth2_flow_invalid"
	} else {
		payload.LoginCode = result.LoginCode
		payload.State = result.State
	}
	// 回跳地址只接受该流程登记的白名单内 return_url；fragment 不随请求发往服务器。
	originLiteral := `"null"`
	if target := strings.TrimSpace(result.ReturnURL); target != "" {
		if u, perr := url.Parse(target); perr == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			originLiteral = jsonLiteral(u.Scheme + "://" + u.Host)
			fragment := url.Values{}
			fragment.Set("state", payload.State)
			if payload.LoginCode != "" {
				fragment.Set("login_code", payload.LoginCode)
			}
			if payload.Error != "" {
				fragment.Set("error", payload.Error)
			}
			u.Fragment = fragment.Encode()
			redirect = u.String()
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	c.Response().Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	c.Response().Header().Set("X-Content-Type-Options", "nosniff")
	return c.HTML(http.StatusOK, renderTemplate(oauth2CallbackPage, oauth2CallbackPageData{
		PayloadJSON:  template.JS(jsonLiteral(payload)),
		OriginJSON:   template.JS(originLiteral),
		RedirectJSON: template.JS(jsonLiteral(redirect)),
	}))
}

// jsonLiteral 返回可直接嵌入 <script> 的 JSON 字面量，并转义 <、>、& 防止提前闭合标签。
func jsonLiteral(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return strings.NewReplacer("<", `\u003c`, ">", `\u003e`, "&", `\u0026`).Replace(string(encoded))
}

func renderTemplate(t *template.Template, data any) string {
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return "<!doctype html><html><body><p>Sign-in failed.</p></body></html>"
	}
	return sb.String()
}

type oauth2ExchangeRequest struct {
	LoginCode string `json:"login_code"`
	State     string `json:"state"`
}

// Exchange: POST /v1/projects/:projectID/end-users/oauth2/exchange（免认证）。
// 响应形状与口令登录一致，另加 provider 与 is_new。
func (h *OAuth2Handler) Exchange(c echo.Context) error {
	rid := httpkit.RequestID(c)
	projectID := c.Param("projectID")
	var req oauth2ExchangeRequest
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	result, err := h.svc.Exchange(c.Request().Context(), projectID, strings.TrimSpace(req.LoginCode), strings.TrimSpace(req.State))
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrOAuth2LoginCodeInvalid):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "oauth2_login_code_invalid", "login code is invalid or expired", rid))
		case errors.Is(err, auth.ErrOAuth2SignupDisabled):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "oauth2_signup_disabled", "oauth2 sign-up is disabled", rid))
		case errors.Is(err, auth.ErrEndUserDisabled):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusForbidden, "enduser_disabled", "end user is disabled", rid))
		case errors.Is(err, auth.ErrOAuth2ExchangeFailed):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadGateway, "oauth2_exchange_failed", "failed to exchange oauth2 code", rid))
		default:
			return httpkit.WriteError(c, err)
		}
	}
	if h.audit != nil {
		kind := "enduser.oauth2_login"
		if result.IsNew {
			kind = "enduser.oauth2_signup"
		}
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{ProjectID: projectID, Kind: kind, Detail: auth.EndUserActor(result.User.ID) + " provider=" + result.Provider})
	}
	user := struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email,omitempty"`
	}{ID: result.User.ID, DisplayName: result.User.DisplayName, Email: result.User.Email}
	return c.JSON(http.StatusOK, map[string]any{
		"token":      result.Token,
		"expires_in": result.ExpiresIn,
		"provider":   result.Provider,
		"is_new":     result.IsNew,
		"user":       user,
	})
}

// ListProviders: GET .../end-users/oauth2/providers（项目管理员）。
// 响应包含 provider 配置（不含 secret）、回调地址、回跳白名单与自动注册开关。
func (h *OAuth2Handler) ListProviders(c echo.Context) error {
	projectID := httpkit.ProjectID(c)
	providers, err := h.svc.ListProviders(c.Request().Context(), projectID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	settings, err := h.svc.GetSettings(c.Request().Context(), projectID)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"providers":      providerViews(providers, false),
		"callback_url":   h.CallbackURL(c),
		"return_origins": oauth2SettingsBody(settings)["return_origins"],
		"auto_signup":    settings.AutoSignup,
	})
}

// UpdateProvider: PUT .../end-users/oauth2/providers/:provider（项目管理员）。
// 响应只返回 secret_configured；省略 client_secret 表示保留原值。
func (h *OAuth2Handler) UpdateProvider(c echo.Context) error {
	rid := httpkit.RequestID(c)
	projectID := httpkit.ProjectID(c)
	provider := strings.TrimSpace(c.Param("provider"))
	var req struct {
		Enabled      *bool   `json:"enabled"`
		ClientID     *string `json:"client_id"`
		ClientSecret *string `json:"client_secret"`
	}
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	saved, secretChanged, err := h.svc.UpdateProvider(c.Request().Context(), projectID, provider, auth.OAuth2ProviderUpdate{
		Enabled:      req.Enabled,
		ClientID:     req.ClientID,
		ClientSecret: req.ClientSecret,
	})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrOAuth2ProviderUnknown):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusNotFound, "oauth2_provider_unknown", "unknown oauth2 provider", rid))
		case errors.Is(err, auth.ErrOAuth2ProviderDisabled):
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "oauth2_provider_incomplete", "client id and secret are required to enable", rid))
		default:
			return httpkit.WriteError(c, err)
		}
	}
	if h.audit != nil {
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{
			ProjectID: projectID,
			Kind:      "oauth2.provider_updated",
			Detail:    "provider=" + provider + " enabled=" + formatBool(saved.Enabled) + " secret_changed=" + formatBool(secretChanged),
		})
	}
	return c.JSON(http.StatusOK, providerViews([]auth.OAuth2Provider{saved}, false)[0])
}

// GetSettings: GET .../end-users/oauth2/settings（项目管理员）。
func (h *OAuth2Handler) GetSettings(c echo.Context) error {
	settings, err := h.svc.GetSettings(c.Request().Context(), httpkit.ProjectID(c))
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	return c.JSON(http.StatusOK, oauth2SettingsBody(settings))
}

type oauth2SettingsRequest struct {
	ReturnOrigins []string `json:"return_origins"`
	AutoSignup    *bool    `json:"auto_signup"`
}

// PutSettings: PUT .../end-users/oauth2/settings（项目管理员）。
func (h *OAuth2Handler) PutSettings(c echo.Context) error {
	rid := httpkit.RequestID(c)
	var req oauth2SettingsRequest
	if err := c.Bind(&req); err != nil {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "invalid json body"))
	}
	current, err := h.svc.GetSettings(c.Request().Context(), httpkit.ProjectID(c))
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	autoSignup := current.AutoSignup
	if req.AutoSignup != nil {
		autoSignup = *req.AutoSignup
	}
	origins := req.ReturnOrigins
	if origins == nil {
		origins = current.ReturnOrigins
	}
	saved, err := h.svc.UpdateSettings(c.Request().Context(), httpkit.ProjectID(c), origins, autoSignup)
	if err != nil {
		if errors.Is(err, auth.ErrOAuth2SettingsInvalid) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusBadRequest, "oauth2_settings_invalid", "invalid oauth2 settings", rid))
		}
		return httpkit.WriteError(c, err)
	}
	if h.audit != nil {
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{
			ProjectID: httpkit.ProjectID(c),
			Kind:      "oauth2.settings_updated",
			Detail:    "origins=" + formatInt(len(saved.ReturnOrigins)) + " auto_signup=" + formatBool(saved.AutoSignup),
		})
	}
	return c.JSON(http.StatusOK, oauth2SettingsBody(saved))
}

func oauth2SettingsBody(s auth.OAuth2Settings) map[string]any {
	origins := s.ReturnOrigins
	if origins == nil {
		origins = []string{}
	}
	return map[string]any{
		"return_origins": origins,
		"auto_signup":    s.AutoSignup,
	}
}

// ListEndUsers: GET .../end-users（项目管理员），分页并附 OAuth 身份关联。
func (h *OAuth2Handler) ListEndUsers(c echo.Context) error {
	if h.endUsers == nil {
		return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusServiceUnavailable, "end_users_unavailable", "end users are not configured", httpkit.RequestID(c)))
	}
	projectID := httpkit.ProjectID(c)
	page, size := oauth2Page(c, 50, 200)
	users, total, err := h.endUsers.List(c.Request().Context(), projectID, page, size)
	if err != nil {
		return httpkit.WriteError(c, err)
	}
	identities, _ := h.svc.ListIdentities(c.Request().Context(), projectID)
	byUser := make(map[string][]map[string]any, len(identities))
	for _, ident := range identities {
		byUser[ident.EndUserID] = append(byUser[ident.EndUserID], map[string]any{
			"provider":         ident.Provider,
			"provider_user_id": ident.ProviderUserID,
			"created_at":       ident.CreatedAt,
		})
	}
	items := make([]map[string]any, 0, len(users))
	for _, u := range users {
		items = append(items, map[string]any{
			"id":           u.ID,
			"external_id":  u.ExternalID,
			"display_name": u.DisplayName,
			"email":        u.Email,
			"status":       u.Status,
			"created_at":   u.CreatedAt,
			"identities":   append([]map[string]any{}, byUser[u.ID]...),
		})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"items":      items,
		"page":       page,
		"page_size":  size,
		"total":      total,
		"request_id": httpkit.RequestID(c),
	})
}

// DeleteIdentity: DELETE .../end-users/:endUserID/oauth2/identities/:provider（项目管理员）。
func (h *OAuth2Handler) DeleteIdentity(c echo.Context) error {
	rid := httpkit.RequestID(c)
	projectID := httpkit.ProjectID(c)
	endUserID := strings.TrimSpace(c.Param("endUserID"))
	provider := strings.TrimSpace(c.Param("provider"))
	if endUserID == "" || provider == "" {
		return httpkit.WriteError(c, httpkit.BadRequest(c, "end user id and provider required"))
	}
	if err := h.svc.DeleteIdentity(c.Request().Context(), projectID, endUserID, provider); err != nil {
		if errors.Is(err, auth.ErrOAuth2NotFound) {
			return httpkit.WriteError(c, httpkit.NewAPIError(http.StatusNotFound, "oauth2_identity_not_found", "oauth2 identity not found", rid))
		}
		return httpkit.WriteError(c, err)
	}
	if h.audit != nil {
		_ = h.audit.Record(c.Request().Context(), httpkit.AuditEvent{
			ProjectID: projectID,
			Kind:      "oauth2.identity_deleted",
			Detail:    auth.EndUserActor(endUserID) + " provider=" + provider,
		})
	}
	return c.NoContent(http.StatusNoContent)
}

func formatBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func formatInt(v int) string {
	return strconv.Itoa(v)
}

// oauth2Page 解析 page / page_size 查询参数，越界时回退默认值。
func oauth2Page(c echo.Context, def, max int) (int, int) {
	page, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("page")))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("page_size")))
	if err != nil || size < 1 {
		size = def
	}
	if size > max {
		size = max
	}
	return page, size
}
