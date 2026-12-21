// 文件说明：enduser_repo.go — sys_end_users 的 SQL 仓储（production-readiness-plan §8.2.6）
package systemdb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// SQLEndUserRepository 是 auth.EndUserRepository 的系统库实现。
type SQLEndUserRepository struct {
	db     *sql.DB
	notify func(ctx context.Context)
}

// NewSQLEndUserRepository 构造仓储；notify 为写后同步通知（可 nil）。
func NewSQLEndUserRepository(db *sql.DB, notify func(ctx context.Context)) *SQLEndUserRepository {
	return &SQLEndUserRepository{db: db, notify: notify}
}

func scanEndUser(row rowScanner) (auth.EndUser, error) {
	var u auth.EndUser
	err := row.Scan(&u.ID, &u.ProjectID, &u.ExternalID, &u.PasswordHash, &u.DisplayName, &u.Email, &u.Status, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

func (r *SQLEndUserRepository) Create(ctx context.Context, u auth.EndUser) error {
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO sys_end_users (id, project_id, external_id, password_hash, display_name, email, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.ProjectID, u.ExternalID, u.PasswordHash, u.DisplayName, u.Email, u.Status, u.CreatedAt, u.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrEndUserExists
		}
		return err
	}
	if r.notify != nil {
		r.notify(ctx)
	}
	return nil
}

func (r *SQLEndUserRepository) GetByExternalID(ctx context.Context, projectID, externalID string) (auth.EndUser, error) {
	u, err := queryOneDB(ctx, r.db, scanEndUser,
		`SELECT id, project_id, external_id, password_hash, display_name, email, status, created_at, updated_at
		 FROM sys_end_users WHERE project_id = ? AND external_id = ?`, projectID, externalID)
	return mapNoRows(u, err, auth.EndUser{}, auth.ErrEndUserNotFound)
}

func (r *SQLEndUserRepository) GetByID(ctx context.Context, id string) (auth.EndUser, error) {
	u, err := queryOneDB(ctx, r.db, scanEndUser,
		`SELECT id, project_id, external_id, password_hash, display_name, email, status, created_at, updated_at
		 FROM sys_end_users WHERE id = ?`, id)
	return mapNoRows(u, err, auth.EndUser{}, auth.ErrEndUserNotFound)
}

// List 分页列出项目终端用户（按创建时间倒序），返回列表与总数。
func (r *SQLEndUserRepository) List(ctx context.Context, projectID string, page, size int) ([]auth.EndUser, int64, error) {
	total, err := queryScalarDB[int64](ctx, r.db,
		`SELECT COUNT(*) FROM sys_end_users WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * size
	users, err := queryListDB(ctx, r.db, scanEndUser,
		`SELECT id, project_id, external_id, password_hash, display_name, email, status, created_at, updated_at
		 FROM sys_end_users WHERE project_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		projectID, size, offset)
	if err != nil {
		return nil, 0, err
	}
	if len(users) == 0 {
		users = nil
	}
	return users, total, nil
}

func (r *SQLEndUserRepository) UpdatePassword(ctx context.Context, id string, hash string, updatedAt time.Time) error {
	if err := execAffectOneDB(ctx, r.db,
		`UPDATE sys_end_users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, updatedAt, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrEndUserNotFound
		}
		return err
	}
	if r.notify != nil {
		r.notify(ctx)
	}
	return nil
}

func (r *SQLEndUserRepository) Count(ctx context.Context, projectID string) (int64, error) {
	return queryScalarDB[int64](ctx, r.db, `SELECT COUNT(*) FROM sys_end_users WHERE project_id = ?`, projectID)
}
