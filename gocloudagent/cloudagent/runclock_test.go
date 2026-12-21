// 文件说明：runclock_test.go — 空闲计时（无进展超时）与 run 级超时错误码的单元测试
//
// 用法
//
//	go test ./gocloudagent/cloudagent -run 'TestIdleClock|TestRunIdleTimeout'
//
// 调用架构
//
//	[上游] 测试
//	         │ 调用本包
//	         ▼
//	[本文件] gocloudagent/cloudagent/runclock_test.go

package cloudagent

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// waitFired 等 fire 触发（最多 2s）。
func waitFired(t *testing.T, fired *atomic.Bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fired.Load() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("clock did not fire")
}

func TestIdleClockFiresWithoutProgress(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(30*time.Millisecond, time.Second, func() { fired.Store(true) })
	defer c.stop()
	waitFired(t, &fired)
}

func TestIdleClockTouchExtends(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(60*time.Millisecond, time.Second, func() { fired.Store(true) })
	defer c.stop()
	for i := 0; i < 6; i++ {
		time.Sleep(20 * time.Millisecond)
		c.touch()
	}
	if fired.Load() {
		t.Fatal("touch must postpone the idle deadline")
	}
}

// 旧定时器已到点、回调正阻塞在 c.mu 上时，touch 抢先重设了定时器：
// 旧回调拿到锁后不得再触发 fire（否则刚续期的 run 会被误判为 run_timeout）。
func TestIdleClockStaleTimerIgnoredAfterRearm(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(50*time.Millisecond, time.Hour, func() { fired.Store(true) })
	defer c.stop()
	c.mu.Lock()
	time.Sleep(120 * time.Millisecond) // 旧定时器到点，onTimer 阻塞在 mu
	c.armLocked()                      // 等价于 touch() 先拿到锁
	c.mu.Unlock()
	time.Sleep(20 * time.Millisecond) // 新的空闲窗口是 50ms，这里远未到期
	if fired.Load() {
		t.Fatal("stale timer fired right after re-arm")
	}
}

func TestIdleClockToolPause(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(40*time.Millisecond, time.Second, func() { fired.Store(true) })
	defer c.stop()
	c.enterTool()
	time.Sleep(150 * time.Millisecond)
	if fired.Load() {
		t.Fatal("idle clock must be paused while a tool runs")
	}
	c.exitTool()
	waitFired(t, &fired)
}

// 工具执行期间只保留硬上限：长工具也不能突破 run 的总时长。
func TestIdleClockHardCapBeatsToolPause(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(200*time.Millisecond, 80*time.Millisecond, func() { fired.Store(true) })
	defer c.stop()
	c.enterTool()
	waitFired(t, &fired)
}

func TestIdleClockStopPreventsFire(t *testing.T) {
	var fired atomic.Bool
	c := newIdleClock(30*time.Millisecond, time.Second, func() { fired.Store(true) })
	c.stop()
	time.Sleep(80 * time.Millisecond)
	if fired.Load() {
		t.Fatal("stopped clock must not fire")
	}
}

func TestWorkRootCleanupPreservesParentAndOtherRun(t *testing.T) {
	parent := t.TempDir()
	keep := filepath.Join(parent, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{Options: RunOptions{WorkspaceRoot: parent}}
	first, cleanup, err := r.workRoot("same-id", "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	second, cleanupSecond, err := r.workRoot("same-id", parent)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupSecond()
	cleanup()
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace remains: %v", err)
	}
	// D6 布局：work / codex_home / tmp 同级；另一个 run 的目录不受影响。
	layout := workspaceLayout(second)
	for _, path := range []string{keep, layout.work, layout.codexHome, layout.tmpDir} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unrelated path removed: %v", err)
		}
	}
}
