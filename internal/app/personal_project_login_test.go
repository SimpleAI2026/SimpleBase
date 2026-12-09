// 文件说明：personal_project_login_test.go — 使用真实应用装配验证登录时个人项目供给。
//
// 用法
//
//	CGO_ENABLED=1 go test ./internal/app -run TestAppLoginProvisionsPersonalProject
//
// 调用架构
//
//	[上游] go test
//	         │ 构造完整 App
//	         ▼
//	[本文件] internal/app/personal_project_login_test.go
//	         │ 依赖
//	         ▼
//	[下游] auth.SessionService、catalog.Service 与真实系统库仓储
//
// 主要符号
//
//	TestAppLoginProvisionsPersonalProject
package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/prometheus/client_golang/prometheus"
)

func TestAppLoginProvisionsPersonalProject(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(true)
	cfg.Storage = config.StorageConfig{Database: config.StorageModeLocal, Files: config.StorageModeLocal, DataDir: dir + "/data"}
	cfg.Database.CacheDir = dir + "/cache"
	cfg.Auth.SessionSecret = "personal-test-session-secret"
	cfg.Auth.BootstrapPassword = "bootstrap-pass-1234"
	a, err := NewWithRegistry(context.Background(), cfg, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = a.Shutdown(ctx)
	})
	ctx := context.Background()

	u, err := a.users.Create(ctx, auth.CreateUserInput{Username: "existing-user", Password: "password123", Role: auth.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.PrincipalFromClaims(ctx, auth.JWTClaims{Subject: u.ID}); err != nil {
		t.Fatal(err)
	}
	_, pair, err := a.sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	personal, err := a.catalog.Repository().GetPersonalProject(ctx, u.ID)
	if err != nil || !personal.Personal || personal.Name != catalog.PersonalProjectName {
		t.Fatalf("personal=%+v err=%v", personal, err)
	}
	claims, err := a.sessions.VerifyAccess(pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := a.sessions.PrincipalFromClaims(ctx, claims)
	if err != nil || !principal.CanAccessProject(personal.ID) {
		t.Fatalf("principal cannot access personal project: %+v err=%v", principal, err)
	}
	if _, _, err := a.sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	repeated, err := a.catalog.Repository().GetPersonalProject(ctx, u.ID)
	if err != nil || repeated.ID != personal.ID {
		t.Fatalf("repeated personal=%+v err=%v", repeated, err)
	}

	const callers = 4
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := a.sessions.Login(ctx, u.Username, "password123", "ua", "127.0.0.1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	afterConcurrent, err := a.catalog.Repository().GetPersonalProject(ctx, u.ID)
	if err != nil || afterConcurrent.ID != personal.ID {
		t.Fatalf("concurrent personal=%+v err=%v", afterConcurrent, err)
	}

	admin, err := a.users.Create(ctx, auth.CreateUserInput{Username: "readonly-admin", Password: "password123", Role: auth.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.sessions.Login(ctx, admin.Username, "password123", "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.catalog.Repository().GetPersonalProject(ctx, admin.ID); err != nil {
		t.Fatal(err)
	}
	if admin.Role.CanWrite() {
		t.Fatal("admin role gained write permission")
	}
	adminPrincipal := auth.Principal{UserID: admin.ID, Role: admin.Role, TenantID: catalog.ReservedTenantID, Permissions: auth.PermissionsForRole(admin.Role)}
	if _, err := a.catalog.CreateProject(ctx, adminPrincipal, catalog.CreateProjectInput{Name: "admin-project"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("admin create: %v", err)
	}

	boot, err := a.users.GetByUsername(ctx, auth.BootstrapUsername)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.sessions.Login(ctx, boot.Username, cfg.Auth.BootstrapPassword, "ua", "127.0.0.1"); !errors.Is(err, auth.ErrMustChangePasswd) {
		t.Fatalf("bootstrap login: %v", err)
	}
	if _, err := a.catalog.Repository().GetPersonalProject(ctx, boot.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("password gate provisioned personal project: %v", err)
	}
	if err := a.users.ChangePassword(ctx, boot.ID, cfg.Auth.BootstrapPassword, "new-bootstrap-pass-1234"); err != nil {
		t.Fatal(err)
	}
	boot, err = a.users.GetByID(ctx, boot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.IssueAfterPasswordChange(ctx, boot, "ua", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.catalog.Repository().GetPersonalProject(ctx, boot.ID); err != nil {
		t.Fatalf("superadmin personal project: %v", err)
	}
}
