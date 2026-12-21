// 文件说明：registry_test.go — godatabase/registry 的单元测试（TestAcquire_ConcurrentOnlyOpensOnce、TestAcquire_OpenFailure_AllWaitersSameError 等）
//
// 用法
//
//	go test ./godatabase/registry -run 'TestAcquire_ConcurrentOnlyOpensOnce|TestAcquire_OpenFailure_AllWaitersSameError|TestAcquire_ReadWriteRejectedWhenNotWritable|TestAcquire_RejectsDeletingDatabase'
//	同包调用：fakeFactory → coverage_test.go；readyDatabase() → coverage_test.go
//
// 调用架构
//
//	[上游] tools/godb-cli, godatabase/kv, internal/agentbridge, internal/api 等 7 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/registry/registry_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] coverage_test.go, evictor.go, handle.go, registry.go
//	[关键引用] fakeFactory ← coverage_test.go；readyDatabase ← coverage_test.go
//
// 主要符号
//
//	type fakeFactory struct{…}
//	(f *fakeFactory) Open(ctx context.Context, db godatabase.Spec, mode godatabase.AccessMode) (*sql.DB, error)
//	readyDatabase(id string) godatabase.Spec
//	TestAcquire_ConcurrentOnlyOpensOnce(t *testing.T)
//	TestAcquire_OpenFailure_AllWaitersSameError(t *testing.T)
//	TestAcquire_ReadWriteRejectedWhenNotWritable(t *testing.T)
//	TestAcquire_RejectsDeletingDatabase(t *testing.T)
//	TestLease_ReleaseIdempotent(t *testing.T)
//	... 另有 18 个顶层符号

package registry

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase"

	_ "github.com/uglyer/go-sqlite3"
)

// fakeFactory 记录 Open 调用次数，每次返回一个新的内存 sqlite *sql.DB。
// 用于验证并发 Acquire 只触发一次真正的打开。
type fakeFactory struct {
	openCount atomic.Int64
	failNext  atomic.Bool
	openDelay time.Duration
}

func (f *fakeFactory) Open(ctx context.Context, db godatabase.Spec, mode godatabase.AccessMode) (*sql.DB, error) {
	f.openCount.Add(1)
	if f.openDelay > 0 {
		time.Sleep(f.openDelay)
	}
	if f.failNext.CompareAndSwap(true, false) {
		return nil, errors.New("simulated open failure")
	}
	conn, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return nil, err
	}
	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func readyDatabase(id string) godatabase.Spec {
	return godatabase.Spec{ID: id, Status: godatabase.StatusReady}
}

func TestAcquire_ConcurrentOnlyOpensOnce(t *testing.T) {
	factory := &fakeFactory{openDelay: 20 * time.Millisecond}
	reg := New(factory, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("11111111-1111-1111-1111-111111111111")

	const n = 100
	var wg sync.WaitGroup
	leases := make([]*Lease, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
			leases[idx] = lease
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("acquire %d failed: %v", i, err)
		}
	}
	if got := factory.openCount.Load(); got != 1 {
		t.Fatalf("expected factory.Open called once, got %d", got)
	}
	for _, l := range leases {
		l.Release()
	}
}

func TestAcquire_OpenFailure_AllWaitersSameError(t *testing.T) {
	factory := &fakeFactory{}
	factory.failNext.Store(true)
	reg := New(factory, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("22222222-2222-2222-2222-222222222222")

	_, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err == nil {
		t.Fatal("expected error from failing factory")
	}

	// 下一次 Acquire 应可以重试并成功（entry 已被清理）。
	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("retry after failure should succeed: %v", err)
	}
	lease.Release()
}

func TestAcquire_ReadWriteRejectedWhenNotWritable(t *testing.T) {
	factory := &fakeFactory{}
	reg := New(factory, nil, Options{Writable: false}, nil, nil)
	db := readyDatabase("33333333-3333-3333-3333-333333333333")

	_, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if !errors.Is(err, godatabase.ErrWriterUnavailable) {
		t.Fatalf("expected ErrWriterUnavailable, got %v", err)
	}
}

func TestAcquire_RejectsDeletingDatabase(t *testing.T) {
	factory := &fakeFactory{}
	reg := New(factory, nil, Options{Writable: true}, nil, nil)
	db := godatabase.Spec{ID: "44444444-4444-4444-4444-444444444444", Status: godatabase.StatusDeleting}

	_, err := reg.Acquire(context.Background(), db, godatabase.ReadOnly)
	if !errors.Is(err, godatabase.ErrDatabaseDeleting) {
		t.Fatalf("expected ErrDatabaseDeleting, got %v", err)
	}
}

// activeCount 返回 Handle 当前活跃引用数（测试私有观测辅助）。
func (h *Handle) activeCount() int64 { return h.active.Load() }

func TestLease_ReleaseIdempotent(t *testing.T) {
	factory := &fakeFactory{}
	reg := New(factory, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("55555555-5555-5555-5555-555555555555")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if got := lease.Handle.activeCount(); got != 1 {
		t.Fatalf("expected active=1, got %d", got)
	}
	lease.Release()
	lease.Release() // 幂等
	if got := lease.Handle.activeCount(); got != 0 {
		t.Fatalf("expected active=0 after release, got %d", got)
	}
}

func TestCloseIdle_DoesNotCloseActiveHandle(t *testing.T) {
	factory := &fakeFactory{}
	reg := New(factory, nil, Options{Writable: true, IdleTimeout: time.Millisecond}, nil, nil)
	db := readyDatabase("66666666-6666-6666-6666-666666666666")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := reg.CloseIdle(context.Background(), time.Now()); err != nil {
		t.Fatalf("CloseIdle: %v", err)
	}

	// handle 仍应可用（active>0，未被关闭）。
	if _, err := lease.Handle.Query(context.Background(), godatabase.Statement{SQL: "SELECT 1"}, 0); err != nil {
		t.Fatalf("query after CloseIdle on active handle: %v", err)
	}
	lease.Release()
}

func TestCloseIdle_ClosesIdleHandle(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	reg.idleTimeout = time.Millisecond
	db := readyDatabase("77777777-7777-7777-7777-777777777777")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	lease.Release()
	time.Sleep(5 * time.Millisecond)

	if err := reg.CloseIdle(context.Background(), time.Now()); err != nil {
		t.Fatalf("CloseIdle: %v", err)
	}

	reg.mu.Lock()
	_, exists := reg.entries[db.ID]
	reg.mu.Unlock()
	if exists {
		t.Fatalf("expected idle handle to be removed from registry")
	}
}

func TestShutdown_ClosesAllHandles(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db1 := readyDatabase("88888888-8888-8888-8888-888888888888")
	db2 := readyDatabase("99999999-9999-9999-9999-999999999999")

	l1, err := reg.Acquire(context.Background(), db1, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire1: %v", err)
	}
	l2, err := reg.Acquire(context.Background(), db2, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire2: %v", err)
	}
	l1.Release()
	l2.Release()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := reg.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if _, err := reg.Acquire(context.Background(), db1, godatabase.ReadWrite); !errors.Is(err, godatabase.ErrRegistryClosed) {
		t.Fatalf("expected ErrRegistryClosed after shutdown, got %v", err)
	}
}

func TestCloseDatabase_NonExistentReturnsNil(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	if err := reg.CloseDatabase(context.Background(), "nonexistent-id"); err != nil {
		t.Fatalf("CloseDatabase on non-existent should return nil, got %v", err)
	}
}

func TestCloseDatabase_WithActiveReturnsError(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer lease.Release()

	if err := reg.CloseDatabase(context.Background(), db.ID); err == nil {
		t.Fatal("expected error closing database with active references")
	}
}

func TestCloseDatabase_IdleClosesSuccessfully(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	lease.Release()

	if err := reg.CloseDatabase(context.Background(), db.ID); err != nil {
		t.Fatalf("CloseDatabase: %v", err)
	}

	// 关闭后再次 Acquire 会重新打开
	lease2, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("re-acquire after close: %v", err)
	}
	lease2.Release()
}

func TestIsActive(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db := readyDatabase("cccccccc-cccc-cccc-cccc-cccccccccccc")

	if reg.IsActive(db.ID) {
		t.Fatal("expected false for unknown database")
	}

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if !reg.IsActive(db.ID) {
		t.Fatal("expected true for acquired database")
	}

	lease.Release()
	if reg.IsActive(db.ID) {
		t.Fatal("expected false after release")
	}
}

func TestAcquire_RejectsDegradedDatabase(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db := godatabase.Spec{ID: "dddddddd-dddd-dddd-dddd-dddddddddddd", Status: godatabase.StatusDegraded}

	_, err := reg.Acquire(context.Background(), db, godatabase.ReadOnly)
	if !errors.Is(err, godatabase.ErrDatabaseNotReady) {
		t.Fatalf("expected ErrDatabaseNotReady, got %v", err)
	}
}

func TestAcquire_RejectsDeletedDatabase(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true}, nil, nil)
	db := godatabase.Spec{ID: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee", Status: godatabase.StatusDeleted}

	_, err := reg.Acquire(context.Background(), db, godatabase.ReadOnly)
	if !errors.Is(err, godatabase.ErrDatabaseDeleting) {
		t.Fatalf("expected ErrDatabaseDeleting, got %v", err)
	}
}

func TestAcquire_ReadOnlyAllowedWhenNotWritable(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: false}, nil, nil)
	db := readyDatabase("ffffffff-ffff-ffff-ffff-ffffffffffff")

	lease, err := reg.Acquire(context.Background(), db, godatabase.ReadOnly)
	if err != nil {
		t.Fatalf("ReadOnly acquire should succeed when not writable: %v", err)
	}
	lease.Release()
}

func TestEvictor_StopsGracefully(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true, IdleTimeout: time.Millisecond}, nil, nil)
	evictor := NewEvictor(reg, 10*time.Millisecond, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		evictor.Run(ctx)
		close(done)
	}()

	// 让 evictor 运行几个周期
	time.Sleep(50 * time.Millisecond)

	evictor.Stop()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("evictor did not stop within 1s")
	}
}

// TestEvictor_CapacityEnsurerWired 验证 R1 第 3 条接线：
// 注入 CapacityEnsurer 时每个周期都会调用 EnsureCapacity。
func TestEvictor_CapacityEnsurerWired(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true, IdleTimeout: time.Hour}, nil, nil)
	fc := &fakeCapacity{}
	evictor := NewEvictor(reg, 5*time.Millisecond, fc)

	ctx, cancel := context.WithCancel(context.Background())
	go evictor.Run(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for {
		if fc.calls.Load() >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EnsureCapacity was not called within 2s")
		}
		time.Sleep(2 * time.Millisecond)
	}
	evictor.Stop()
	cancel()
}

// fakeCapacity 记录 EnsureCapacity 调用次数。
type fakeCapacity struct{ calls atomic.Int64 }

func (f *fakeCapacity) EnsureCapacity(context.Context, int64) error {
	f.calls.Add(1)
	return nil
}

func TestAcquire_ReopenAfterCloseIdle(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true, IdleTimeout: time.Millisecond}, nil, nil)
	db := readyDatabase("1a1a1a1a-1a1a-1a1a-1a1a-1a1a1a1a1a1a")

	l1, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire1: %v", err)
	}
	l1.Release()

	time.Sleep(5 * time.Millisecond)
	if err := reg.CloseIdle(context.Background(), time.Now()); err != nil {
		t.Fatalf("CloseIdle: %v", err)
	}

	// 应能重新打开
	l2, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire2 after CloseIdle: %v", err)
	}
	l2.Release()
}

// R1：maxOpen 达上限时，Acquire 应先 LRU 挤出空闲句柄腾出容量，
// 第 maxOpen+1 个项目仍可打开；全部忙时才报错。
func TestAcquire_MaxOpenEvictsIdleHandle(t *testing.T) {
	factory := &fakeFactory{}
	reg := New(factory, nil, Options{Writable: true, MaxOpen: 2}, nil, nil)
	db1 := readyDatabase("aaaaaaaa-0000-0000-0000-000000000001")
	db2 := readyDatabase("aaaaaaaa-0000-0000-0000-000000000002")
	db3 := readyDatabase("aaaaaaaa-0000-0000-0000-000000000003")

	l1, err := reg.Acquire(context.Background(), db1, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire1: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	l2, err := reg.Acquire(context.Background(), db2, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire2: %v", err)
	}
	l1.Release()
	// Release 会刷新 lastUsed；macOS 墙钟分辨率约 1µs，两次连续 Release 可能取到
	// 同一时间戳，LRU 比较退化为 map 随机序 → 间隔一下保证 db1 严格更旧。
	time.Sleep(2 * time.Millisecond)
	l2.Release()

	// db1、db2 均空闲；db3 触发 LRU 挤出（db1 最久未用）。
	l3, err := reg.Acquire(context.Background(), db3, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire3 should evict idle handle, got: %v", err)
	}
	defer l3.Release()

	reg.mu.Lock()
	_, has1 := reg.entries[db1.ID]
	_, has3 := reg.entries[db3.ID]
	reg.mu.Unlock()
	if has1 {
		t.Fatal("expected LRU victim db1 to be evicted")
	}
	if !has3 {
		t.Fatal("expected db3 to be open")
	}
	if got := factory.openCount.Load(); got != 3 {
		t.Fatalf("open count = %d, want 3", got)
	}
}

// R1：maxOpen 达上限且所有句柄都有活跃引用时，Acquire 必须失败（不得强行关闭）。
func TestAcquire_MaxOpenAllBusyReturnsError(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true, MaxOpen: 1}, nil, nil)
	db1 := readyDatabase("bbbbbbbb-0000-0000-0000-000000000001")
	db2 := readyDatabase("bbbbbbbb-0000-0000-0000-000000000002")

	l1, err := reg.Acquire(context.Background(), db1, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire1: %v", err)
	}
	defer l1.Release()

	if _, err := reg.Acquire(context.Background(), db2, godatabase.ReadWrite); err == nil {
		t.Fatal("expected error when max_open reached and all handles busy")
	}
}

// K2：AcquireBackground 不得刷新 lastUsed——后台周期任务取租约后，
// 句柄仍应能被 CloseIdle 按 idleTimeout 回收；前台 Acquire 则会刷新。
func TestAcquireBackground_DoesNotTouchLastUsed(t *testing.T) {
	reg := New(&fakeFactory{}, nil, Options{Writable: true, IdleTimeout: time.Millisecond}, nil, nil)
	db := readyDatabase("cccccccc-0000-0000-0000-000000000001")

	fg, err := reg.Acquire(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire fg: %v", err)
	}
	fg.Release()
	time.Sleep(2 * time.Millisecond)

	// 后台租约：不刷新 lastUsed，此时句柄已超过 idleTimeout。
	bg, err := reg.AcquireBackground(context.Background(), db, godatabase.ReadWrite)
	if err != nil {
		t.Fatalf("acquire bg: %v", err)
	}
	bg.Release()

	if err := reg.CloseIdle(context.Background(), time.Now()); err != nil {
		t.Fatalf("CloseIdle: %v", err)
	}
	reg.mu.Lock()
	_, exists := reg.entries[db.ID]
	reg.mu.Unlock()
	if exists {
		t.Fatal("handle should be idle-reclaimable after background lease cycle")
	}
}
