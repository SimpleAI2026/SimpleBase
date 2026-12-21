// 文件说明：settings.go — internal/systemdb 中 SettingKV、GetGlobalSetting 等符号的实现
//
// 用法
//
//	(s *Store) GetGlobalSetting(ctx context.Context, key string) (SettingKV, error)  // GetGlobalSetting 读取实例级设置
//	(s *Store) ListGlobalSettings(ctx context.Context) ([]SettingKV, error)  // ListGlobalSettings 列出全部实例级设置
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/settings.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] agents.go, async_flush.go, bootstrap.go, cron_jobs.go 等 22 个
//
// 主要符号
//
//	type SettingKV struct {…}
//	(s *Store) GetGlobalSetting(ctx context.Context, key string) (SettingKV, error)
//	(s *Store) ListGlobalSettings(ctx context.Context) ([]SettingKV, error)
//	(s *Store) PutGlobalSetting(ctx context.Context, key, valueJSON string) error
//	(s *Store) ListProjectSettings(ctx context.Context, projectID string) ([]SettingKV ...
//	(s *Store) PutProjectSetting(ctx context.Context, projectID, key, valueJSON string) ...

package systemdb

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SettingKV 是设置表的一行。
type SettingKV struct {
	Key       string    `json:"key"`
	ValueJSON string    `json:"value_json"`
	UpdatedAt time.Time `json:"updated_at"`
}

func scanSetting(row rowScanner) (SettingKV, error) {
	var setting SettingKV
	err := row.Scan(&setting.Key, &setting.ValueJSON, &setting.UpdatedAt)
	return setting, err
}

// GetGlobalSetting 读取实例级设置。
func (s *Store) GetGlobalSetting(ctx context.Context, key string) (SettingKV, error) {
	row, err := queryOne(ctx, s, scanSetting, `SELECT key, value_json, updated_at FROM sys_settings_global WHERE key = ?`, key)
	return mapNoRows(row, err, SettingKV{Key: key}, nil)
}

// ListGlobalSettings 列出全部实例级设置。
func (s *Store) ListGlobalSettings(ctx context.Context) ([]SettingKV, error) {
	return queryList(ctx, s, scanSetting, `SELECT key, value_json, updated_at FROM sys_settings_global ORDER BY key`)
}

// PutGlobalSetting 写入实例级设置。
func (s *Store) PutGlobalSetting(ctx context.Context, key, valueJSON string) error {
	now := time.Now().UTC()
	_, err := queryScalar[string](ctx, s, `SELECT key FROM sys_settings_global WHERE key = ?`, key)
	if err == nil {
		return s.execNotify(ctx, `UPDATE sys_settings_global SET value_json=?, updated_at=? WHERE key=?`, valueJSON, now, key)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return s.execNotify(ctx, `INSERT INTO sys_settings_global(key, value_json, updated_at) VALUES(?, ?, ?)`, key, valueJSON, now)
}

// GetProjectSetting 读取单个项目级设置；不存在时返回 Key 已填、ValueJSON 为空的行（与 GetGlobalSetting 同口径）。
func (s *Store) GetProjectSetting(ctx context.Context, projectID, key string) (SettingKV, error) {
	if s == nil {
		return s.getProjectSetting(ctx, projectID, key)
	}
	// 单飞会让并发调用方共享同一次查询：用脱离取消的 ctx，某个调用方断开不得把错误传给其他等待者。
	return s.settingsCache().Do(projectID+"\x00"+key, func() (SettingKV, error) {
		return s.getProjectSetting(context.WithoutCancel(ctx), projectID, key)
	})
}

func (s *Store) getProjectSetting(ctx context.Context, projectID, key string) (SettingKV, error) {
	row, err := queryOne(ctx, s, scanSetting,
		`SELECT key, value_json, updated_at FROM sys_settings_project WHERE project_id = ? AND key = ?`, projectID, key)
	return mapNoRows(row, err, SettingKV{Key: key}, nil)
}

// ListProjectSettings 列出项目级设置。
func (s *Store) ListProjectSettings(ctx context.Context, projectID string) ([]SettingKV, error) {
	return queryList(ctx, s, scanSetting,
		`SELECT key, value_json, updated_at FROM sys_settings_project WHERE project_id = ? ORDER BY key`, projectID)
}

// PutProjectSetting 写入项目级设置。
func (s *Store) PutProjectSetting(ctx context.Context, projectID, key, valueJSON string) error {
	err := s.putProjectSetting(ctx, projectID, key, valueJSON)
	if err == nil && s != nil {
		s.settingsCache().Delete(projectID + "\x00" + key)
	}
	return err
}

func (s *Store) putProjectSetting(ctx context.Context, projectID, key, valueJSON string) error {
	now := time.Now().UTC()
	_, err := queryScalar[string](ctx, s,
		`SELECT key FROM sys_settings_project WHERE project_id = ? AND key = ?`, projectID, key)
	if err == nil {
		return s.execNotify(ctx,
			`UPDATE sys_settings_project SET value_json=?, updated_at=? WHERE project_id=? AND key=?`,
			valueJSON, now, projectID, key)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return s.execNotify(ctx,
		`INSERT INTO sys_settings_project(project_id, key, value_json, updated_at) VALUES(?, ?, ?, ?)`,
		projectID, key, valueJSON, now)
}
