// 文件说明：personal_project_service_test.go — 个人项目供给、所有者配额与删除保护的领域测试。
//
// 用法
//
//	go test ./internal/catalog -run 'TestEnsurePersonal|TestCreateProjectQuota|TestPersonalProjectDeletion'
//
// 调用架构
//
//	[上游] go test
//	         │ 调用
//	         ▼
//	[本文件] internal/catalog/personal_project_service_test.go
//	         │ 依赖
//	         ▼
//	[下游] catalog.Service、真实 SQLite 仓储与 fake ProjectOwnerResolver
//
// 主要符号
//
//	TestEnsurePersonalProjectRolesAndConcurrency
//	TestCreateProjectQuotaAndOwnership
//	TestCreateProjectConcurrentQuota
//	TestPersonalProjectDeletionProtection
package catalog

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/objectstore"
)

type mapProjectOwnerResolver map[string]auth.User

func (m mapProjectOwnerResolver) GetByID(_ context.Context, id string) (auth.User, error) {
	if u, ok := m[id]; ok {
		return u, nil
	}
	return auth.User{}, auth.ErrUserNotFound
}

func newPersonalTestService(t *testing.T, users mapProjectOwnerResolver) (*Service, Repository, string) {
	t.Helper()
	db := newTestDB(t)
	db.SetMaxOpenConns(1)
	repo := NewSQLRepository(db)
	svc := NewService(repo, objectstore.KeyBuilder{}, nil, objectstore.DuckLakeStorage{}, nil, users)
	tenantID := "tenant-personal-service"
	if err := repo.CreateTenant(context.Background(), Tenant{ID: tenantID, Name: "tenant", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return svc, repo, tenantID
}

func projectPrincipal(user auth.User, tenantID string) auth.Principal {
	return auth.Principal{
		UserID: user.ID, Role: user.Role, TenantID: tenantID,
		Permissions: map[auth.Permission]struct{}{auth.ProjectAdmin: {}},
	}
}

func TestEnsurePersonalProjectRolesAndConcurrency(t *testing.T) {
	users := mapProjectOwnerResolver{}
	svc, repo, tenantID := newPersonalTestService(t, users)
	ctx := context.Background()
	if err := repo.CreateProject(ctx, Project{ID: objectstore.NewProjectID(), TenantID: tenantID, Name: PersonalProjectName, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for i, role := range []auth.Role{auth.RoleUser, auth.RoleAdmin, auth.RoleSuperAdmin} {
		u := auth.User{ID: fmt.Sprintf("user-%d", i), Role: role}
		p, err := svc.EnsurePersonalProject(ctx, u, tenantID)
		if err != nil || !p.Personal || p.Name != PersonalProjectName {
			t.Fatalf("ensure role %s: %+v err=%v", role, p, err)
		}
		again, err := svc.EnsurePersonalProject(ctx, u, tenantID)
		if err != nil || again.ID != p.ID {
			t.Fatalf("repeat role %s: %+v err=%v", role, again, err)
		}
	}

	u := auth.User{ID: "concurrent-user", Role: auth.RoleUser}
	const callers = 8
	ids := make(chan string, callers)
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := svc.EnsurePersonalProject(ctx, u, tenantID)
			ids <- p.ID
			errs <- err
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id string
	for got := range ids {
		if id == "" {
			id = got
		}
		if got != id {
			t.Fatalf("concurrent personal IDs differ: %q != %q", got, id)
		}
	}
	list, err := repo.ListProjectsByTenant(ctx, tenantID)
	if err != nil || len(list) != 5 {
		t.Fatalf("projects=%d err=%v", len(list), err)
	}
	if _, err := svc.CreateProject(ctx, projectPrincipal(auth.User{ID: "super", Role: auth.RoleSuperAdmin}, tenantID), CreateProjectInput{Name: PersonalProjectName}); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("reserved name error: %v", err)
	}
}

func TestCreateProjectQuotaAndOwnership(t *testing.T) {
	users := mapProjectOwnerResolver{
		"user-1": {ID: "user-1", Role: auth.RoleUser},
		"user-2": {ID: "user-2", Role: auth.RoleUser},
		"legacy": {ID: "legacy", Role: auth.RoleUser},
		"super":  {ID: "super", Role: auth.RoleSuperAdmin},
		"admin":  {ID: "admin", Role: auth.RoleAdmin},
	}
	svc, repo, tenantID := newPersonalTestService(t, users)
	ctx := context.Background()
	user := users["user-1"]
	if _, err := svc.EnsurePersonalProject(ctx, user, tenantID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if _, err := svc.CreateProject(ctx, projectPrincipal(user, tenantID), CreateProjectInput{Name: name}); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	if _, err := svc.CreateProject(ctx, projectPrincipal(user, tenantID), CreateProjectInput{Name: "three"}); !errors.Is(err, ErrProjectQuotaExceeded) {
		t.Fatalf("user quota: %v", err)
	}
	if _, err := svc.CreateProject(ctx, projectPrincipal(users["super"], tenantID), CreateProjectInput{Name: "assigned", OwnerUserID: user.ID}); !errors.Is(err, ErrProjectQuotaExceeded) {
		t.Fatalf("assigned quota: %v", err)
	}

	second := users["user-2"]
	owned, err := svc.CreateProject(ctx, projectPrincipal(second, tenantID), CreateProjectInput{Name: "self", OwnerUserID: "super"})
	if err != nil {
		t.Fatal(err)
	}
	var ownerID string
	if err := repo.(*sqlRepository).db.QueryRowContext(ctx, `SELECT user_id FROM sys_project_owners WHERE project_id = ?`, owned.ID).Scan(&ownerID); err != nil || ownerID != second.ID {
		t.Fatalf("owner=%q err=%v", ownerID, err)
	}

	for i := 0; i < 3; i++ {
		if _, err := svc.CreateProject(ctx, projectPrincipal(users["super"], tenantID), CreateProjectInput{Name: fmt.Sprintf("super-%d", i)}); err != nil {
			t.Fatalf("super project %d: %v", i, err)
		}
	}
	if _, err := svc.CreateProject(ctx, projectPrincipal(users["admin"], tenantID), CreateProjectInput{Name: "admin-write"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("admin must remain readonly: %v", err)
	}

	key := auth.Principal{APIKeyID: "key", TenantID: tenantID, Permissions: map[auth.Permission]struct{}{auth.ProjectAdmin: {}}}
	unowned, err := svc.CreateProject(ctx, key, CreateProjectInput{Name: "key-project"})
	if err != nil {
		t.Fatal(err)
	}
	var ownerCount int
	if err := repo.(*sqlRepository).db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys_project_owners WHERE project_id = ?`, unowned.ID).Scan(&ownerCount); err != nil || ownerCount != 0 {
		t.Fatalf("unowned project owner count=%d err=%v", ownerCount, err)
	}

	for i := 0; i < 3; i++ {
		if _, err := repo.CreateOwnedProject(ctx, personalTestProject(tenantID, fmt.Sprintf("legacy-%d", i)), "legacy", 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateProject(ctx, projectPrincipal(users["legacy"], tenantID), CreateProjectInput{Name: "legacy-new"}); !errors.Is(err, ErrProjectQuotaExceeded) {
		t.Fatalf("legacy quota: %v", err)
	}
	count, err := repo.CountNonPersonalProjects(ctx, "legacy")
	if err != nil || count != 3 {
		t.Fatalf("legacy count=%d err=%v", count, err)
	}
}

func TestCreateProjectConcurrentQuota(t *testing.T) {
	users := mapProjectOwnerResolver{"user": {ID: "user", Role: auth.RoleUser}}
	svc, repo, tenantID := newPersonalTestService(t, users)
	ctx := context.Background()
	principal := projectPrincipal(users["user"], tenantID)
	if _, err := svc.CreateProject(ctx, principal, CreateProjectInput{Name: "first"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.CreateProject(ctx, principal, CreateProjectInput{Name: fmt.Sprintf("race-%d", i)})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success, quota := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrProjectQuotaExceeded):
			quota++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || quota != 1 {
		t.Fatalf("success=%d quota=%d", success, quota)
	}
	count, err := repo.CountNonPersonalProjects(ctx, "user")
	if err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestPersonalProjectDeletionProtection(t *testing.T) {
	users := mapProjectOwnerResolver{"super": {ID: "super", Role: auth.RoleSuperAdmin}}
	svc, repo, tenantID := newPersonalTestService(t, users)
	ctx := context.Background()
	personal, err := svc.EnsurePersonalProject(ctx, users["super"], tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureProjectDeletable(ctx, personal.ID); !errors.Is(err, ErrMyspaceProtected) {
		t.Fatalf("personal deletion: %v", err)
	}
	ordinary, err := svc.CreateProject(ctx, projectPrincipal(users["super"], tenantID), CreateProjectInput{Name: "ordinary"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureProjectDeletable(ctx, ordinary.ID); err != nil {
		t.Fatalf("ordinary deletion: %v", err)
	}
	database := Database{ID: "personal-db", TenantID: tenantID, ProjectID: personal.ID, Name: "db", Kind: DatabaseKindUser, Status: DatabaseReady, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := repo.CreateDatabase(ctx, database); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BeginDeleteDatabase(ctx, projectPrincipal(users["super"], tenantID), personal.ID, database.ID); err != nil {
		t.Fatalf("personal project database must keep existing deletion rules: %v", err)
	}
}
