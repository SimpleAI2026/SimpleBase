// 文件说明：rate_limits_test.go — internal/systemdb 的单元测试（TestRateLimitRuleUpsertIsUnique、TestRateLimitRuleDeleteIdempotent 等）
//
// 用法
//
//	go test ./internal/systemdb -run 'TestRateLimitRule'
//
// 调用架构
//
//	[上游] 无（单元测试）
//	         │
//	         ▼
//	[本文件] internal/systemdb/rate_limits_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] rate_limits.go, systemdb_test.go
//	[关键引用] TestRateLimitRuleUpsertIsUnique ← 本文件
//
// 主要符号
//
//	TestRateLimitRuleUpsertIsUnique(t *testing.T)
//	TestRateLimitRuleDeleteIdempotent(t *testing.T)
//	TestRateLimitRuleListByProject(t *testing.T)

package systemdb

import (
	"context"
	"testing"
	"time"
)

func insertRateLimitProjects(t *testing.T, store *Store, projectIDs ...string) {
	t.Helper()
	for _, projectID := range projectIDs {
		if _, err := store.DB().ExecContext(context.Background(),
			`INSERT INTO sys_projects(id, tenant_id, name, database_path, created_at) VALUES(?, ?, ?, '', ?)`,
			projectID, "tenant-1", projectID, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRateLimitRuleUpsertIsUnique(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	insertRateLimitProjects(t, store, "p1", "p2")

	first, err := store.UpsertRateLimitRule(ctx, RateLimitRule{
		ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv", PerSecond: 10, PerMinute: 100, UpdatedBy: "admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 再次写入同一个 API：替换而不是新增，且保留 created_at。
	second, err := store.UpsertRateLimitRule(ctx, RateLimitRule{
		ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv", PerSecond: 20, PerMinute: 200, UpdatedBy: "admin2",
	})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := store.ListRateLimitRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("want exactly 1 rule after upsert, got %d", len(rules))
	}
	got := rules[0]
	if got.PerSecond != 20 || got.PerMinute != 200 || got.UpdatedBy != "admin2" {
		t.Fatalf("rule not replaced: %+v", got)
	}
	if !got.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("created_at must be preserved: first=%v second=%v", first.CreatedAt, got.CreatedAt)
	}
	if second.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("updated_at must advance: %v before %v", second.UpdatedAt, first.UpdatedAt)
	}
	// 同一路径不同方法、不同项目互不影响。
	if _, err := store.UpsertRateLimitRule(ctx, RateLimitRule{ProjectID: "p1", Method: "GET", Path: "/v1/projects/{projectID}/kv", PerSecond: 1, PerMinute: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertRateLimitRule(ctx, RateLimitRule{ProjectID: "p2", Method: "POST", Path: "/v1/projects/{projectID}/kv", PerSecond: 1, PerMinute: 10}); err != nil {
		t.Fatal(err)
	}
	rules, err = store.ListRateLimitRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 3 {
		t.Fatalf("want 3 rules, got %d", len(rules))
	}
}

func TestRateLimitRuleDeleteIdempotent(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if _, err := store.UpsertRateLimitRule(ctx, RateLimitRule{ProjectID: "p1", Method: "POST", Path: "/x", PerSecond: 1, PerMinute: 10}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteRateLimitRule(ctx, "p1", "POST", "/x"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	// 不存在时幂等。
	if err := store.DeleteRateLimitRule(ctx, "p1", "POST", "/x"); err != nil {
		t.Fatalf("delete missing must be idempotent, got %v", err)
	}
	rules, err := store.ListProjectRateLimitRules(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 0 {
		t.Fatalf("want 0 rules, got %d", len(rules))
	}
}

func TestRateLimitRuleListSkipsMissingProjects(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	insertRateLimitProjects(t, store, "p1")
	for _, projectID := range []string{"p1", "missing"} {
		if _, err := store.UpsertRateLimitRule(ctx, RateLimitRule{
			ProjectID: projectID, Method: "POST", Path: "/x", PerSecond: 1, PerMinute: 10,
		}); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := store.ListRateLimitRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].ProjectID != "p1" {
		t.Fatalf("missing-project rules must be filtered: %+v", rules)
	}
}

func TestRateLimitRuleListByProject(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	for _, r := range []RateLimitRule{
		{ProjectID: "p1", Method: "GET", Path: "/b", PerSecond: 1, PerMinute: 10},
		{ProjectID: "p1", Method: "GET", Path: "/a", PerSecond: 2, PerMinute: 20},
		{ProjectID: "p2", Method: "GET", Path: "/a", PerSecond: 3, PerMinute: 30},
	} {
		if _, err := store.UpsertRateLimitRule(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	p1, err := store.ListProjectRateLimitRules(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p1) != 2 || p1[0].Path != "/a" || p1[1].Path != "/b" {
		t.Fatalf("p1 rules = %+v", p1)
	}
	// 按项目过滤：p2 只看到自己的规则。
	p2, err := store.ListProjectRateLimitRules(ctx, "p2")
	if err != nil {
		t.Fatal(err)
	}
	if len(p2) != 1 || p2[0].PerSecond != 3 {
		t.Fatalf("p2 rules = %+v", p2)
	}
}
