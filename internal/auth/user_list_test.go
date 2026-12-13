// 文件说明：user_list_test.go — 平台账号筛选、精确计数与游标分页测试
//
// 用法
//
//	CGO_ENABLED=1 go test ./internal/auth -run TestUserServiceListFilters
//
// 调用架构
//
//	[上游] internal/api/iamhttp
//	         │ 调用 UserService.List
//	         ▼
//	[本文件] 使用 SQLite 验证 SQLUserRepository 的筛选与分页
//
// 主要符号
//
//	TestUserServiceListFilters

package auth

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "github.com/uglyer/go-sqlite3"
)

func TestUserServiceListFilters(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, `CREATE TABLE sys_users (
		id TEXT PRIMARY KEY, username TEXT UNIQUE, password_hash TEXT, role TEXT,
		display_name TEXT, email TEXT, status TEXT, must_change_password INTEGER,
		created_by TEXT, created_at TIMESTAMP, updated_at TIMESTAMP,
		last_login_at TIMESTAMP, disabled_at TIMESTAMP
	)`)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewSQLUserRepository(db)
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	users := []User{
		{ID: "1", Username: "alpha", Role: RoleAdmin, DisplayName: "Alpha", Status: UserStatusActive},
		{ID: "2", Username: "beta", Role: RoleUser, DisplayName: "Needle One", Status: UserStatusActive},
		{ID: "3", Username: "delta", Role: RoleUser, DisplayName: "under_score", Status: UserStatusActive},
		{ID: "4", Username: "epsilon", Role: RoleUser, DisplayName: "needle two", Status: UserStatusActive},
		{ID: "5", Username: "gamma", Role: RoleUser, DisplayName: "100% literal", Status: UserStatusDisabled},
		{ID: "6", Username: "zeta", Role: RoleAdmin, DisplayName: "Zeta", Status: UserStatusDisabled},
	}
	for _, u := range users {
		u.CreatedAt, u.UpdatedAt = now, now
		if err := repo.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewUserService(repo, "t")

	first, err := svc.List(ctx, 2, "", UserListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Total != 6 || first.NextCursor != "beta" || len(first.Users) != 2 || first.Users[0].Username != "alpha" {
		t.Fatalf("first page: %+v", first)
	}
	second, err := svc.List(ctx, 2, first.NextCursor, UserListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if second.Total != 6 || len(second.Users) != 2 || second.Users[0].Username != "delta" || second.Users[1].Username != "epsilon" {
		t.Fatalf("second page: %+v", second)
	}

	filter := UserListFilter{Keyword: "NEEDLE", Role: RoleUser, Status: UserStatusActive}
	matches, err := svc.List(ctx, 1, "", filter)
	if err != nil {
		t.Fatal(err)
	}
	if matches.Total != 2 || len(matches.Users) != 1 || matches.Users[0].Username != "beta" || matches.NextCursor != "beta" {
		t.Fatalf("filtered first page: %+v", matches)
	}
	matches, err = svc.List(ctx, 1, matches.NextCursor, filter)
	if err != nil {
		t.Fatal(err)
	}
	if matches.Total != 2 || len(matches.Users) != 1 || matches.Users[0].Username != "epsilon" || matches.NextCursor != "" {
		t.Fatalf("filtered second page: %+v", matches)
	}

	for keyword, wantUsername := range map[string]string{"%": "gamma", "_": "delta"} {
		literal, err := svc.List(ctx, 20, "", UserListFilter{Keyword: keyword})
		if err != nil {
			t.Fatal(err)
		}
		if literal.Total != 1 || len(literal.Users) != 1 || literal.Users[0].Username != wantUsername {
			t.Errorf("literal keyword %q: %+v", keyword, literal)
		}
	}

	username, err := svc.List(ctx, 20, "", UserListFilter{Keyword: "ALPHA"})
	if err != nil {
		t.Fatal(err)
	}
	if username.Total != 1 || username.Users[0].Username != "alpha" {
		t.Fatalf("username match: %+v", username)
	}
}
