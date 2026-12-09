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
	"context"
	"errors"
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

// stalledLLM 的流永远没有事件：用来制造「空闲超时」而不是用户取消。
type stalledLLM struct{}

func (*stalledLLM) Chat(context.Context, string, ChatRequest) (ChatResponse, error) {
	return ChatResponse{}, errors.New("unexpected chat")
}

func (*stalledLLM) Stream(ctx context.Context, _ string, _ ChatRequest) (TokenStream, error) {
	return &stalledStream{ctx: ctx}, nil
}

type stalledStream struct{ ctx context.Context }

func (s *stalledStream) Next() (string, bool, error) {
	<-s.ctx.Done()
	return "", false, s.ctx.Err()
}

func (*stalledStream) Close() error { return nil }

// 空闲超时落 run_timeout（不是 canceled、也不是 llm_timeout）。
func TestRunIdleTimeoutClassifiesRunTimeout(t *testing.T) {
	rt := &Runtime{LLM: &stalledLLM{}, RunTimeout: 60 * time.Millisecond, RunTimeoutMax: 2 * time.Second}
	started := time.Now()
	result, err := rt.StartRun(context.Background(), RunRequest{
		ThreadID: "t", RunID: "run-idle", UserText: "hi", Stream: true, Agent: Agent{ID: "a", Name: "Agent"},
	}, nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != RunErrorCodeRunTimeout {
		t.Fatalf("err=%v, want %s", err, RunErrorCodeRunTimeout)
	}
	if !re.Retryable || !re.Resumable {
		t.Fatalf("run_timeout must be retryable+resumable: %+v", re)
	}
	if result.Reason != "timeout" {
		t.Fatalf("reason=%q", result.Reason)
	}
	if time.Since(started) > 1500*time.Millisecond {
		t.Fatalf("idle timeout must fire on the idle window, took %s", time.Since(started))
	}
}
