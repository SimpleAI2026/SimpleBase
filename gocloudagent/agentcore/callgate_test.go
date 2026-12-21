// 文件说明：callgate_test.go — 工具调用时序闸门：先放行/后放行、超时、按 run 回收与并发安全
//
// 用法
//
//	GOWORK=off go test ./agentcore -run TestToolCallGate
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/agentcore/callgate_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 callgate.go

package agentcore

import (
	"testing"
	"time"
)

func TestToolCallGateWaitThenRelease(t *testing.T) {
	var g ToolCallGate
	done := make(chan struct{})
	go func() {
		g.Wait("run-1", "call-1", time.Second)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("Wait returned before Release")
	case <-time.After(40 * time.Millisecond):
	}
	if g.size() != 1 {
		t.Fatalf("size = %d, want 1 while waiting", g.size())
	}
	g.Release("run-1", "call-1")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Wait did not return after Release")
	}
	if g.size() != 0 {
		t.Fatalf("size = %d, want 0 after Wait", g.size())
	}
	// 重复 Release 安全。
	g.Release("run-1", "call-1")
}

func TestToolCallGateReleaseBeforeWait(t *testing.T) {
	var g ToolCallGate
	g.Release("run-1", "call-1")
	if g.size() != 1 {
		t.Fatalf("size = %d, want 1 after early Release", g.size())
	}
	start := time.Now()
	g.Wait("run-1", "call-1", time.Second)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("Wait after early Release blocked for %s", elapsed)
	}
	if g.size() != 0 {
		t.Fatalf("size = %d, want 0", g.size())
	}
}

func TestToolCallGateTimeoutRemovesSlot(t *testing.T) {
	var g ToolCallGate
	start := time.Now()
	g.Wait("run-1", "never-released", 30*time.Millisecond)
	elapsed := time.Since(start)
	if elapsed < 25*time.Millisecond || elapsed > time.Second {
		t.Fatalf("Wait timeout took %s", elapsed)
	}
	if g.size() != 0 {
		t.Fatalf("size = %d, want 0 after timeout", g.size())
	}
}

func TestToolCallGateDropRunOnlyOwnRun(t *testing.T) {
	var g ToolCallGate
	g.Release("run-1", "c1")
	g.Release("run-2", "c2")
	if g.size() != 2 {
		t.Fatalf("size = %d, want 2", g.size())
	}
	g.DropRun("run-1")
	if g.size() != 1 {
		t.Fatalf("size = %d, want 1 after DropRun", g.size())
	}
	start := time.Now()
	g.Wait("run-2", "c2", time.Second)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("other run slot was dropped (Wait blocked %s)", elapsed)
	}
	if g.size() != 0 {
		t.Fatalf("size = %d, want 0", g.size())
	}
	// 被丢弃的 run 不残留。
	start = time.Now()
	g.Wait("run-1", "c1", 20*time.Millisecond)
	if time.Since(start) < 15*time.Millisecond {
		t.Fatal("dropped run slot should not be released by DropRun")
	}
}

func TestToolCallGateConcurrentWaitRelease(t *testing.T) {
	var g ToolCallGate
	done := make(chan struct{}, 8)
	for i := 0; i < 8; i++ {
		go func() {
			g.Wait("run", "shared", time.Second)
			done <- struct{}{}
		}()
	}
	time.Sleep(40 * time.Millisecond)
	g.Release("run", "shared")
	for i := 0; i < 8; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d stuck", i)
		}
	}
}

func TestToolCallGateNilAndEmptyNoops(t *testing.T) {
	var g *ToolCallGate
	g.Wait("r", "c", 10*time.Millisecond)
	g.Release("r", "c")
	g.DropRun("r")
	var zero ToolCallGate
	start := time.Now()
	zero.Wait("r", "", time.Second)
	zero.Wait("", "", time.Second)
	zero.Release("r", "")
	zero.DropRun("")
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("no-op Wait blocked %s", elapsed)
	}
}

// size 返回当前登记数（仅测试）。
func (g *ToolCallGate) size() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.slots)
}
