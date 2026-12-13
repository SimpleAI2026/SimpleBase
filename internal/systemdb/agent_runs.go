// 文件说明：agent_runs.go — 云助手运行记录（AgentRun）的持久化
//
// 用法
//
//	AgentRun、CreateAgentRun、GetAgentRun（包内使用，由同包 handler / 路由装配调用）
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/agent_runs.go
//	         │ 依赖
//	         ▼
//	[下游] godatabase/ducklake, godatabase/limit, internal/utils/strutil
//	[同包] async_flush.go, bootstrap.go, cron_jobs.go, function_triggers.go 等 22 个
//
// 主要符号
//
//	type AgentRun struct {…}
//	func (s *Store) CreateAgentRun(ctx context.Context, r AgentRun) (AgentRun, error)
//	func (s *Store) GetAgentRun(ctx context.Context, projectID, id string) (AgentRun, error)
//	func (s *Store) ListAgentRuns(ctx context.Context, projectID, threadID string, limit int) ([]AgentRun, error)
//	func (s *Store) ListActiveAgentRuns(ctx context.Context, projectID string) ([]AgentRun, error)
//	func (s *Store) UpdateAgentRunMetrics(ctx context.Context, projectID, id string, r AgentRun) error
//	func (s *Store) UpdateAgentRunStatus(ctx context.Context, projectID, id, status, errMsg string, started, finis
//	func (s *Store) AgentRunDurationBuckets(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunDurationBucket, error)
//	func (s *Store) AgentRunSourceCounts(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunSourceCount, error)
//	func (s *Store) AgentRunModelUsage(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunModelUsage, error)

package systemdb

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	pagelimit "github.com/linkxzhou/SimpleBase/godatabase/limit"
	"github.com/linkxzhou/SimpleBase/godatabase/sqlval"
)

// AgentRun 是 sys_agent_runs 一行。
type AgentRun struct {
	ID               string
	ThreadID         string
	ProjectID        string
	AgentID          string
	Status           string
	Error            string
	StartedAt        time.Time
	FinishedAt       time.Time
	CreatedAt        time.Time
	DurationMS       int64
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	CachedTokens     int
	ToolCalls        int
	ErrorCode        string
	RetryOfRunID     string
	// InitiatorID 是发起人标识，取 auth.Principal.Actor()（user:<id> / key:<id>）。
	InitiatorID string
	// Source 是触发来源：manual（控制台）/ cron / trigger / collab（协作群子 run）。
	Source string
	// Model 是本轮实际使用的模型名，供列表与详情展示。
	Model string
}

// runSourceManual 是 run 的默认来源。
const runSourceManual = "manual"

// AgentRunSourceManual 等是 run 来源枚举（sys_agent_runs.source）。
const (
	AgentRunSourceManual  = "manual"
	AgentRunSourceCron    = "cron"
	AgentRunSourceTrigger = "trigger"
	AgentRunSourceCollab  = "collab"
)

// NormalizeRunSource 归一来源，未知值按 manual 处理。
func NormalizeRunSource(s string) string {
	switch s {
	case AgentRunSourceCron, AgentRunSourceTrigger, AgentRunSourceCollab:
		return s
	case AgentRunSourceManual:
		return AgentRunSourceManual
	default:
		return AgentRunSourceManual
	}
}

// AgentRunFilter 是全局运行流的筛选条件，零值字段不参与过滤。
type AgentRunFilter struct {
	AgentID string
	Status  string
	Source  string
	// Query 是关键词，匹配 run id / 助手名（由调用方按需 JOIN）。
	Query  string
	Limit  int
	Offset int
}

// AgentRunStats 是某项目在给定窗口内的状态计数。
type AgentRunStats struct {
	Total     int
	Running   int
	Queued    int
	Completed int
	Failed    int
	Canceled  int
}

// CreateAgentRun 写入 queued/running 记录。
func (s *Store) CreateAgentRun(ctx context.Context, r AgentRun) (AgentRun, error) {
	sqlDB, connErr := s.conn()
	if connErr != nil {
		return AgentRun{}, connErr
	}

	now := time.Now().UTC()
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.Status == "" {
		r.Status = AgentRunQueued
	}
	r.Source = NormalizeRunSource(r.Source)
	r.CreatedAt = now
	started := sqlval.NullTimeValue(r.StartedAt)
	_, err := sqlDB.ExecContext(ctx,
		`INSERT INTO sys_agent_runs(id, thread_id, project_id, agent_id, status, error, started_at, finished_at, created_at, initiator_id, source, model)
		 VALUES(?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?)`,
		r.ID, r.ThreadID, r.ProjectID, r.AgentID, r.Status, r.Error, started, now, r.InitiatorID, r.Source, r.Model)
	if err != nil {
		return AgentRun{}, err
	}
	s.notifyWrite(ctx)
	return r, nil
}

func scanAgentRun(row rowScanner) (AgentRun, error) {
	var r AgentRun
	var started, finished sql.NullTime
	if err := row.Scan(&r.ID, &r.ThreadID, &r.ProjectID, &r.AgentID, &r.Status, &r.Error, &started, &finished, &r.CreatedAt, &r.DurationMS, &r.PromptTokens, &r.CompletionTokens, &r.ReasoningTokens, &r.ToolCalls, &r.ErrorCode, &r.InitiatorID, &r.Source, &r.CachedTokens, &r.Model); err != nil {
		return AgentRun{}, err
	}
	if started.Valid {
		r.StartedAt = started.Time
	}
	if finished.Valid {
		r.FinishedAt = finished.Time
	}
	return r, nil
}

// GetAgentRun 按 ID 取 run（必须属于 project）。
func (s *Store) GetAgentRun(ctx context.Context, projectID, id string) (AgentRun, error) {
	return queryOne(ctx, s, scanAgentRun,
		`SELECT `+agentRunColumns+` FROM sys_agent_runs WHERE id = ? AND project_id = ?`, id, projectID)
}

// ListAgentRuns 列出项目内某个会话最近的运行记录。
func (s *Store) ListAgentRuns(ctx context.Context, projectID, threadID string, limit int) ([]AgentRun, error) {
	limit = pagelimit.Normalize(limit, 20, 100)
	return queryList(ctx, s, scanAgentRun,
		`SELECT `+agentRunColumns+` FROM sys_agent_runs WHERE project_id=? AND thread_id=? ORDER BY created_at DESC, id DESC LIMIT ?`, projectID, threadID, limit)
}

// ListActiveAgentRuns 列出项目内状态仍为 running/queued 的 run（含定时任务触发的）。
// 进程重启后可能残留未收尾的 running 行，调用方需再与运行时内存态核对。
func (s *Store) ListActiveAgentRuns(ctx context.Context, projectID string) ([]AgentRun, error) {
	return queryList(ctx, s, scanAgentRun,
		`SELECT `+agentRunColumns+` FROM sys_agent_runs WHERE project_id=? AND status IN (?, ?) ORDER BY created_at DESC, id DESC LIMIT 200`, projectID, AgentRunRunning, AgentRunQueued)
}

// UpdateAgentRunMetrics 写入运行指标与安全错误码，不存上游原始错误。
func (s *Store) UpdateAgentRunMetrics(ctx context.Context, projectID, id string, r AgentRun) error {
	return s.onConn(func(sqlDB *sql.DB) error {

		_, err := sqlDB.ExecContext(ctx, `UPDATE sys_agent_runs SET duration_ms=?, prompt_tokens=?, completion_tokens=?, reasoning_tokens=?, cached_tokens=?, tool_calls=?, error_code=?, model=? WHERE project_id=? AND id=?`, r.DurationMS, r.PromptTokens, r.CompletionTokens, r.ReasoningTokens, r.CachedTokens, r.ToolCalls, r.ErrorCode, r.Model, projectID, id)
		if err == nil {
			s.notifyWrite(ctx)
		}
		return err
	})
}

// ListAgentRunsFiltered 按条件分页列出 run，按创建时间倒序。
func (s *Store) ListAgentRunsFiltered(ctx context.Context, projectID string, f AgentRunFilter) ([]AgentRun, error) {
	limit := pagelimit.Normalize(f.Limit, 50, 200)
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := `project_id = ?`
	args := []any{projectID}
	if f.AgentID != "" {
		where += ` AND agent_id = ?`
		args = append(args, f.AgentID)
	}
	if f.Status != "" {
		where += ` AND status = ?`
		args = append(args, f.Status)
	}
	if f.Source != "" {
		where += ` AND COALESCE(source, 'manual') = ?`
		args = append(args, f.Source)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where += ` AND (id LIKE ? OR thread_id LIKE ?)`
		args = append(args, like, like)
	}
	args = append(args, limit, f.Offset)
	return queryList(ctx, s, scanAgentRun,
		`SELECT `+agentRunColumns+` FROM sys_agent_runs WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...)
}

// CountAgentRunsFiltered 返回与 ListAgentRunsFiltered 同条件的总数。
func (s *Store) CountAgentRunsFiltered(ctx context.Context, projectID string, f AgentRunFilter) (int, error) {
	where := `project_id = ?`
	args := []any{projectID}
	if f.AgentID != "" {
		where += ` AND agent_id = ?`
		args = append(args, f.AgentID)
	}
	if f.Status != "" {
		where += ` AND status = ?`
		args = append(args, f.Status)
	}
	if f.Source != "" {
		where += ` AND COALESCE(source, 'manual') = ?`
		args = append(args, f.Source)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where += ` AND (id LIKE ? OR thread_id LIKE ?)`
		args = append(args, like, like)
	}
	return s.countRows(ctx, `SELECT COUNT(*) FROM sys_agent_runs WHERE `+where, args...)
}

// AgentRunStatsFor 统计给定时间窗内（since 之后创建）的状态分布；since 零值表示不设窗口。
func (s *Store) AgentRunStatsFor(ctx context.Context, projectID, agentID string, since time.Time) (AgentRunStats, error) {
	var out AgentRunStats
	err := s.onConn(func(sqlDB *sql.DB) error {
		where := `project_id = ?`
		args := []any{projectID}
		if agentID != "" {
			where += ` AND agent_id = ?`
			args = append(args, agentID)
		}
		if !since.IsZero() {
			where += ` AND created_at >= ?`
			args = append(args, since.UTC())
		}
		row := sqlDB.QueryRowContext(ctx,
			`SELECT COUNT(*),
			        SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),
			        SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),
			        SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),
			        SUM(CASE WHEN status = ? THEN 1 ELSE 0 END),
			        SUM(CASE WHEN status = ? THEN 1 ELSE 0 END)
			 FROM sys_agent_runs WHERE `+where,
			append([]any{AgentRunRunning, AgentRunQueued, AgentRunCompleted, AgentRunFailed, AgentRunCanceled}, args...)...)
		var running, queued, completed, failed, canceled sql.NullInt64
		if err := row.Scan(&out.Total, &running, &queued, &completed, &failed, &canceled); err != nil {
			return err
		}
		out.Running = int(running.Int64)
		out.Queued = int(queued.Int64)
		out.Completed = int(completed.Int64)
		out.Failed = int(failed.Int64)
		out.Canceled = int(canceled.Int64)
		return nil
	})
	return out, err
}

// AgentRunUsage 是某助手在窗口内的 token 汇总。
type AgentRunUsage struct {
	AgentID          string
	Runs             int
	PromptTokens     int64
	CompletionTokens int64
	CachedTokens     int64
	ReasoningTokens  int64
	AvgDurationMS    int64
}

// AgentRunUsageByAgent 按助手聚合窗口内的 run 数量、token 与平均耗时（只统计已结束的 run）。
func (s *Store) AgentRunUsageByAgent(ctx context.Context, projectID string, since time.Time) ([]AgentRunUsage, error) {
	var out []AgentRunUsage
	err := s.onConn(func(sqlDB *sql.DB) error {
		where := `project_id = ? AND status IN (?, ?, ?)`
		args := []any{projectID, AgentRunCompleted, AgentRunFailed, AgentRunCanceled}
		if !since.IsZero() {
			where += ` AND created_at >= ?`
			args = append(args, since.UTC())
		}
		rows, err := sqlDB.QueryContext(ctx,
			`SELECT agent_id, COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0),
			        COALESCE(SUM(cached_tokens),0), COALESCE(SUM(reasoning_tokens),0), COALESCE(AVG(duration_ms),0)
			 FROM sys_agent_runs WHERE `+where+` GROUP BY agent_id`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u AgentRunUsage
			if err := rows.Scan(&u.AgentID, &u.Runs, &u.PromptTokens, &u.CompletionTokens, &u.CachedTokens, &u.ReasoningTokens, &u.AvgDurationMS); err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	return out, err
}

// UpdateAgentRunStatus 更新 run 状态与错误。
// LIFE-04：状态只允许单向迁移——已处于终态（completed/failed/canceled）的
// run 不再接受任何状态写入（同状态重复写入幂等跳过），避免 CancelRun 与
// 应用服务的收尾（agentrun.finishRun）交错时最终状态取决于谁后写。
func (s *Store) UpdateAgentRunStatus(ctx context.Context, projectID, id, status, errMsg string, started, finished *time.Time) error {
	return s.onConn(func(sqlDB *sql.DB) error {

		var startAny, finAny any
		if started != nil && !started.IsZero() {
			startAny = started.UTC()
		}
		if finished != nil && !finished.IsZero() {
			finAny = finished.UTC()
		}
		res, err := sqlDB.ExecContext(ctx,
			`UPDATE sys_agent_runs SET status=?, error=?,
		 started_at = CASE WHEN ? IS NOT NULL THEN ? ELSE started_at END,
		 finished_at = CASE WHEN ? IS NOT NULL THEN ? ELSE finished_at END
		 WHERE id=? AND project_id=? AND (status NOT IN ('completed','failed','canceled') OR status=?)`,
			status, errMsg, startAny, startAny, finAny, finAny, id, projectID, status)
		if err != nil {
			return err
		}
		s.notifyWrite(ctx)
		_, _ = res.RowsAffected() // 条件不命中（终态保持）不算错误：单向迁移语义
		return nil
	})
}

// AgentRunDurationBucket 是耗时直方图的一个固定桶（单助手概览用）。
type AgentRunDurationBucket struct {
	Label string
	Count int
}

// AgentRunSourceCount 是来源占比的一行（单助手概览用）。
type AgentRunSourceCount struct {
	Source string
	Count  int
}

// AgentRunModelUsage 是按模型聚合的 token 用量（单助手概览用）。
type AgentRunModelUsage struct {
	Model            string
	Runs             int
	PromptTokens     int64
	CompletionTokens int64
	CachedTokens     int64
}

// runWindowWhere 拼装「项目 + 可选助手 + 可选时间窗 + 已结束状态」的公共过滤条件。
func runWindowWhere(projectID, agentID string, since time.Time) (string, []any) {
	where := `project_id = ? AND status IN (?, ?, ?)`
	args := []any{projectID, AgentRunCompleted, AgentRunFailed, AgentRunCanceled}
	if agentID != "" {
		where += ` AND agent_id = ?`
		args = append(args, agentID)
	}
	if !since.IsZero() {
		where += ` AND created_at >= ?`
		args = append(args, since.UTC())
	}
	return where, args
}

// AgentRunDurationBuckets 按固定耗时桶统计已结束 run 的分布（<5s / 5-15s / 15-60s / 1-5m / ≥5m）。
func (s *Store) AgentRunDurationBuckets(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunDurationBucket, error) {
	labels := []string{"<5s", "5-15s", "15-60s", "1-5m", ">=5m"}
	out := make([]AgentRunDurationBucket, len(labels))
	for i, label := range labels {
		out[i] = AgentRunDurationBucket{Label: label}
	}
	where, args := runWindowWhere(projectID, agentID, since)
	err := s.onConn(func(sqlDB *sql.DB) error {
		row := sqlDB.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(CASE WHEN duration_ms < 5000 THEN 1 ELSE 0 END), 0),
			        COALESCE(SUM(CASE WHEN duration_ms >= 5000 AND duration_ms < 15000 THEN 1 ELSE 0 END), 0),
			        COALESCE(SUM(CASE WHEN duration_ms >= 15000 AND duration_ms < 60000 THEN 1 ELSE 0 END), 0),
			        COALESCE(SUM(CASE WHEN duration_ms >= 60000 AND duration_ms < 300000 THEN 1 ELSE 0 END), 0),
			        COALESCE(SUM(CASE WHEN duration_ms >= 300000 THEN 1 ELSE 0 END), 0)
			 FROM sys_agent_runs WHERE `+where, args...)
		var counts [5]int
		if err := row.Scan(&counts[0], &counts[1], &counts[2], &counts[3], &counts[4]); err != nil {
			return err
		}
		for i := range out {
			out[i].Count = counts[i]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AgentRunSourceCounts 统计窗口内已结束 run 的来源分布（按数量倒序）。
func (s *Store) AgentRunSourceCounts(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunSourceCount, error) {
	where, args := runWindowWhere(projectID, agentID, since)
	var out []AgentRunSourceCount
	err := s.onConn(func(sqlDB *sql.DB) error {
		rows, err := sqlDB.QueryContext(ctx,
			`SELECT COALESCE(source, 'manual'), COUNT(*) FROM sys_agent_runs WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c AgentRunSourceCount
			if err := rows.Scan(&c.Source, &c.Count); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// AgentRunModelUsage 按模型聚合窗口内已结束 run 的 token 用量（按 run 数倒序）。
func (s *Store) AgentRunModelUsage(ctx context.Context, projectID, agentID string, since time.Time) ([]AgentRunModelUsage, error) {
	where, args := runWindowWhere(projectID, agentID, since)
	var out []AgentRunModelUsage
	err := s.onConn(func(sqlDB *sql.DB) error {
		rows, err := sqlDB.QueryContext(ctx,
			`SELECT COALESCE(NULLIF(model, ''), 'unknown'), COUNT(*),
			        COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0), COALESCE(SUM(cached_tokens), 0)
			 FROM sys_agent_runs WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u AgentRunModelUsage
			if err := rows.Scan(&u.Model, &u.Runs, &u.PromptTokens, &u.CompletionTokens, &u.CachedTokens); err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	return out, err
}

// ListQueuedAgentRuns 列出全部项目里仍处于 queued 的 run（进程启动时收敛用）。
//
// 排队只在进程内调度：上一进程残留的 queued 行不会有人再执行，
// 启动收敛（agentrun.Converge）据此把它们落 failed + error_code=interrupted。
func (s *Store) ListQueuedAgentRuns(ctx context.Context) ([]AgentRun, error) {
	return queryList(ctx, s, scanAgentRun,
		`SELECT `+agentRunColumns+` FROM sys_agent_runs WHERE status = ? ORDER BY created_at ASC`,
		AgentRunQueued)
}
