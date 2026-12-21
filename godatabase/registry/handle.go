// 文件说明：handle.go — godatabase/registry 中 Handle、Lease 等符号的实现
//
// 用法
//
//	type Handle struct{…}  // Handle 持有某个 logical database 唯一的 *sql.DB 及其运行时状态
//	type Lease struct{…}  // Lease 是调用方持有的一次数据库访问租约
//	同包调用：newHandle() → registry.go
//
// 调用架构
//
//	[上游] tools/godb-cli, godatabase/kv, internal/agentbridge, internal/api 等 7 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] godatabase/registry/handle.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] coverage_test.go, evictor.go, registry.go, registry_test.go
//	[关键引用] Handle ← registry.go；newHandle ← registry.go；Lease ← coverage_test.go, registry.go
//
// 主要符号
//
//	type handleState uint32
//	const stateReady / stateClosing / stateClosed
//	type Handle struct{…}
//	newHandle(db godatabase.Spec, conn *sql.DB) *Handle
//	(h *Handle) notifyIdle()
//	(h *Handle) waitIdle(ctx context.Context) bool
//	(h *Handle) touch()
//	(h *Handle) isReady() bool
//	... 另有 12 个顶层符号

package registry

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linkxzhou/SimpleBase/godatabase"
)

// handleState 是 Handle 的内部生命周期状态。
type handleState uint32

const (
	stateReady handleState = iota
	stateClosing
	stateClosed
)

// Handle 持有某个 logical database 唯一的 *sql.DB 及其运行时状态。
type Handle struct {
	Database godatabase.Spec

	conn *sql.DB

	state     atomic.Uint32
	active    atomic.Int64
	lastUsed  atomic.Int64 // UnixNano
	closeOnce sync.Once

	// P6：active 归零时关闭 idleCh 通知等待方，替代 Remove/Shutdown 的
	// 50ms 轮询。首次归零前为 nil。idleMu 保护注册/发布的交错（B1：旧的
	// 原子指针方案在 Release 置 nil 与等待者重读之间存在 nil 解引用窗口，
	// 且多等待者互相覆盖 channel 会导致通知丢失）。
	idleMu sync.Mutex
	idleCh chan struct{}

	// onWrite 在写成功后回调（CatalogSyncer.MarkDirty 等）；只读 Query 不触发。
	onWrite func(ctx context.Context, h *Handle) error
	// beforeClose 在关闭连接前回调（Flush catalog 等）。
	beforeClose func(ctx context.Context, h *Handle) error
}

func newHandle(db godatabase.Spec, conn *sql.DB) *Handle {
	h := &Handle{
		Database: db,
		conn:     conn,
	}
	h.state.Store(uint32(stateReady))
	h.touch()
	return h
}

// notifyIdle 在 active 变为 0 时（且仅一次）发布空闲通知；幂等。
func (h *Handle) notifyIdle() {
	h.idleMu.Lock()
	defer h.idleMu.Unlock()
	if h.idleCh != nil {
		close(h.idleCh)
		h.idleCh = nil
	}
}

// waitIdle 等待活跃引用清零（P6：事件通知，替代轮询）；受 ctx 控制。
// 多个等待者共享同一 channel；被唤醒后重新检查 active（可能已被再次租用）。
func (h *Handle) waitIdle(ctx context.Context) bool {
	for {
		h.idleMu.Lock()
		if h.active.Load() == 0 {
			h.idleMu.Unlock()
			return true
		}
		if h.idleCh == nil {
			h.idleCh = make(chan struct{})
		}
		ch := h.idleCh
		h.idleMu.Unlock()
		select {
		case <-ch:
			continue
		case <-ctx.Done():
			return false
		}
	}
}

func (h *Handle) touch() {
	h.lastUsed.Store(time.Now().UnixNano())
}

func (h *Handle) isReady() bool {
	return handleState(h.state.Load()) == stateReady
}

// LastUsed 返回最后一次被访问的时间。
func (h *Handle) LastUsed() time.Time {
	return time.Unix(0, h.lastUsed.Load())
}

// Conn 返回底层 *sql.DB（供同步器 / 管理面使用）。
func (h *Handle) Conn() *sql.DB {
	return h.conn
}

// notifyWrite 在写成功后回调 onWrite（CatalogSyncer.MarkDirty 等）。
func (h *Handle) notifyWrite(ctx context.Context) {
	h.touch()
	if h.onWrite != nil {
		_ = h.onWrite(ctx, h)
	}
}

// NotifyWrite 通知本 handle 上发生了一次外部写提交（不走 Execute/Batch 的
// 路径，例如 kv 包自管事务），触发与 Execute/Batch 相同的 onWrite 回调。
func (h *Handle) NotifyWrite(ctx context.Context) {
	h.notifyWrite(ctx)
}

// Query 委托给 internal/database.Query。
func (h *Handle) Query(ctx context.Context, stmt godatabase.Statement, maxRows int) (godatabase.QueryResult, error) {
	return godatabase.Query(ctx, h.conn, stmt, maxRows)
}

// Execute 委托给 internal/database.Execute，成功后触发 onWrite。
func (h *Handle) Execute(ctx context.Context, stmt godatabase.Statement) (godatabase.QueryResult, error) {
	var res godatabase.QueryResult
	err := retryConflict(ctx, func() (e error) {
		res, e = godatabase.Execute(ctx, h.conn, stmt)
		return e
	})
	if err != nil {
		return res, err
	}
	h.notifyWrite(ctx)
	return res, nil
}

// Batch 委托给 internal/database.Batch，成功后触发 onWrite。
func (h *Handle) Batch(ctx context.Context, stmts []godatabase.Statement, transactional bool) ([]godatabase.QueryResult, error) {
	var res []godatabase.QueryResult
	err := runBatch(ctx, transactional, func() (e error) {
		res, e = godatabase.Batch(ctx, h.conn, stmts, transactional)
		return e
	})
	if err != nil {
		return res, err
	}
	h.notifyWrite(ctx)
	return res, nil
}

// closeLocked 关闭底层连接，只执行一次。调用方必须已将 state 置为 closing/closed
// 且确认不会再有新的 Acquire 命中该 handle。
// §3.6：beforeClose（Flush catalog）失败必须传播给调用方——静默吞掉会让
// 缓存淘汰继续删除本地目录，放大未同步损失。连接仍会关闭，错误如实返回。
func (h *Handle) closeLocked() error {
	var err error
	h.closeOnce.Do(func() {
		h.state.Store(uint32(stateClosed))
		if h.beforeClose != nil {
			err = h.beforeClose(context.Background(), h)
		}
		if cerr := h.conn.Close(); err == nil {
			err = cerr
		}
	})
	return err
}

// closeNoFlushLocked 关闭连接但跳过 beforeClose 回调（失租路径：
// multi-instance-consistency-plan §4.6 要求失租后 Close 不发起任何 PUT）。
func (h *Handle) closeNoFlushLocked() error {
	var err error
	h.closeOnce.Do(func() {
		h.state.Store(uint32(stateClosed))
		err = h.conn.Close()
	})
	return err
}

// Lease 是调用方持有的一次数据库访问租约。使用完毕必须调用 Release。
type Lease struct {
	Handle *Handle

	released atomic.Bool
	release  func()
}

// Release 释放本次租约。幂等：多次调用只生效一次。
func (l *Lease) Release() {
	if l == nil {
		return
	}
	if l.released.CompareAndSwap(false, true) {
		l.release()
	}
}

// conflictRetries 是冲突后最多重放的次数（总尝试 = 1 + conflictRetries）。
const conflictRetries = 4

// retryConflict 在 DuckDB 乐观并发冲突上有限次重放：冲突表示提交失败、语句未生效，重放安全。
func retryConflict(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 0; ; attempt++ {
		err = fn()
		if err == nil || !godatabase.IsTransactionConflict(err) {
			return err
		}
		if attempt >= conflictRetries {
			return asWriteConflict(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 5 * time.Millisecond):
		}
	}
}

// asWriteConflict 把乐观并发冲突转成 ErrWriteConflict（HTTP 409），其余错误原样返回。
func asWriteConflict(err error) error {
	if err != nil && godatabase.IsTransactionConflict(err) {
		return fmt.Errorf("%w: %v", godatabase.ErrWriteConflict, err)
	}
	return err
}

// runBatch 只对事务批处理重放：事务冲突意味着整批已回滚，重放安全。
// 非事务批处理在第 N 条失败时前 N-1 条已各自提交（见 godatabase.batchIndependent），
// 整批重放会把它们再执行一遍，所以只做错误归类、不重放。
func runBatch(ctx context.Context, transactional bool, fn func() error) error {
	if transactional {
		return retryConflict(ctx, fn)
	}
	return asWriteConflict(fn())
}
