// 文件说明：sql_repository_cache_test.go — sqlRepository.GetProject 短 TTL 读缓存的行为测试
//
// 用法
//
//	go test ./internal/catalog -run 'TestGetProjectCache'
//
// 调用架构：newTestDB（内存 SQLite）→ sqlRepository.GetProject → projCache 命中 / 过期 / 未命中。
// 主要符号：TestGetProjectCacheServesHitWithoutQuery、TestGetProjectCacheDoesNotCacheMiss。

package catalog

import (
	"context"
	"errors"
	"testing"
	"time"
)

// 命中缓存时不再查库；条目过期后重新读库。
func TestGetProjectCacheServesHitWithoutQuery(t *testing.T) {
	db := newTestDB(t)
	repo := NewSQLRepository(db).(*sqlRepository)
	ctx := context.Background()
	p := Project{ID: "p-cache", TenantID: "t1", Name: "before", DatabasePath: "p-cache", CreatedAt: time.Now().UTC()}
	if err := repo.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	// 绕过仓库直接改库：缓存窗口内读到的仍是旧值，证明第二次没有查库。
	if _, err := db.Exec(`UPDATE sys_projects SET name = 'after' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetProject(ctx, p.ID)
	if err != nil || got.Name != "before" {
		t.Fatalf("cached GetProject = %+v, %v; want name=before from cache", got, err)
	}
	// 条目过期后回源。
	repo.projCache.Store(p.ID, projCacheEntry{p: got, exp: time.Now().Add(-time.Second)})
	got, err = repo.GetProject(ctx, p.ID)
	if err != nil || got.Name != "after" {
		t.Fatalf("expired GetProject = %+v, %v; want name=after from DB", got, err)
	}
}

// 未命中（项目不存在）不进缓存：创建之后立刻可读。
func TestGetProjectCacheDoesNotCacheMiss(t *testing.T) {
	db := newTestDB(t)
	repo := NewSQLRepository(db).(*sqlRepository)
	ctx := context.Background()
	if _, err := repo.GetProject(ctx, "p-late"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project err = %v, want ErrNotFound", err)
	}
	p := Project{ID: "p-late", TenantID: "t1", Name: "late", DatabasePath: "p-late", CreatedAt: time.Now().UTC()}
	if err := repo.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetProject(ctx, p.ID); err != nil || got.ID != p.ID {
		t.Fatalf("GetProject after create = %+v, %v", got, err)
	}
}
