// 文件说明：store_test.go — internal/ratelimit 的令牌桶存储单元测试
//
// 用法
//
//	go test ./internal/ratelimit -run 'TestStore'
package ratelimit

import (
	"testing"
	"time"
)

func TestStoreTakeAllowsWithinCapacity(t *testing.T) {
	now := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return now })

	for i := 0; i < 5; i++ {
		if retry := store.Take("k", 5, 5); retry != 0 {
			t.Fatalf("call %d: want allowed, got retry %v", i, retry)
		}
	}
	if retry := store.Take("k", 5, 5); retry == 0 {
		t.Fatal("6th call: want limited")
	}
}

func TestStoreTakeRefillsOverTime(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return current })

	// 容量 2、每秒补 2 个：耗尽后过 1 秒应恢复 2 个。
	for i := 0; i < 2; i++ {
		store.Take("k", 2, 2)
	}
	if retry := store.Take("k", 2, 2); retry == 0 {
		t.Fatal("want limited after exhausting bucket")
	}
	current = current.Add(time.Second)
	for i := 0; i < 2; i++ {
		if retry := store.Take("k", 2, 2); retry != 0 {
			t.Fatalf("after refill call %d: want allowed, got %v", i, retry)
		}
	}
}

func TestStoreTakeRetryHint(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return current })

	// 容量 1、每秒补 1 个：第 2 次调用需要等约 1 秒。
	store.Take("k", 1, 1)
	retry := store.Take("k", 1, 1)
	if retry < 900*time.Millisecond || retry > 1100*time.Millisecond {
		t.Fatalf("retry hint = %v, want ~1s", retry)
	}
}

func TestStoreTakeManyAtomic(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return current })

	// 秒桶容量 2、分钟桶容量 1：第 2 次调用分钟桶拒绝，秒桶不能被扣减。
	items := []TakeItem{
		{Key: "s", Capacity: 2, RefillPerSecond: 2},
		{Key: "m", Capacity: 1, RefillPerSecond: 1.0 / 60},
	}
	if retry := store.TakeMany(items...); retry != 0 {
		t.Fatalf("first call: want allowed, got %v", retry)
	}
	if retry := store.TakeMany(items...); retry == 0 {
		t.Fatal("second call: want limited by minute bucket")
	}
	// 分钟桶等待时间应远大于秒桶。
	current = current.Add(time.Second)
	if retry := store.TakeMany(items...); retry == 0 {
		t.Fatal("third call: minute bucket still empty, want limited")
	}
}

func TestStoreTakeManyRetryIsMaxWait(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return current })

	store.TakeMany(TakeItem{Key: "s", Capacity: 1, RefillPerSecond: 10}, TakeItem{Key: "m", Capacity: 1, RefillPerSecond: 1.0 / 60})
	retry := store.TakeMany(TakeItem{Key: "s", Capacity: 1, RefillPerSecond: 10}, TakeItem{Key: "m", Capacity: 1, RefillPerSecond: 1.0 / 60})
	if retry < 50*time.Second {
		t.Fatalf("retry = %v, want max of two windows (~60s)", retry)
	}
}

func TestStoreFailOpenOnMaxBuckets(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(2, func() time.Time { return current })

	if retry := store.Take("a", 1, 1); retry != 0 {
		t.Fatal("bucket a should be created")
	}
	if retry := store.Take("b", 1, 1); retry != 0 {
		t.Fatal("bucket b should be created")
	}
	// 第 3 个桶触顶：fail-open 放行并计数。
	if retry := store.Take("c", 1, 1); retry != 0 {
		t.Fatalf("overflow should fail-open, got %v", retry)
	}
	if got := store.Overflow(); got != 1 {
		t.Fatalf("overflow = %d, want 1", got)
	}
}

func TestStoreSweepIdleBuckets(t *testing.T) {
	current := time.Unix(0, 0)
	store := NewStore(0, func() time.Time { return current })

	store.Take("a", 1, 1)
	if store.Len() != 1 {
		t.Fatalf("len = %d, want 1", store.Len())
	}
	// 触发周期性清理：每 256 次调用扫一次。
	current = current.Add(bucketIdleTTL + time.Second)
	for i := 0; i < 256; i++ {
		store.Take("b", 1000000, 1000000)
	}
	if store.Len() != 1 {
		t.Fatalf("idle bucket should be swept, len = %d", store.Len())
	}
}

func TestStoreConcurrency(t *testing.T) {
	store := NewStore(0, time.Now)
	done := make(chan struct{})
	for w := 0; w < 8; w++ {
		go func() {
			for i := 0; i < 500; i++ {
				store.Take("shared", 1000000, 1000000)
			}
			done <- struct{}{}
		}()
	}
	for w := 0; w < 8; w++ {
		<-done
	}
}
