// 文件说明：personal_projects_test.go — 个人项目元数据、归属事务与配额计数的仓储测试。
//
// 用法
//
//	go test ./internal/catalog -run 'TestSQLRepositoryPersonal|TestSQLRepositoryOwned'
//
// 调用架构
//
//	[上游] go test
//	         │ 调用
//	         ▼
//	[本文件] internal/catalog/personal_projects_test.go
//	         │ 依赖
//	         ▼
//	[下游] newTestDB、sqlRepository 与 SQLite 触发器故障注入
//
// 主要符号
//
//	TestSQLRepositoryPersonalProjectMetadata
//	TestSQLRepositoryPersonalProjectRollback
//	TestSQLRepositoryOwnedProjectQuotaAndRollback
package catalog

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/objectstore"
)

func personalTestProject(tenantID, name string) Project {
	return Project{ID: objectstore.NewProjectID(), TenantID: tenantID, Name: name, CreatedAt: time.Now().UTC()}
}

func TestSQLRepositoryPersonalProjectMetadata(t *testing.T) {
	db := newTestDB(t)
	var touches int
	repo := NewSQLRepository(db, func(context.Context) { touches++ })
	ctx := context.Background()
	tenantID := "tenant-personal"
	if err := repo.CreateTenant(ctx, Tenant{ID: tenantID, Name: "tenant", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ordinary := personalTestProject(tenantID, "myspace")
	if err := repo.CreateProject(ctx, ordinary); err != nil {
		t.Fatal(err)
	}
	first, err := repo.CreatePersonalProject(ctx, personalTestProject(tenantID, "myspace"), "user-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.CreatePersonalProject(ctx, personalTestProject(tenantID, "myspace"), "user-2")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Personal || !second.Personal || first.ID == second.ID {
		t.Fatalf("personal projects: first=%+v second=%+v", first, second)
	}
	repeated, err := repo.CreatePersonalProject(ctx, personalTestProject(tenantID, "myspace"), "user-1")
	if err != nil || repeated.ID != first.ID {
		t.Fatalf("repeated personal project: %+v err=%v", repeated, err)
	}
	got, err := repo.GetPersonalProject(ctx, "user-1")
	if err != nil || got.ID != first.ID || !got.Personal {
		t.Fatalf("get personal: %+v err=%v", got, err)
	}
	gotOrdinary, err := repo.GetProject(ctx, ordinary.ID)
	if err != nil || gotOrdinary.Personal {
		t.Fatalf("ordinary project became personal: %+v err=%v", gotOrdinary, err)
	}
	list, err := repo.ListProjectsByTenant(ctx, tenantID)
	if err != nil || len(list) != 3 {
		t.Fatalf("list: %+v err=%v", list, err)
	}
	personalCount := 0
	for _, p := range list {
		if p.Personal {
			personalCount++
		}
	}
	if personalCount != 2 || touches != 4 {
		t.Fatalf("personal count=%d touches=%d", personalCount, touches)
	}
}

func TestSQLRepositoryPersonalProjectRollback(t *testing.T) {
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	ctx := context.Background()
	tenantID := "tenant-rollback"
	if err := repo.CreateTenant(ctx, Tenant{ID: tenantID, Name: "tenant", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_personal_insert BEFORE INSERT ON sys_personal_projects
		BEGIN SELECT RAISE(FAIL, 'forced personal failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreatePersonalProject(ctx, personalTestProject(tenantID, "myspace"), "user-1"); err == nil {
		t.Fatal("expected personal insert failure")
	}
	for _, table := range []string{"sys_projects", "sys_project_owners", "sys_personal_projects"} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s contains %d rows after rollback", table, count)
		}
	}
}

func TestSQLRepositoryOwnedProjectQuotaAndRollback(t *testing.T) {
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	ctx := context.Background()
	tenantID := "tenant-owned"
	if err := repo.CreateTenant(ctx, Tenant{ID: tenantID, Name: "tenant", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreatePersonalProject(ctx, personalTestProject(tenantID, "myspace"), "user-1"); err != nil {
		t.Fatal(err)
	}
	count, err := repo.CountNonPersonalProjects(ctx, "user-1")
	if err != nil || count != 0 {
		t.Fatalf("personal project counted: %d err=%v", count, err)
	}
	for _, name := range []string{"one", "two"} {
		if _, err := repo.CreateOwnedProject(ctx, personalTestProject(tenantID, name), "user-1", 2); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	if _, err := repo.CreateOwnedProject(ctx, personalTestProject(tenantID, "three"), "user-1", 2); !errors.Is(err, ErrProjectQuotaExceeded) {
		t.Fatalf("quota error: %v", err)
	}
	count, err = repo.CountNonPersonalProjects(ctx, "user-1")
	if err != nil || count != 2 {
		t.Fatalf("owned count=%d err=%v", count, err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_owner_insert BEFORE INSERT ON sys_project_owners
		BEGIN SELECT RAISE(FAIL, 'forced owner failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateOwnedProject(ctx, personalTestProject(tenantID, "rollback"), "user-2", 0); err == nil {
		t.Fatal("expected owner insert failure")
	}
	list, err := repo.ListProjectsByTenant(ctx, tenantID)
	if err != nil || len(list) != 3 {
		t.Fatalf("rollback left project behind: %+v err=%v", list, err)
	}
}
