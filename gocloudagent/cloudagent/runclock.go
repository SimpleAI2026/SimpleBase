// 文件说明：runclock.go — run 的空闲计时（无进展超时）与工具执行期间的暂停
//
// 用法
//
//	clock := newIdleClock(idle, hard, func(){ cancel(errRunIdle) })
//	clock.touch()             // 有模型输出 / 工具结果：续期
//	clock.enterTool()/exitTool() // 工具执行期间只保留硬上限
//	clock.stop()              // run 收尾
//
// 调用架构
//
//	[上游] runtime.go（startRunTimeout / consumeEvents）
//	         │ 调用本文件
//	         ▼
//	[本文件] gocloudagent/cloudagent/runclock.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//
// 主要符号
//
//	var errRunIdle
//	type idleClock struct{…}
//	newIdleClock(idle, hard time.Duration, fire func()) *idleClock

package cloudagent

import (
	"context"
	"errors"
	"sync"
	"time"
)

// errRunIdle 是空闲超时的取消原因。用 context.Cause 取它，才能把
// 「run 太久没有进展」与用户取消（context.Canceled）区分开。
var errRunIdle = errors.New("cloud agent: run idle timeout")

// defaultRunIdleTimeout 是未配置时的空闲超时（与宿主 llm.agent_run_timeout 默认同口径）。
const defaultRunIdleTimeout = 300 * time.Second

// idleClock 是 run 的空闲计时：定时器到点即触发 fire（取消 run）。
//
// 两条约束同时生效：
//   - 空闲超时：连续 idle 没有进展才触发；
//   - 硬上限：deadline 是绝对时间，工具执行期间也照样生效。
type idleClock struct {
	mu       sync.Mutex
	idle     time.Duration
	deadline time.Time
	timer    *time.Timer
	gen      uint64 // 每次重设定时器 +1；onTimer 凭它丢弃已被取代的旧回调
	inflight int
	fired    bool
	stopped  bool
	fire     func()
}

func newIdleClock(idle, hard time.Duration, fire func()) *idleClock {
	if idle <= 0 {
		idle = defaultRunIdleTimeout
	}
	if hard < idle {
		hard = idle
	}
	c := &idleClock{idle: idle, deadline: time.Now().Add(hard), fire: fire}
	c.mu.Lock()
	c.armLocked()
	c.mu.Unlock()
	return c
}

// touch 表示有进展：重新开始空闲计时（硬上限不变）。
func (c *idleClock) touch() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.armLocked()
}

// enterTool 在工具开始执行时停掉空闲计时：工具自身有超时，长工具不应被误判为「模型没响应」。
func (c *idleClock) enterTool() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inflight++
	c.armLocked()
}

// exitTool 在工具返回后恢复空闲计时。
func (c *idleClock) exitTool() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inflight > 0 {
		c.inflight--
	}
	c.armLocked()
}

// enterWait 在等待用户回答期间暂停空闲计时（硬上限仍生效）。
func (c *idleClock) enterWait() { c.enterTool() }

// exitWait 在用户回答或超时后恢复空闲计时。
func (c *idleClock) exitWait() { c.exitTool() }

// stop 在 run 收尾时停止计时（幂等）。
func (c *idleClock) stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	c.stopTimerLocked()
}

// armLocked 重设定时器：工具执行中只看硬上限，否则取 min(空闲, 硬上限剩余)。
func (c *idleClock) armLocked() {
	c.stopTimerLocked()
	if c.fired || c.stopped {
		return
	}
	wait := time.Until(c.deadline)
	if c.inflight == 0 && c.idle < wait {
		wait = c.idle
	}
	if wait <= 0 {
		c.fireLocked()
		return
	}
	c.gen++
	gen := c.gen
	c.timer = time.AfterFunc(wait, func() { c.onTimer(gen) })
}

func (c *idleClock) stopTimerLocked() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *idleClock) fireLocked() {
	c.fired = true
	c.stopTimerLocked()
	if c.fire != nil {
		c.fire()
	}
}

// onTimer 是定时器回调。Stop 管不住「已到点、正阻塞在 c.mu 上」的旧回调：
// 它拿到锁时若定时器已被 touch / enterTool 重设，就不是这一轮的到期，必须丢弃。
func (c *idleClock) onTimer(gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fired || c.stopped || gen != c.gen {
		return
	}
	c.fireLocked()
}

// runTimedOut 报告 run 是否被自己的时限打断：硬上限（DeadlineExceeded）或空闲超时（errRunIdle）。
//
// 只看 run context 的 cause：上游模型调用自己返回的 DeadlineExceeded 属于 llm_timeout，
// 不能算 run 级超时。WithCancel 的子 context 无论父级因何结束都报 Canceled，
// 所以真实原因只能从 cause 读。
func runTimedOut(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	cause := context.Cause(ctx)
	return errors.Is(cause, context.DeadlineExceeded) || errors.Is(cause, errRunIdle)
}

// normalizeRunErr 把「被 run 时限打断」的内部 ctx 错误统一成 run_timeout：
// 准备期 / 工具装配期提前返回时，ctx.Err() 是 Canceled（WithCancel 的子 context），
// 直接透出去会被报成「用户取消」。
func normalizeRunErr(ctx context.Context, err error) error {
	if err == nil || !runTimedOut(ctx) {
		return err
	}
	return &RunError{Code: RunErrorCodeRunTimeout, Message: "任务运行超时", Retryable: true, Resumable: true}
}
