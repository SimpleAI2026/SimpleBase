// 文件说明：query_cache.go — 进程内短 TTL 缓存 + per-key 单飞（perf §1 P1-D）
//
// 用法
//
//	type queryCacheItem（包内使用）
//	type queryCall（包内使用）
//	同包调用：Do() → metrics.go；queryCache → store.go；newQueryCache() → store.go
//
// 调用架构
//
//	[上游] godatabase/bench, internal/agentbridge, internal/api 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/systemdb/query_cache.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] agents.go, async_flush.go, bootstrap.go, cron_jobs.go 等 22 个
//	[关键引用] Do() ← metrics.go
//
// 主要符号
//
//	type queryCacheItem[T any] struct
//	type queryCall[T any] struct
//	type queryCache[T any] struct
//	newQueryCache[T any](ttl time.Duration) *queryCache[T]
//	(c *queryCache[T]) Do(key string, fn func() (T, error)) (T, error)

package systemdb

import (
	"sync"
	"time"
)

// maxQueryCacheItems 限制单个缓存的条目数：部分 key 含请求路径里的集合名，不设上限会被随机名撑大内存。
const maxQueryCacheItems = 4096

type queryCacheItem[T any] struct {
	value     T
	expiresAt time.Time
}

type queryCall[T any] struct {
	done  chan struct{}
	value T
	err   error
}

// queryCache 按 key 缓存 fn 结果；同 key 并发调用只执行一次（单飞）。
// fn 出错不缓存。零值不可用，需 NewQueryCache 构造。
type queryCache[T any] struct {
	mu       sync.Mutex
	ttl      time.Duration
	items    map[string]queryCacheItem[T]
	inflight map[string]*queryCall[T]
	gen      uint64
}

func newQueryCache[T any](ttl time.Duration) *queryCache[T] {
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	return &queryCache[T]{
		ttl:      ttl,
		items:    map[string]queryCacheItem[T]{},
		inflight: map[string]*queryCall[T]{},
	}
}

// Do 返回 key 的缓存值；未命中/过期时执行 fn（同 key 并发只执行一次）。
func (c *queryCache[T]) Do(key string, fn func() (T, error)) (T, error) {
	now := time.Now()
	c.mu.Lock()
	if it, ok := c.items[key]; ok && now.Before(it.expiresAt) {
		c.mu.Unlock()
		return it.value, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.value, call.err
	}
	call := &queryCall[T]{done: make(chan struct{})}
	c.inflight[key] = call
	startGen := c.gen
	c.mu.Unlock()

	call.value, call.err = fn()
	close(call.done)

	c.mu.Lock()
	delete(c.inflight, key)
	if call.err == nil && c.gen == startGen {
		c.storeLocked(key, call.value)
	}
	c.mu.Unlock()
	return call.value, call.err
}

// Delete 使 key 失效；在途查询的结果不再回写缓存（gen 保护）。
func (c *queryCache[T]) Delete(key string) {
	c.mu.Lock()
	c.gen++
	delete(c.items, key)
	c.mu.Unlock()
}

// storeLocked 写入缓存项；已满时先清过期项，仍满则不缓存（退化为每次回源，行为不变）。调用方须持有 c.mu。
func (c *queryCache[T]) storeLocked(key string, value T) {
	now := time.Now()
	if _, exists := c.items[key]; !exists && len(c.items) >= maxQueryCacheItems {
		for k, it := range c.items {
			if !now.Before(it.expiresAt) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= maxQueryCacheItems {
			return
		}
	}
	c.items[key] = queryCacheItem[T]{value: value, expiresAt: now.Add(c.ttl)}
}
