// 文件说明：repository_cache_test.go — Repository.Get 的负缓存：无 schema 的集合不再每次请求都查系统库
//
// 用法
//
//	go test ./internal/collection -run 'TestRepositoryNegativeCache'
//
// 主要符号
//
//	TestRepositoryNegativeCacheServesMissWithoutQuery
//	TestRepositoryNegativeCacheInvalidatedByPutAndDelete
//	TestRepositoryNegativeCacheIsBounded

package collection

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
	"time"

	_ "github.com/uglyer/go-sqlite3"
)

func newCacheTestRepository(t *testing.T) (*Repository, *sql.DB, *time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE sys_collections (id VARCHAR, project_id VARCHAR, name VARCHAR, schema_mode VARCHAR, view_query VARCHAR, status VARCHAR, created_at TIMESTAMP, updated_at TIMESTAMP);
	CREATE TABLE sys_collection_fields (id VARCHAR, project_id VARCHAR, collection VARCHAR, name VARCHAR, type VARCHAR, required BIGINT, unique_flag BIGINT, default_json VARCHAR, options_json VARCHAR, hidden BIGINT, readonly BIGINT, order_index BIGINT, created_at TIMESTAMP, updated_at TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	r := NewRepository(db, nil)
	now := time.Now()
	r.now = func() time.Time { return now }
	return r, db, &now
}

// 首次 miss 之后，第二次 miss 必须由缓存回答：把表删掉，若再查库会得到「不可用」而不是 ErrNotFound。
func TestRepositoryNegativeCacheServesMissWithoutQuery(t *testing.T) {
	r, db, now := newCacheTestRepository(t)
	ctx := context.Background()
	if _, err := r.Get(ctx, "p1", "docs"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("first get err = %v, want ErrNotFound", err)
	}
	if _, err := db.Exec(`DROP TABLE sys_collections`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, "p1", "docs"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cached miss err = %v, want ErrNotFound (no DB query)", err)
	}
	*now = now.Add(missTTL + time.Second) // 超过 missTTL 后必须重新查库
	if _, err := r.Get(ctx, "p1", "docs"); errors.Is(err, ErrNotFound) || err == nil {
		t.Fatalf("expired negative entry should hit the DB again, err = %v", err)
	}
}

func TestRepositoryNegativeCacheInvalidatedByPutAndDelete(t *testing.T) {
	r, _, _ := newCacheTestRepository(t)
	ctx := context.Background()
	if _, err := r.Get(ctx, "p1", "docs"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("seed miss err = %v", err)
	}
	if err := r.Put(ctx, Collection{ProjectID: "p1", Name: "docs", Fields: []Field{{Name: "title", Type: "text"}}}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(ctx, "p1", "docs")
	if err != nil || got == nil || len(got.Fields) != 1 {
		t.Fatalf("get after put = %#v err=%v (negative entry must be invalidated by Put)", got, err)
	}
	if err := r.Delete(ctx, "p1", "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, "p1", "docs"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete err = %v, want ErrNotFound", err)
	}
}

// 集合名来自请求路径：随机名探测不得把缓存撑过上限，且过期项会在满时被回收。
func TestRepositoryNegativeCacheIsBounded(t *testing.T) {
	r, _, now := newCacheTestRepository(t)
	ctx := context.Background()
	for i := 0; i < maxCachedSchemas+200; i++ {
		_, _ = r.Get(ctx, "p1", "probe"+strconv.Itoa(i))
		r.mu.Lock()
		n := len(r.cache)
		r.mu.Unlock()
		if n > maxCachedSchemas {
			t.Fatalf("cache grew to %d entries, cap is %d", n, maxCachedSchemas)
		}
	}
	// 满且未过期时新探测不入缓存（退化为每次查库，行为仍正确）。
	if _, err := r.Get(ctx, "p1", "fresh-name"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("uncached miss err = %v, want ErrNotFound", err)
	}
	// 时间走过 missTTL 后，满缓存里的过期项被回收，新探测可以再次入缓存。
	*now = now.Add(missTTL + time.Second)
	_, _ = r.Get(ctx, "p1", "after-expiry")
	r.mu.Lock()
	n := len(r.cache)
	r.mu.Unlock()
	if n >= maxCachedSchemas {
		t.Fatalf("expired entries were not reclaimed, cache = %d", n)
	}
}
