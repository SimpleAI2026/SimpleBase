// 文件说明：datasource_repo.go — 外部 SQL 数据源目录与独立凭据的系统库 SQL 仓储
//
// 用法
//
//	repo := systemdb.NewSQLDataSourceRepository(store.DB(), store.NotifyWrite)
//	svc := datasource.NewService(repo, nil)
//
// 调用架构
//
//	[上游] internal/app（装配）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/datasource_repo.go
//	         │ 依赖
//	         ▼
//	[下游] internal/datasource（领域模型与哨兵错误）
//
// 主要符号
//
//	type SQLDataSourceRepository struct{…}
//	NewSQLDataSourceRepository / List / Get / Upsert / Delete / ResolveCredential
package systemdb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/datasource"
)

// SQLDataSourceRepository 是 datasource.Repository 的系统库实现。
type SQLDataSourceRepository struct {
	db     *sql.DB
	notify func(ctx context.Context)
}

// NewSQLDataSourceRepository 构造仓储；notify 为写后同步通知（可 nil）。
func NewSQLDataSourceRepository(db *sql.DB, notify func(ctx context.Context)) *SQLDataSourceRepository {
	return &SQLDataSourceRepository{db: db, notify: notify}
}

const dataSourceColumns = `id, project_id, kind, host, port, database_name, username, credential_ref, read_only, status, created_at, updated_at`

func scanDataSource(scanner interface{ Scan(dest ...any) error }) (datasource.DataSource, error) {
	var ds datasource.DataSource
	var readOnly int64
	err := scanner.Scan(&ds.ID, &ds.ProjectID, &ds.Kind, &ds.Host, &ds.Port, &ds.Database, &ds.Username, &ds.CredentialRef, &readOnly, &ds.Status, &ds.CreatedAt, &ds.UpdatedAt)
	if err != nil {
		return datasource.DataSource{}, err
	}
	ds.ReadOnly = readOnly != 0
	return ds, nil
}

// List 列出项目的外部数据源，并在服务端解析拨号凭据。
func (r *SQLDataSourceRepository) List(ctx context.Context, projectID string) ([]datasource.DataSource, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+dataSourceColumns+` FROM sys_project_data_sources WHERE project_id = ? ORDER BY created_at`, projectID)
	if err != nil {
		return nil, err
	}
	var out []datasource.DataSource
	for rows.Next() {
		ds, err := scanDataSource(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, ds)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		secret, err := r.ResolveCredential(ctx, projectID, out[i].CredentialRef)
		if err != nil {
			return nil, err
		}
		out[i].Password = secret
	}
	return out, nil
}

// Get 按 id 读取外部数据源并解析拨号凭据。
func (r *SQLDataSourceRepository) Get(ctx context.Context, projectID, id string) (datasource.DataSource, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+dataSourceColumns+` FROM sys_project_data_sources WHERE project_id = ? AND id = ?`, projectID, id)
	ds, err := scanDataSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return datasource.DataSource{}, datasource.ErrNotFound
	}
	if err != nil {
		return datasource.DataSource{}, err
	}
	secret, err := r.ResolveCredential(ctx, projectID, ds.CredentialRef)
	if err != nil {
		return datasource.DataSource{}, err
	}
	ds.Password = secret
	return ds, nil
}

// Upsert 在一个事务中写入目录项与一次性提供的凭据。
func (r *SQLDataSourceRepository) Upsert(ctx context.Context, ds datasource.DataSource) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	readOnly := int64(0)
	if ds.ReadOnly {
		readOnly = 1
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_project_data_sources WHERE project_id = ? AND id = ?`, ds.ProjectID, ds.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_project_data_sources (`+dataSourceColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ds.ID, ds.ProjectID, ds.Kind, ds.Host, ds.Port, ds.Database, ds.Username, ds.CredentialRef, readOnly, ds.Status, ds.CreatedAt, ds.UpdatedAt); err != nil {
		return err
	}
	if ds.Password != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sys_project_data_source_credentials WHERE project_id = ? AND credential_ref = ?`, ds.ProjectID, ds.CredentialRef); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sys_project_data_source_credentials (project_id, credential_ref, secret, updated_at) VALUES (?, ?, ?, ?)`,
			ds.ProjectID, ds.CredentialRef, ds.Password, time.Now().UTC()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if r.notify != nil {
		r.notify(ctx)
	}
	return nil
}

// Delete 移除目录项与该项目下对应的凭据。
func (r *SQLDataSourceRepository) Delete(ctx context.Context, projectID, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ref string
	err = tx.QueryRowContext(ctx, `SELECT credential_ref FROM sys_project_data_sources WHERE project_id = ? AND id = ?`, projectID, id).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return datasource.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_project_data_sources WHERE project_id = ? AND id = ?`, projectID, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_project_data_source_credentials WHERE project_id = ? AND credential_ref = ?`, projectID, ref); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if r.notify != nil {
		r.notify(ctx)
	}
	return nil
}

// ResolveCredential 从独立凭据表解析 secret；缺少记录时 fail closed。
func (r *SQLDataSourceRepository) ResolveCredential(ctx context.Context, projectID, ref string) (string, error) {
	if ref == "" {
		return "", datasource.ErrMissingSecret
	}
	var secret string
	err := r.db.QueryRowContext(ctx,
		`SELECT secret FROM sys_project_data_source_credentials WHERE project_id = ? AND credential_ref = ?`, projectID, ref).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", datasource.ErrMissingSecret
	}
	if err != nil {
		return "", err
	}
	if secret == "" {
		return "", datasource.ErrMissingSecret
	}
	return secret, nil
}
