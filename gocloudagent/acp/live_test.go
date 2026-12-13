// 文件说明：live_test.go — 停机残留计数：Runner 关闭并回收子进程后 LiveAgents 归零
//
// 用法
//
//	go test ./acp/ -run TestLiveAgents -race
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/live_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 fake_agent_test.go, runner_test.go（startFakeRunner）
//
// 主要符号
//
//	TestLiveAgentsCountAndReclaim(t *testing.T)

package acp

import (
	"context"
	"testing"
	"time"
)

// TestLiveAgentsCountAndReclaim 验证：派发后计数 +1，Close 并回收（Wait）后回到基线。
func TestLiveAgentsCountAndReclaim(t *testing.T) {
	before := LiveAgents()
	r, _ := startFakeRunner(t, "basic")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	if got := LiveAgents(); got != before+1 {
		t.Fatalf("LiveAgents = %d, want %d", got, before+1)
	}
	if pids := LiveAgentPIDs(); len(pids) != before+1 {
		t.Fatalf("LiveAgentPIDs = %v, want %d entries", pids, before+1)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// 回收发生在 stdout 读完之后（conn.Done → proc.finish → Wait），给一点时间。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if LiveAgents() == before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("LiveAgents = %d after Close, want %d", LiveAgents(), before)
}
