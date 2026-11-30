// 文件说明：sandbox_store.go — internal/app 的内部实现（sandboxStoreAdapter、toSandbox 等）
//
// 用法
//
//	type sandboxStoreAdapter（包内使用）
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api/perfbench
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/app/sandbox_store.go
//	         │ 依赖
//	         ▼
//	[下游] internal/sandbox, internal/systemdb
//	[同包] app.go, catalog_engine.go, cron_runner.go, identity.go, project_purger.go 等 6 个
//
// 主要符号
//
//	type sandboxStoreAdapter struct {…}
//	toSandbox(r systemdb.SandboxRow) sandbox.Sandbox
//	toSandboxRow(r sandbox.Sandbox) systemdb.SandboxRow
//	(a sandboxStoreAdapter) CreateSandbox(ctx context.Context, r sandbox.Sandbox) ...
//	(a sandboxStoreAdapter) GetSandbox(ctx context.Context, p, id string) ...
//	(a sandboxStoreAdapter) GetSandboxByID(ctx context.Context, id string) ...
//	... 另有 13 个顶层符号

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/internal/ratelimit"
	"github.com/linkxzhou/SimpleBase/internal/sandbox"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

// sandboxStoreAdapter 在 app 装配层隔离 sandbox.Manager 与系统库具体实现。
type sandboxStoreAdapter struct{ s *systemdb.Store }

const sandboxReadOnlyMountsMetadata = "simplebase.readonly_mounts"

func toSandbox(r systemdb.SandboxRow) sandbox.Sandbox {
	metadata := decodeMetadata(r.Metadata)
	var mounts []vm.Mount
	if raw := metadata[sandboxReadOnlyMountsMetadata]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &mounts)
		delete(metadata, sandboxReadOnlyMountsMetadata)
	}
	out := sandbox.Sandbox{ID: r.ID, ProjectID: r.ProjectID, Name: r.Name, CloudName: r.CloudName, Source: r.Source,
		ThreadID: r.ThreadID, Image: r.Image, CPUs: r.CPUs, MemoryMiB: r.MemoryMiB, Network: r.Network,
		IdleTimeoutS: r.IdleTimeoutS, MaxDurationS: r.MaxDurationS, Status: r.Status, LastError: r.LastError,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Metadata: metadata, ReadOnlyMounts: mounts}
	if !r.StartedAt.IsZero() {
		t := r.StartedAt
		out.StartedAt = &t
	}
	if !r.LastActiveAt.IsZero() {
		t := r.LastActiveAt
		out.LastActiveAt = &t
	}
	if !r.ExpiresAt.IsZero() {
		t := r.ExpiresAt
		out.ExpiresAt = &t
	}
	if !r.DeletedAt.IsZero() {
		t := r.DeletedAt
		out.DeletedAt = &t
	}
	return out
}
func toSandboxRow(r sandbox.Sandbox) systemdb.SandboxRow {
	metadata := make(map[string]string, len(r.Metadata)+1)
	for k, v := range r.Metadata {
		metadata[k] = v
	}
	if len(r.ReadOnlyMounts) > 0 {
		if raw, err := json.Marshal(r.ReadOnlyMounts); err == nil {
			metadata[sandboxReadOnlyMountsMetadata] = string(raw)
		}
	}
	out := systemdb.SandboxRow{ID: r.ID, ProjectID: r.ProjectID, Name: r.Name, CloudName: r.CloudName, Source: r.Source,
		ThreadID: r.ThreadID, Image: r.Image, CPUs: r.CPUs, MemoryMiB: r.MemoryMiB, Network: r.Network,
		IdleTimeoutS: r.IdleTimeoutS, MaxDurationS: r.MaxDurationS, Status: r.Status, LastError: r.LastError,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Metadata: encodeMetadata(metadata)}
	if r.StartedAt != nil {
		out.StartedAt = *r.StartedAt
	}
	if r.LastActiveAt != nil {
		out.LastActiveAt = *r.LastActiveAt
	}
	if r.ExpiresAt != nil {
		out.ExpiresAt = *r.ExpiresAt
	}
	if r.DeletedAt != nil {
		out.DeletedAt = *r.DeletedAt
	}
	return out
}
func mapSandboxes(rows []systemdb.SandboxRow, err error) ([]sandbox.Sandbox, error) {
	if err != nil {
		return nil, err
	}
	out := make([]sandbox.Sandbox, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSandbox(row))
	}
	return out, nil
}

func (a sandboxStoreAdapter) CreateSandbox(ctx context.Context, r sandbox.Sandbox) (sandbox.Sandbox, error) {
	row, err := a.s.CreateSandbox(ctx, toSandboxRow(r))
	return toSandbox(row), err
}
func (a sandboxStoreAdapter) GetSandbox(ctx context.Context, p, id string) (sandbox.Sandbox, error) {
	r, err := a.s.GetSandbox(ctx, p, id)
	return toSandbox(r), err
}
func (a sandboxStoreAdapter) GetSandboxByID(ctx context.Context, id string) (sandbox.Sandbox, error) {
	r, err := a.s.GetSandboxByID(ctx, id)
	return toSandbox(r), err
}
func (a sandboxStoreAdapter) GetSandboxByName(ctx context.Context, p, name string) (sandbox.Sandbox, error) {
	r, err := a.s.GetSandboxByName(ctx, p, name)
	return toSandbox(r), err
}
func (a sandboxStoreAdapter) GetSandboxByThread(ctx context.Context, p, thread string) (sandbox.Sandbox, error) {
	r, err := a.s.GetSandboxByThread(ctx, p, thread)
	return toSandbox(r), err
}
func (a sandboxStoreAdapter) ListSandboxes(ctx context.Context, p, status, source, cursor string, limit int) ([]sandbox.Sandbox, string, error) {
	rows, next, err := a.s.ListSandboxes(ctx, p, status, source, cursor, limit)
	if errors.Is(err, systemdb.ErrSandboxCursor) {
		return nil, "", fmt.Errorf("%w: cursor", sandbox.ErrInvalidSpec)
	}
	out, err := mapSandboxes(rows, err)
	if err != nil {
		return nil, "", err
	}
	return out, next, nil
}
func (a sandboxStoreAdapter) CountSandboxes(ctx context.Context, p string) (int, error) {
	return a.s.CountSandboxes(ctx, p)
}
func (a sandboxStoreAdapter) UpdateSandbox(ctx context.Context, r sandbox.Sandbox) error {
	return a.s.UpdateSandbox(ctx, toSandboxRow(r))
}
func (a sandboxStoreAdapter) SoftDeleteSandbox(ctx context.Context, p, id, msg string) error {
	return a.s.SoftDeleteSandbox(ctx, p, id, msg)
}
func (a sandboxStoreAdapter) ListExpiredSandboxes(ctx context.Context, now time.Time, limit int) ([]sandbox.Sandbox, error) {
	rows, err := a.s.ListExpiredSandboxes(ctx, now, limit)
	return mapSandboxes(rows, err)
}
func (a sandboxStoreAdapter) ListIdleRunningSandboxes(ctx context.Context, before time.Time, limit int) ([]sandbox.Sandbox, error) {
	rows, err := a.s.ListIdleRunningSandboxes(ctx, before, limit)
	return mapSandboxes(rows, err)
}
func (a sandboxStoreAdapter) ListStaleRunSandboxes(ctx context.Context, before time.Time, limit int) ([]sandbox.Sandbox, error) {
	rows, err := a.s.ListStaleRunSandboxes(ctx, before, limit)
	return mapSandboxes(rows, err)
}
func (a sandboxStoreAdapter) ListFailedSandboxRemovals(ctx context.Context, limit int) ([]sandbox.Sandbox, error) {
	rows, err := a.s.ListFailedSandboxRemovals(ctx, limit)
	return mapSandboxes(rows, err)
}
func (a sandboxStoreAdapter) PurgeDeletedSandboxes(ctx context.Context, before time.Time) (int64, error) {
	return a.s.PurgeDeletedSandboxes(ctx, before)
}

var _ sandbox.Store = sandboxStoreAdapter{}

// decodeMetadata 把库里的 JSON 对象还原成 map；损坏的值按空处理，不让一行坏数据拖垮列表。
func decodeMetadata(raw string) map[string]string {
	if raw == "" || raw == "{}" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m) == 0 {
		return nil
	}
	return m
}

func encodeMetadata(m map[string]string) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// rateLimitRuleLoader 把 systemdb.Store 适配为 ratelimit.RuleLoader（app 私有，避免 ratelimit 引用 systemdb）。
type rateLimitRuleLoader struct {
	store *systemdb.Store
}

func (l rateLimitRuleLoader) ListRateLimitRules(ctx context.Context) ([]ratelimit.Rule, error) {
	rows, err := l.store.ListRateLimitRules(ctx)
	if err != nil {
		return nil, err
	}
	rules := make([]ratelimit.Rule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, ratelimit.Rule{
			APIKey:    ratelimit.APIKey{ProjectID: row.ProjectID, Method: row.Method, Path: row.Path},
			Limit:     ratelimit.Limit{PerSecond: row.PerSecond, PerMinute: row.PerMinute},
			UpdatedAt: row.UpdatedAt,
		})
	}
	return rules, nil
}
