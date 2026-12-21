// 文件说明：property_test.go — 缓存目录 LRU、容量与句柄关闭属性测试
//
// 用法：GOWORK=off go test -race ./cache；深套件加 -tags=proptest_deep。
package cache

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase/internal/testutil/proptest"
)

type propertyRegistry struct {
	used map[string]time.Time
}

func (r *propertyRegistry) IsActive(string) bool { return false }
func (r *propertyRegistry) LastUsedOf(id string) (time.Time, bool) {
	used, ok := r.used[id]
	return used, ok
}

type propertyCloser struct {
	calls map[string]int
}

func (c *propertyCloser) CloseDatabase(_ context.Context, id string) error {
	c.calls[id]++
	return nil
}

func TestCacheCapacityProperties(t *testing.T) {
	proptest.Check(t, 0, 0, func(t *testing.T, r *proptest.Rand) bool {
		root := filepath.Join(t.TempDir(), "cache")
		registry := &propertyRegistry{used: map[string]time.Time{}}
		closer := &propertyCloser{calls: map[string]int{}}
		manager, err := NewManager(Options{
			Root: root, MaxBytes: 64, MaxDatabases: 4, Registry: registry, Closer: closer,
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			id := fmt.Sprintf("p%07d", i)
			dir := filepath.Join(root, "projects", id)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			size := r.Intn(16) + 1
			if err := os.WriteFile(filepath.Join(dir, "payload"), make([]byte, size), 0o600); err != nil {
				t.Fatal(err)
			}
			registry.used[id] = time.Unix(int64(i+1), 0)
		}
		if err := manager.EnsureCapacity(context.Background(), 1); err != nil {
			t.Logf("EnsureCapacity: %v", err)
			return false
		}
		usage, err := manager.Usage(context.Background())
		if err != nil || usage.TotalBytes > 64 || usage.DatabaseDirs > 4 {
			t.Logf("容量越界: %+v err=%v", usage, err)
			return false
		}
		for id, calls := range closer.calls {
			if calls != 1 {
				t.Logf("%s 被关闭 %d 次", id, calls)
				return false
			}
			if _, err := os.Stat(filepath.Join(root, "projects", id)); !os.IsNotExist(err) {
				t.Logf("已关闭句柄的目录未淘汰: %s", id)
				return false
			}
		}
		if _, err := os.Stat(filepath.Join(root, "projects", "p0000007")); err != nil {
			t.Logf("最近使用项目被误淘汰: %v", err)
			return false
		}
		return true
	})
}
