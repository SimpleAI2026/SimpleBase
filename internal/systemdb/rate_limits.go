// 文件说明：rate_limits.go — internal/systemdb 中 RateLimitRule 的读写实现
//
// 用法
//
//	rules, err := store.ListRateLimitRules(ctx)                       // 全量（服务启动与后台刷新）
//	rules, err := store.ListProjectRateLimitRules(ctx, projectID)     // 项目内（控制台设置页签）
//	err := store.UpsertRateLimitRule(ctx, rule)                       // 单事务内先删后插，保证唯一
//	err := store.DeleteRateLimitRule(ctx, projectID, method, path)    // 删除；不存在时幂等
//
// 调用架构
//
//	[上游] internal/app（RuleLoader 适配）、internal/api/opshttp（限频规则管理接口）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/rate_limits.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] query.go, schema.go, rate_limits_test.go
//	[关键引用] UpsertRateLimitRule ← internal/api/opshttp/system_handlers.go
//
// 主要符号
//
//	type RateLimitRule struct{…}
//	func (s *Store) ListRateLimitRules(ctx) ([]RateLimitRule, error)
//	func (s *Store) ListProjectRateLimitRules(ctx, projectID) ([]RateLimitRule, error)
//	func (s *Store) UpsertRateLimitRule(ctx, rule RateLimitRule) (RateLimitRule, error)
//	func (s *Store) DeleteRateLimitRule(ctx, projectID, method, path string) error

package systemdb

import (
	"context"
	"database/sql"
	"time"
)

// RateLimitRule 是 sys_rate_limit_rules 一行：某个项目对单个 API 的限频覆盖值。
type RateLimitRule struct {
	ProjectID string
	Method    string
	// Path 是 OpenAPI 形式的路由模板（如 /v1/projects/{projectID}/kv），不是具体请求路径。
	Path      string
	PerSecond int
	PerMinute int
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const rateLimitRuleColumns = `project_id, method, path, per_second, per_minute, updated_by, created_at, updated_at`

// ListRateLimitRules 返回仍存在项目的规则（供限频服务全量加载缓存）。
func (s *Store) ListRateLimitRules(ctx context.Context) ([]RateLimitRule, error) {
	return queryList(ctx, s, scanRateLimitRule,
		`SELECT r.project_id, r.method, r.path, r.per_second, r.per_minute, r.updated_by, r.created_at, r.updated_at
		 FROM sys_rate_limit_rules r
		 JOIN sys_projects p ON p.id = r.project_id
		 ORDER BY r.project_id, r.method, r.path`)
}

// ListProjectRateLimitRules 返回项目内的规则。
func (s *Store) ListProjectRateLimitRules(ctx context.Context, projectID string) ([]RateLimitRule, error) {
	return queryList(ctx, s, scanRateLimitRule,
		`SELECT `+rateLimitRuleColumns+` FROM sys_rate_limit_rules WHERE project_id = ? ORDER BY method, path`, projectID)
}

// UpsertRateLimitRule 写入或替换一条规则。系统库不支持主键，唯一性由单事务内先删后插保证。
func (s *Store) UpsertRateLimitRule(ctx context.Context, rule RateLimitRule) (RateLimitRule, error) {
	sqlDB, connErr := s.conn()
	if connErr != nil {
		return RateLimitRule{}, connErr
	}
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return RateLimitRule{}, err
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	// 保留首次创建时间：已存在则读取，不存在取当前时间。
	var createdAt time.Time
	err = tx.QueryRowContext(ctx,
		`SELECT created_at FROM sys_rate_limit_rules WHERE project_id = ? AND method = ? AND path = ?`,
		rule.ProjectID, rule.Method, rule.Path).Scan(&createdAt)
	if err != nil && err != sql.ErrNoRows {
		return RateLimitRule{}, err
	}
	if err == sql.ErrNoRows {
		createdAt = now
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sys_rate_limit_rules WHERE project_id = ? AND method = ? AND path = ?`,
		rule.ProjectID, rule.Method, rule.Path); err != nil {
		return RateLimitRule{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_rate_limit_rules(project_id, method, path, per_second, per_minute, updated_by, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		rule.ProjectID, rule.Method, rule.Path, int64(rule.PerSecond), int64(rule.PerMinute), rule.UpdatedBy, createdAt, now); err != nil {
		return RateLimitRule{}, err
	}
	if err := tx.Commit(); err != nil {
		return RateLimitRule{}, err
	}
	rule.CreatedAt = createdAt
	rule.UpdatedAt = now
	s.notifyWrite(ctx)
	return rule, nil
}

// DeleteRateLimitRule 删除规则；不存在时幂等返回 nil。
func (s *Store) DeleteRateLimitRule(ctx context.Context, projectID, method, path string) error {
	return s.execNotify(ctx,
		`DELETE FROM sys_rate_limit_rules WHERE project_id = ? AND method = ? AND path = ?`,
		projectID, method, path)
}

func scanRateLimitRule(sc rowScanner) (RateLimitRule, error) {
	var r RateLimitRule
	var perSecond, perMinute int64
	if err := sc.Scan(&r.ProjectID, &r.Method, &r.Path, &perSecond, &perMinute, &r.UpdatedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return RateLimitRule{}, err
	}
	r.PerSecond = int(perSecond)
	r.PerMinute = int(perMinute)
	return r, nil
}
