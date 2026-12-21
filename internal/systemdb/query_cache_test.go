// 文件说明：query_cache_test.go — queryCache 的 Delete 与「在途查询不回写旧值」保护
//
// 用法
//
//	go test ./internal/systemdb -run 'TestQueryCache'
//
// 主要符号
//
//	TestQueryCacheDeleteForcesReload
//	TestQueryCacheDeleteDuringInflightDoesNotRepopulate
//	TestQueryCacheIsBounded

package systemdb

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestQueryCacheDeleteForcesReload(t *testing.T) {
	c := newQueryCache[int](time.Minute)
	calls := 0
	load := func() (int, error) { calls++; return calls, nil }
	if v, _ := c.Do("k", load); v != 1 {
		t.Fatalf("first load = %d", v)
	}
	if v, _ := c.Do("k", load); v != 1 || calls != 1 {
		t.Fatalf("second call should hit cache: v=%d calls=%d", v, calls)
	}
	c.Delete("k")
	if v, _ := c.Do("k", load); v != 2 || calls != 2 {
		t.Fatalf("after Delete must reload: v=%d calls=%d", v, calls)
	}
}

// Delete 发生在一次查询的进行中：该查询返回的（可能是写入前的）旧值不得写回缓存。
func TestQueryCacheDeleteDuringInflightDoesNotRepopulate(t *testing.T) {
	c := newQueryCache[string](time.Minute)
	started, release := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = c.Do("k", func() (string, error) {
			close(started)
			<-release
			return "stale", nil
		})
	}()
	<-started
	c.Delete("k")
	close(release)
	wg.Wait()
	got, _ := c.Do("k", func() (string, error) { return "fresh", nil })
	if got != "fresh" {
		t.Fatalf("stale in-flight result repopulated the cache: got %q", got)
	}
}

// key 可能来自请求路径：缓存条目数有上限，满且未过期时新 key 不入缓存，过期项会被回收。
func TestQueryCacheIsBounded(t *testing.T) {
	c := newQueryCache[int](time.Hour)
	for i := 0; i < maxQueryCacheItems+100; i++ {
		_, _ = c.Do(strconv.Itoa(i), func() (int, error) { return i, nil })
	}
	if n := len(c.items); n > maxQueryCacheItems {
		t.Fatalf("cache grew to %d, cap %d", n, maxQueryCacheItems)
	}
	calls := 0
	for i := 0; i < 2; i++ { // 超出上限的 key 每次都回源，但结果正确
		v, err := c.Do("overflow", func() (int, error) { calls++; return 7, nil })
		if err != nil || v != 7 {
			t.Fatalf("overflow key = %d, %v", v, err)
		}
	}
	if calls != 2 {
		t.Fatalf("overflow key should not be cached, calls = %d", calls)
	}
	for k, it := range c.items { // 全部置为过期：满时的下一次写入应当回收它们
		it.expiresAt = time.Now().Add(-time.Second)
		c.items[k] = it
	}
	_, _ = c.Do("after-expiry", func() (int, error) { return 1, nil })
	if n := len(c.items); n != 1 {
		t.Fatalf("expired entries were not reclaimed, cache = %d", n)
	}
}
