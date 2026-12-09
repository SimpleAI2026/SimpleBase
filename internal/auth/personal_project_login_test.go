// 文件说明：personal_project_login_test.go — 登录前个人资源供给与会话签发顺序测试。
//
// 用法
//
//	go test ./internal/auth -run TestSessionLoginProvision
//
// 调用架构
//
//	[上游] go test
//	         │ 调用
//	         ▼
//	[本文件] internal/auth/personal_project_login_test.go
//	         │ 依赖
//	         ▼
//	[下游] SessionService、内存用户与会话仓储
//
// 主要符号
//
//	TestSessionLoginProvision
package auth

import (
	"context"
	"errors"
	"testing"
)

func TestSessionLoginProvision(t *testing.T) {
	ctx := context.Background()
	users := NewUserService(newMemUserRepo(), "tenant-1")
	sessionsRepo := newMemSessionRepo()
	sessions := NewSessionService(users, sessionsRepo, "secret", SessionConfig{})
	u, err := users.Create(ctx, CreateUserInput{Username: "personal-user", Password: "password123", Role: RoleUser})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	provisionErr := errors.New("provision failed")
	sessions.WithLoginProvision(func(context.Context, User) error {
		calls++
		return provisionErr
	})
	if _, pair, err := sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1"); !errors.Is(err, provisionErr) || pair.AccessToken != "" {
		t.Fatalf("failed provision returned pair=%+v err=%v", pair, err)
	}
	sessionsRepo.mu.Lock()
	sessionCount := len(sessionsRepo.byID)
	sessionsRepo.mu.Unlock()
	if sessionCount != 0 {
		t.Fatalf("provision failure created %d sessions", sessionCount)
	}

	provisionErr = nil
	_, pair, err := sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1")
	if err != nil || pair.AccessToken == "" || calls != 2 {
		t.Fatalf("login pair=%+v calls=%d err=%v", pair, calls, err)
	}
	if _, _, err := sessions.Refresh(ctx, pair.RefreshToken, "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("refresh unexpectedly provisioned, calls=%d", calls)
	}
	if _, err := sessions.IssueAfterPasswordChange(ctx, u, "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("initial password issue did not provision, calls=%d", calls)
	}

	mustChange := true
	if _, err := users.Update(ctx, u.ID, UpdateUserInput{MustChangePassword: &mustChange}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1"); !errors.Is(err, ErrMustChangePasswd) {
		t.Fatalf("must change password: %v", err)
	}
	if calls != 3 {
		t.Fatalf("password gate unexpectedly provisioned, calls=%d", calls)
	}
}
