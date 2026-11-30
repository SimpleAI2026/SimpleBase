// 文件说明：store.go — internal/ratelimit 中令牌桶存储 Store 的实现
//
// 用法
//
//	store := ratelimit.NewStore(maxBuckets, nil)            // maxBuckets <= 0 使用默认上限
//	retry, ok := store.Take(key, capacity, refillPerSecond) // ok=false 时 retry 为建议等待时长
//
// 调用架构
//
//	[上游] internal/api（路径规则限流与 API 限频中间件）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/ratelimit/store.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] service.go, store_test.go
//	[关键引用] Take ← service.go
//
// 主要符号
//
//	type Store struct{…}
//	type bucket struct{…}
//	type TakeItem struct{…}
//	func NewStore(maxBuckets int, now func() time.Time) *Store
//	(s *Store) Take(key string, capacity, refillPerSecond float64) time.Duration
//	(s *Store) TakeMany(items ...TakeItem) time.Duration
//	(s *Store) Overflow() uint64
//	(s *Store) Len() int

// Package ratelimit 提供统一的令牌桶限频：内存桶存储（Store）与
// 「API × 调用令牌」双窗口限频服务（Service）。只依赖标准库，
// 不引用 config / systemdb / api，由上层注入配置与规则加载器。
package ratelimit

import (
	"math"
	"sync"
	"time"
)

// bucketIdleTTL 是桶的不活跃回收时间：超过该时长没有访问的桶会被清理。
const bucketIdleTTL = 10 * time.Minute

// DefaultMaxBuckets 是未配置 max_buckets 时的桶数上限（与 config 默认值一致）。
const DefaultMaxBuckets = 100000

// bucket 是单个令牌桶：tokens 为当前令牌数，last 为上次补充时间，seen 为最后访问时间。
type bucket struct {
	tokens float64
	last   time.Time
	seen   time.Time
}

// Store 是并发安全的令牌桶存储。所有限频维度共用一个 Store，
// 由 maxBuckets 统一约束内存：触顶时先清理空闲桶，仍然触顶则 fail-open 放行并计数。
type Store struct {
	mu         sync.Mutex
	buckets    map[string]*bucket
	maxBuckets int
	calls      uint64
	// overflow 记录 max_buckets 触顶后的 fail-open 放行次数。
	overflow uint64
	now      func() time.Time
}

// NewStore 创建桶存储；maxBuckets <= 0 表示使用 DefaultMaxBuckets，now 为 nil 时取 time.Now。
func NewStore(maxBuckets int, now func() time.Time) *Store {
	if maxBuckets <= 0 {
		maxBuckets = DefaultMaxBuckets
	}
	if now == nil {
		now = time.Now
	}
	return &Store{buckets: map[string]*bucket{}, maxBuckets: maxBuckets, now: now}
}

// TakeItem 是 TakeMany 的一个桶描述。
type TakeItem struct {
	Key             string
	Capacity        float64
	RefillPerSecond float64
}

// Take 从 key 对应的桶取一个令牌。容量为 capacity，按 refillPerSecond 匀速补充。
// 返回 0 表示放行；否则返回建议等待时长（向上取整到毫秒，至少 1ms）。
func (s *Store) Take(key string, capacity, refillPerSecond float64) time.Duration {
	return s.TakeMany(TakeItem{Key: key, Capacity: capacity, RefillPerSecond: refillPerSecond})
}

// TakeMany 原子地从多个桶各取一个令牌：只有全部桶都有额度时才同时扣减，
// 否则一个都不扣，并返回各桶等待时间的最大值。用于「每秒 + 每分钟」双窗口判定，
// 避免秒桶被扣而分钟桶拒绝造成额度泄漏。items 的 Key 必须互不相同。
func (s *Store) TakeMany(items ...TakeItem) time.Duration {
	if len(items) == 0 {
		return 0
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls%256 == 0 {
		s.sweepLocked(now)
	}
	buckets := make([]*bucket, 0, len(items))
	allowed := true
	for _, item := range items {
		capacity := item.Capacity
		if capacity <= 0 {
			capacity = 1
		}
		rate := item.RefillPerSecond
		if rate <= 0 {
			rate = capacity
		}
		b := s.buckets[item.Key]
		if b == nil {
			if !s.reserveLocked(now) {
				// 桶数触顶：fail-open 放行，不扣任何桶。
				return 0
			}
			b = &bucket{tokens: capacity, last: now}
			s.buckets[item.Key] = b
		}
		b.tokens = math.Min(capacity, b.tokens+now.Sub(b.last).Seconds()*rate)
		b.last = now
		b.seen = now
		buckets = append(buckets, b)
		if b.tokens < 1 {
			allowed = false
		}
	}
	if allowed {
		for _, b := range buckets {
			b.tokens--
		}
		return 0
	}
	// 被拒绝时不扣减；等待时间 = 补足 1 个令牌所需时间的最大值。
	wait := 0.0
	for i, item := range items {
		rate := item.RefillPerSecond
		if rate <= 0 {
			rate = item.Capacity
		}
		b := buckets[i]
		if b.tokens >= 1 {
			continue
		}
		if w := (1 - b.tokens) / rate; w > wait {
			wait = w
		}
	}
	if wait <= 0 {
		wait = 0.001
	}
	return time.Duration(math.Ceil(wait*1000) * float64(time.Millisecond))
}

// reserveLocked 确认还能新建桶：先清理空闲桶，仍然触顶则计入 overflow 并返回 false。
func (s *Store) reserveLocked(now time.Time) bool {
	if len(s.buckets) < s.maxBuckets {
		return true
	}
	s.sweepLocked(now)
	if len(s.buckets) < s.maxBuckets {
		return true
	}
	s.overflow++
	return false
}

// sweepLocked 删除超过 bucketIdleTTL 桶没有访问的桶。
func (s *Store) sweepLocked(now time.Time) {
	for k, b := range s.buckets {
		if now.Sub(b.seen) > bucketIdleTTL {
			delete(s.buckets, k)
		}
	}
}

// Overflow 返回桶数触顶后的 fail-open 放行次数。
func (s *Store) Overflow() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overflow
}

// Len 返回当前桶数量（测试与诊断用）。
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buckets)
}
