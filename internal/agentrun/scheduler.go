// 文件说明：scheduler.go — 进程内 run 调度：按助手的并发上限排队（每助手 FIFO）
//
// 用法
//
//	release, ok := svc.scheduler.TryAcquire(agentID, limit)     // 有空位：立即占用
//	release, err := svc.scheduler.Acquire(ctx, agentID, limit)   // 已满：排队直到出队 / 超时 / 停机
//
// 调用架构
//
//	[上游] internal/agentrun/run.go（StartDirectRun / ExecuteRun / CancelRun）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/scheduler.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] service.go, run.go
//
// 主要符号
//
//	var ErrQueueTimeout
//	type runScheduler struct{…}
//	func newRunScheduler() *runScheduler
//	func (s *runScheduler) TryAcquire(agentID string, limit int) (func(), bool)
//	func (s *runScheduler) Acquire(ctx context.Context, agentID string, limit int) (func(), error)
//	func (s *runScheduler) Shutdown()
//
// 单写实例不引入数据库抢占：槽位只在进程内分配，排队中的 run 落 queued 行，
// 重启后由 Converge 收敛。槽位上限来自助手护栏（guardrails.max_concurrency），
// 零值按默认 3 处理。

package agentrun

import (
	"context"
	"errors"
	"sync"
)

// ErrQueueTimeout 表示排队等待超过 agent.acp.queue_timeout。
var ErrQueueTimeout = errors.New("agent run queue timeout")

// defaultMaxConcurrency 是助手未配置并发上限时的默认值。
const defaultMaxConcurrency = 3

// runScheduler 按助手维度统计占用与排队。零值不可用，经 newRunScheduler 构造。
type runScheduler struct {
	mu      sync.Mutex
	active  map[string]int
	waiters map[string][]*schedulerWaiter
	closed  bool
}

// schedulerWaiter 是一个排队等待者；ready 关闭时要么拿到槽位，要么带 err 失败。
type schedulerWaiter struct {
	ready   chan struct{}
	err     error
	granted bool
}

func newRunScheduler() *runScheduler {
	return &runScheduler{active: map[string]int{}, waiters: map[string][]*schedulerWaiter{}}
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultMaxConcurrency
	}
	return limit
}

// TryAcquire 在有空位时立即占用并返回释放函数；已满或已停机时返回 ok=false。
func (s *runScheduler) TryAcquire(agentID string, limit int) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.active[agentID] >= normalizeLimit(limit) {
		return nil, false
	}
	s.active[agentID]++
	return s.releaser(agentID, limit), true
}

// Acquire 占用一个槽位：立即可得时直接返回；否则按 FIFO 排队，直到出队、
// ctx 取消或停机。返回的释放函数幂等。
func (s *runScheduler) Acquire(ctx context.Context, agentID string, limit int) (func(), error) {
	if release, ok := s.TryAcquire(agentID, limit); ok {
		return release, nil
	}
	w := &schedulerWaiter{ready: make(chan struct{})}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrStopping
	}
	s.waiters[agentID] = append(s.waiters[agentID], w)
	s.mu.Unlock()

	select {
	case <-w.ready:
		s.mu.Lock()
		err, granted := w.err, w.granted
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if !granted {
			return nil, ErrStopping
		}
		return s.releaser(agentID, limit), nil
	case <-ctx.Done():
		s.mu.Lock()
		granted := w.granted
		if !granted {
			s.removeWaiter(agentID, w)
		}
		s.mu.Unlock()
		if granted {
			// 槽位已发放但调用方已放弃：立即归还，避免占着名额不执行。
			s.release(agentID, limit)
		}
		return nil, ctx.Err()
	}
}

// Shutdown 拒绝新的占用并让全部等待者立刻失败（ErrStopping）。
func (s *runScheduler) Shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for agentID, queue := range s.waiters {
		for _, w := range queue {
			if w.granted {
				continue
			}
			w.err = ErrStopping
			close(w.ready)
		}
		delete(s.waiters, agentID)
	}
}

// releaser 返回幂等的释放函数。
func (s *runScheduler) releaser(agentID string, limit int) func() {
	var once sync.Once
	return func() { once.Do(func() { s.release(agentID, limit) }) }
}

// release 归还一个槽位，并按 FIFO 把空位发给等待者。
func (s *runScheduler) release(agentID string, limit int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[agentID] > 0 {
		s.active[agentID]--
	}
	s.grant(agentID, limit)
}

// grant 在有空位时依次发放给等待者（调用方必须持有 s.mu）。
func (s *runScheduler) grant(agentID string, limit int) {
	queue := s.waiters[agentID]
	for s.active[agentID] < normalizeLimit(limit) && len(queue) > 0 {
		w := queue[0]
		queue = queue[1:]
		if w.granted {
			continue
		}
		w.granted = true
		s.active[agentID]++
		close(w.ready)
	}
	if len(queue) == 0 {
		delete(s.waiters, agentID)
		return
	}
	s.waiters[agentID] = queue
}

// removeWaiter 把等待者从队列里摘掉（调用方必须持有 s.mu）。
func (s *runScheduler) removeWaiter(agentID string, w *schedulerWaiter) {
	queue := s.waiters[agentID]
	for i, item := range queue {
		if item == w {
			s.waiters[agentID] = append(queue[:i], queue[i+1:]...)
			return
		}
	}
}
