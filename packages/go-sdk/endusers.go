// 文件说明：endusers.go — Go SDK 的终端用户 OAuth2、会话派生与 provider 管理封装
package gosdk

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// EndUsersResource exposes project end-user authentication and OAuth2 management.
type EndUsersResource struct{ client *Client }

// EndUsers returns the end-user resource for this project.
func (c *Client) EndUsers() *EndUsersResource { return &EndUsersResource{client: c} }

// EndUserAuthProvider is one enabled public OAuth2 login method.
type EndUserAuthProvider struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// EndUserAuthMethods describes the public authentication methods for a project.
type EndUserAuthMethods struct {
	Password struct {
		Enabled bool `json:"enabled"`
	} `json:"password"`
	OAuth2 struct {
		Enabled   bool                  `json:"enabled"`
		Providers []EndUserAuthProvider `json:"providers"`
	} `json:"oauth2"`
}

// EndUser identifies an end user. Me responses populate ProjectID and Subject;
// OAuth2 exchange responses populate DisplayName and Email.
type EndUser struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id,omitempty"`
	Subject     string `json:"sub,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
}

// EndUserSession is the session issued after a successful OAuth2 exchange.
type EndUserSession struct {
	Token     string  `json:"token"`
	ExpiresIn int64   `json:"expires_in"`
	Provider  string  `json:"provider"`
	IsNew     bool    `json:"is_new"`
	User      EndUser `json:"user"`
}

// OAuthProvider is the secret-free provider configuration returned by the management API.
type OAuthProvider struct {
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	Enabled          bool   `json:"enabled"`
	Configured       bool   `json:"configured"`
	ClientID         string `json:"client_id,omitempty"`
	SecretConfigured bool   `json:"secret_configured"`
}

// OAuthProviderList is the project OAuth2 configuration response.
type OAuthProviderList struct {
	Providers     []OAuthProvider `json:"providers"`
	CallbackURL   string          `json:"callback_url"`
	ReturnOrigins []string        `json:"return_origins"`
	AutoSignup    bool            `json:"auto_signup"`
}

// OAuthProviderUpdate changes non-secret provider fields. Provider secrets are
// intentionally configured through the server-side console, never stored in SDK options.
type OAuthProviderUpdate struct {
	Enabled  *bool   `json:"enabled,omitempty"`
	ClientID *string `json:"client_id,omitempty"`
}

// AuthMethods lists password and configured OAuth2 login methods.
func (r *EndUsersResource) AuthMethods(ctx context.Context) (*EndUserAuthMethods, error) {
	return requestResource[EndUserAuthMethods](r.client, ctx, http.MethodGet, r.client.projectPath("/end-users/auth-methods"), nil, nil)
}

// ExchangeOAuth2 exchanges a one-time login code and its state for an end-user session.
func (r *EndUsersResource) ExchangeOAuth2(ctx context.Context, loginCode, state string) (*EndUserSession, error) {
	if strings.TrimSpace(loginCode) == "" || strings.TrimSpace(state) == "" {
		return nil, errors.New("gosdk: login code and state are required")
	}
	return requestResource[EndUserSession](r.client, ctx, http.MethodPost, r.client.projectPath("/end-users/oauth2/exchange"), nil, map[string]string{
		"login_code": loginCode,
		"state":      state,
	})
}

// Me reads the current end-user identity using the supplied end-user token.
func (r *EndUsersResource) Me(ctx context.Context, endUserToken string) (*EndUser, error) {
	client, err := r.client.WithEndUserToken(endUserToken)
	if err != nil {
		return nil, err
	}
	return requestResource[EndUser](client, ctx, http.MethodGet, client.projectPath("/end-users/me"), nil, nil)
}

// ListOAuthProviders reads provider configuration without exposing client secrets.
func (r *EndUsersResource) ListOAuthProviders(ctx context.Context) (*OAuthProviderList, error) {
	return requestResource[OAuthProviderList](r.client, ctx, http.MethodGet, r.client.projectPath("/end-users/oauth2/providers"), nil, nil)
}

// UpdateOAuthProvider updates non-secret fields with project administrator credentials.
func (r *EndUsersResource) UpdateOAuthProvider(ctx context.Context, provider string, in OAuthProviderUpdate) (*OAuthProvider, error) {
	if strings.TrimSpace(provider) == "" {
		return nil, errors.New("gosdk: OAuth2 provider is required")
	}
	return requestResource[OAuthProvider](r.client, ctx, http.MethodPut, r.client.projectPath("/end-users/oauth2/providers/"+url.PathEscape(provider)), nil, in)
}

// WithEndUserToken derives a client that uses an end-user session for collection documents.
func (c *Client) WithEndUserToken(token string) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("gosdk: end-user token is required")
	}
	copy := *c
	copy.apiKey = token
	return &copy, nil
}
