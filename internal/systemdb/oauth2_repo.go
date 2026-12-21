// 文件说明：oauth2_repo.go — OAuth2 配置 / 身份 / 授权流程的系统库 SQL 仓储
// （add-project-oauth2-provider）
//
// 用法
//
//	repo := systemdb.NewSQLOAuth2Repository(store.DB(), store.NotifyWrite)
//	svc := auth.NewOAuth2Service(repo, endUsers, nil)
//
// 调用架构
//
//	[上游] internal/app（装配）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/oauth2_repo.go
//	         │ 依赖
//	         ▼
//	[下游] internal/auth（领域模型与哨兵错误）
//
// 主要符号
//
//	type SQLOAuth2Repository struct{…}
//	NewSQLOAuth2Repository / GetProvider / PutProvider / GetSettings / ...
package systemdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// SQLOAuth2Repository 是 auth.OAuth2Repository 的系统库实现。
type SQLOAuth2Repository struct {
	db     *sql.DB
	notify func(ctx context.Context)
}

// NewSQLOAuth2Repository 构造仓储；notify 为写后同步通知（可 nil）。
func NewSQLOAuth2Repository(db *sql.DB, notify func(ctx context.Context)) *SQLOAuth2Repository {
	return &SQLOAuth2Repository{db: db, notify: notify}
}

func (r *SQLOAuth2Repository) written(ctx context.Context) {
	if r.notify != nil {
		r.notify(ctx)
	}
}

func scanOAuth2Provider(row rowScanner) (auth.OAuth2Provider, error) {
	var p auth.OAuth2Provider
	var enabled int64
	if err := row.Scan(&p.ProjectID, &p.Provider, &enabled, &p.ClientID, &p.ClientSecret, &p.UpdatedAt); err != nil {
		return auth.OAuth2Provider{}, err
	}
	p.Enabled = enabled != 0
	return p, nil
}

func scanOAuth2Settings(row rowScanner) (auth.OAuth2Settings, error) {
	var s auth.OAuth2Settings
	var originsJSON string
	var autoSignup int64
	if err := row.Scan(&s.ProjectID, &originsJSON, &autoSignup, &s.UpdatedAt); err != nil {
		return auth.OAuth2Settings{}, err
	}
	s.AutoSignup = autoSignup != 0
	_ = json.Unmarshal([]byte(originsJSON), &s.ReturnOrigins)
	return s, nil
}

func scanOAuth2Identity(row rowScanner) (auth.OAuth2Identity, error) {
	var ident auth.OAuth2Identity
	err := row.Scan(&ident.ID, &ident.ProjectID, &ident.EndUserID, &ident.Provider, &ident.ProviderUserID, &ident.Email, &ident.CreatedAt)
	return ident, err
}

func scanOAuth2Flow(row rowScanner) (auth.OAuth2Flow, error) {
	var f auth.OAuth2Flow
	err := row.Scan(&f.State, &f.ProjectID, &f.Provider, &f.CodeVerifier, &f.ReturnURL, &f.RedirectURI, &f.AuthCode, &f.LoginCodeHash, &f.Status, &f.ExpiresAt)
	return f, err
}

// GetProvider 读取 provider 配置；无记录返回 auth.ErrOAuth2NotFound。
func (r *SQLOAuth2Repository) GetProvider(ctx context.Context, projectID, provider string) (auth.OAuth2Provider, error) {
	p, err := queryOneDB(ctx, r.db, scanOAuth2Provider,
		`SELECT project_id, provider, enabled, client_id, client_secret, updated_at
		 FROM sys_project_oauth_providers WHERE project_id = ? AND provider = ?`, projectID, provider)
	return mapNoRows(p, err, auth.OAuth2Provider{ProjectID: projectID, Provider: provider}, auth.ErrOAuth2NotFound)
}

// ListProviders 列出项目全部 provider 配置；无记录返回空切片。
func (r *SQLOAuth2Repository) ListProviders(ctx context.Context, projectID string) ([]auth.OAuth2Provider, error) {
	out, err := queryListDB(ctx, r.db, scanOAuth2Provider,
		`SELECT project_id, provider, enabled, client_id, client_secret, updated_at
		 FROM sys_project_oauth_providers WHERE project_id = ? ORDER BY provider`, projectID)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return out, nil
}

// PutProvider 以 (project_id, provider) 为键 upsert provider 配置。
func (r *SQLOAuth2Repository) PutProvider(ctx context.Context, p auth.OAuth2Provider) error {
	enabled := int64(0)
	if p.Enabled {
		enabled = 1
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sys_project_oauth_providers WHERE project_id = ? AND provider = ?`, p.ProjectID, p.Provider); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO sys_project_oauth_providers (project_id, provider, enabled, client_id, client_secret, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		p.ProjectID, p.Provider, enabled, p.ClientID, p.ClientSecret, p.UpdatedAt); err != nil {
		return err
	}
	r.written(ctx)
	return nil
}

// GetSettings 读取项目 OAuth2 设置；无记录返回 auth.ErrOAuth2NotFound。
func (r *SQLOAuth2Repository) GetSettings(ctx context.Context, projectID string) (auth.OAuth2Settings, error) {
	s, err := queryOneDB(ctx, r.db, scanOAuth2Settings,
		`SELECT project_id, return_origins_json, auto_signup, updated_at
		 FROM sys_project_oauth_settings WHERE project_id = ?`, projectID)
	return mapNoRows(s, err, auth.OAuth2Settings{}, auth.ErrOAuth2NotFound)
}

// PutSettings 保存项目 OAuth2 设置（先删后插）。
func (r *SQLOAuth2Repository) PutSettings(ctx context.Context, s auth.OAuth2Settings) error {
	if s.ReturnOrigins == nil {
		s.ReturnOrigins = []string{}
	}
	encoded, err := json.Marshal(s.ReturnOrigins)
	if err != nil {
		return err
	}
	autoSignup := int64(0)
	if s.AutoSignup {
		autoSignup = 1
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sys_project_oauth_settings WHERE project_id = ?`, s.ProjectID); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO sys_project_oauth_settings (project_id, return_origins_json, auto_signup, updated_at)
		 VALUES (?, ?, ?, ?)`, s.ProjectID, string(encoded), autoSignup, s.UpdatedAt); err != nil {
		return err
	}
	r.written(ctx)
	return nil
}

// GetIdentity 按 (project_id, provider, provider_user_id) 读取身份关联。
func (r *SQLOAuth2Repository) GetIdentity(ctx context.Context, projectID, provider, providerUserID string) (auth.OAuth2Identity, error) {
	ident, err := queryOneDB(ctx, r.db, scanOAuth2Identity,
		`SELECT id, project_id, end_user_id, provider, provider_user_id, email, created_at
		 FROM sys_end_user_oauth_identities
		 WHERE project_id = ? AND provider = ? AND provider_user_id = ?`, projectID, provider, providerUserID)
	return mapNoRows(ident, err, auth.OAuth2Identity{}, auth.ErrOAuth2NotFound)
}

// CreateIdentity 写入身份关联。
func (r *SQLOAuth2Repository) CreateIdentity(ctx context.Context, ident auth.OAuth2Identity) error {
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO sys_end_user_oauth_identities (id, project_id, end_user_id, provider, provider_user_id, email, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ident.ID, ident.ProjectID, ident.EndUserID, ident.Provider, ident.ProviderUserID, ident.Email, ident.CreatedAt); err != nil {
		return err
	}
	r.written(ctx)
	return nil
}

// ListIdentities 列出项目全部身份关联（按 end_user_id 排序）。
func (r *SQLOAuth2Repository) ListIdentities(ctx context.Context, projectID string) ([]auth.OAuth2Identity, error) {
	out, err := queryListDB(ctx, r.db, scanOAuth2Identity,
		`SELECT id, project_id, end_user_id, provider, provider_user_id, email, created_at
		 FROM sys_end_user_oauth_identities WHERE project_id = ? ORDER BY end_user_id, provider`, projectID)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return out, nil
}

// DeleteIdentity 解除某个终端用户的指定 provider 关联。
func (r *SQLOAuth2Repository) DeleteIdentity(ctx context.Context, projectID, endUserID, provider string) error {
	if err := execAffectOneDB(ctx, r.db,
		`DELETE FROM sys_end_user_oauth_identities WHERE project_id = ? AND end_user_id = ? AND provider = ?`,
		projectID, endUserID, provider); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrOAuth2NotFound
		}
		return err
	}
	r.written(ctx)
	return nil
}

// CreateFlow 写入授权流程；state 冲突时返回错误（不重试，调用方重新发起）。
func (r *SQLOAuth2Repository) CreateFlow(ctx context.Context, f auth.OAuth2Flow) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO sys_end_user_oauth_flows (state, project_id, provider, code_verifier, return_url, redirect_uri, auth_code, login_code_hash, status, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.State, f.ProjectID, f.Provider, f.CodeVerifier, f.ReturnURL, f.RedirectURI, f.AuthCode, f.LoginCodeHash, f.Status, f.ExpiresAt, time.Now().UTC())
	return err
}

// GetFlow 按 state 读取授权流程。
func (r *SQLOAuth2Repository) GetFlow(ctx context.Context, state string) (auth.OAuth2Flow, error) {
	f, err := queryOneDB(ctx, r.db, scanOAuth2Flow,
		`SELECT state, project_id, provider, code_verifier, return_url, redirect_uri, auth_code, login_code_hash, status, expires_at
		 FROM sys_end_user_oauth_flows WHERE state = ?`, state)
	return mapNoRows(f, err, auth.OAuth2Flow{}, auth.ErrOAuth2NotFound)
}

// UpdateFlow 回写授权流程（授权 code、login_code 哈希与状态）。
func (r *SQLOAuth2Repository) UpdateFlow(ctx context.Context, f auth.OAuth2Flow) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE sys_end_user_oauth_flows SET auth_code = ?, login_code_hash = ?, status = ? WHERE state = ?`,
		f.AuthCode, f.LoginCodeHash, f.Status, f.State)
	return err
}

// CountPendingFlows 统计项目未过期且 pending 的流程数。
func (r *SQLOAuth2Repository) CountPendingFlows(ctx context.Context, projectID string, now time.Time) (int64, error) {
	return queryScalarDB[int64](ctx, r.db,
		`SELECT COUNT(*) FROM sys_end_user_oauth_flows WHERE project_id = ? AND status = ? AND expires_at > ?`,
		projectID, auth.OAuth2FlowPending, now)
}

// DeleteExpiredFlows 删除已过期流程。
func (r *SQLOAuth2Repository) DeleteExpiredFlows(ctx context.Context, before time.Time) (int64, error) {
	return execRowsDB(ctx, r.db, `DELETE FROM sys_end_user_oauth_flows WHERE expires_at <= ?`, before)
}
