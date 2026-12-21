// 文件说明：function_triggers.go — internal/systemdb 中 FunctionTrigger、CreateFunctionTrigger 等符号的实现
//
// 用法
//
//	(s *Store) CreateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) ...
//	(s *Store) ListFunctionTriggers(ctx context.Context, projectID string) ...
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/function_triggers.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/sqlval
//	[同包] agents.go, async_flush.go, bootstrap.go, cron_jobs.go 等 22 个
//
// 主要符号
//
//	type FunctionTrigger struct {…}
//	(s *Store) CreateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) ...
//	(s *Store) ListFunctionTriggers(ctx context.Context, projectID string) ...
//	(s *Store) GetFunctionTrigger(ctx context.Context, projectID, id string) ...
//	(s *Store) UpdateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) ...
//	(s *Store) ArchiveFunctionTrigger(ctx context.Context, projectID, id string) error
//	... 另有 1 个顶层符号

package systemdb

import (
	"context"
	"encoding/json"
	"github.com/linkxzhou/SimpleBase/godatabase/sqlval"
	"time"

	"github.com/google/uuid"
)

type FunctionTrigger struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	Kind       string    `json:"kind"`
	Target     string    `json:"target"`
	Events     []string  `json:"events"`
	FuncFile   string    `json:"func_file"`
	FuncExport string    `json:"func_export"`
	Filter     string    `json:"filter,omitempty"`
	Enabled    bool      `json:"enabled"`
	CreatedBy  string    `json:"created_by,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (s *Store) CreateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) (FunctionTrigger, error) {
	out, err := s.createFunctionTrigger(ctx, trigger)
	s.dropTriggers(trigger.ProjectID)
	return out, err
}

func (s *Store) dropTriggers(projectID string) {
	if s != nil {
		s.triggersCache().Delete(projectID)
	}
}

func (s *Store) createFunctionTrigger(ctx context.Context, trigger FunctionTrigger) (FunctionTrigger, error) {
	now := time.Now().UTC()
	if trigger.ID == "" {
		trigger.ID = uuid.NewString()
	}
	trigger.CreatedAt, trigger.UpdatedAt = now, now
	events, _ := json.Marshal(trigger.Events)
	err := s.execNotify(ctx, `INSERT INTO sys_function_triggers(id, project_id, kind, target, events_json, func_file, func_export, filter, enabled, created_by, created_at, updated_at, archived_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`, trigger.ID, trigger.ProjectID, trigger.Kind, trigger.Target, string(events), trigger.FuncFile, trigger.FuncExport, trigger.Filter, sqlval.BoolInt(trigger.Enabled), trigger.CreatedBy, now, now)
	return trigger, err
}

func (s *Store) ListFunctionTriggers(ctx context.Context, projectID string) ([]FunctionTrigger, error) {
	if s == nil {
		return s.listFunctionTriggers(ctx, projectID)
	}
	// 单飞会让并发调用方共享同一次查询：用脱离取消的 ctx，某个调用方断开不得把错误传给其他等待者。
	v, err := s.triggersCache().Do(projectID, func() ([]FunctionTrigger, error) {
		return s.listFunctionTriggers(context.WithoutCancel(ctx), projectID)
	})
	if err != nil || v == nil {
		return v, err
	}
	// 返回副本（含 Events 切片）：调用方改动不得污染缓存。
	out := make([]FunctionTrigger, len(v))
	for i := range v {
		out[i] = v[i]
		out[i].Events = append([]string(nil), v[i].Events...)
	}
	return out, nil
}

func (s *Store) listFunctionTriggers(ctx context.Context, projectID string) ([]FunctionTrigger, error) {
	return queryList(ctx, s, scanFunctionTrigger, `SELECT id, project_id, kind, target, events_json, func_file, func_export, filter, enabled, created_by, created_at, updated_at FROM sys_function_triggers WHERE project_id = ? AND archived_at IS NULL ORDER BY created_at, id`, projectID)
}

func (s *Store) GetFunctionTrigger(ctx context.Context, projectID, id string) (FunctionTrigger, error) {
	return queryOne(ctx, s, scanFunctionTrigger,
		`SELECT id, project_id, kind, target, events_json, func_file, func_export, filter, enabled, created_by, created_at, updated_at FROM sys_function_triggers WHERE project_id = ? AND id = ? AND archived_at IS NULL`, projectID, id)
}

func (s *Store) UpdateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) (FunctionTrigger, error) {
	out, err := s.updateFunctionTrigger(ctx, trigger)
	s.dropTriggers(trigger.ProjectID)
	return out, err
}

func (s *Store) updateFunctionTrigger(ctx context.Context, trigger FunctionTrigger) (FunctionTrigger, error) {
	trigger.UpdatedAt = time.Now().UTC()
	events, _ := json.Marshal(trigger.Events)
	if err := s.execAffectOne(ctx, `UPDATE sys_function_triggers SET kind=?, target=?, events_json=?, func_file=?, func_export=?, filter=?, enabled=?, updated_at=? WHERE project_id=? AND id=? AND archived_at IS NULL`, trigger.Kind, trigger.Target, string(events), trigger.FuncFile, trigger.FuncExport, trigger.Filter, sqlval.BoolInt(trigger.Enabled), trigger.UpdatedAt, trigger.ProjectID, trigger.ID); err != nil {
		return FunctionTrigger{}, err
	}
	return trigger, nil
}

func (s *Store) ArchiveFunctionTrigger(ctx context.Context, projectID, id string) error {
	err := s.archiveFunctionTrigger(ctx, projectID, id)
	s.dropTriggers(projectID)
	return err
}

func (s *Store) archiveFunctionTrigger(ctx context.Context, projectID, id string) error {
	return s.execAffectOne(ctx,
		`UPDATE sys_function_triggers SET archived_at=?, updated_at=?, enabled=0 WHERE project_id=? AND id=? AND archived_at IS NULL`,
		time.Now().UTC(), time.Now().UTC(), projectID, id)
}

func scanFunctionTrigger(row rowScanner) (FunctionTrigger, error) {
	var trigger FunctionTrigger
	var events string
	var enabled int64
	err := row.Scan(&trigger.ID, &trigger.ProjectID, &trigger.Kind, &trigger.Target, &events, &trigger.FuncFile, &trigger.FuncExport, &trigger.Filter, &enabled, &trigger.CreatedBy, &trigger.CreatedAt, &trigger.UpdatedAt)
	if err != nil {
		return FunctionTrigger{}, err
	}
	trigger.Enabled = enabled != 0
	if err := json.Unmarshal([]byte(events), &trigger.Events); err != nil {
		return FunctionTrigger{}, err
	}
	return trigger, nil
}
