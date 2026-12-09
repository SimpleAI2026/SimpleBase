// 文件说明：engine_transient_test.go — 子 run 瞬时错误不再自动再规划的测试
//
// 用法
//
//	go test ./gocloudagent/group -run 'TestEngineTransient'
//
// 调用架构：fake Store / Runner → Engine.execute → 轮次终态断言。
// 主要符号：TestEngineTransientFailureFailsTurnWithoutReplan、TestEngineBusinessFailureStillReplans。

package group

import (
	"context"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

func seedSingleTaskStore() (*testStore, Turn) {
	store := newTestStore()
	turn := Turn{ID: "turn-1", ThreadID: "thread", GroupID: "g", Status: TurnRunning}
	store.turns[turn.ID] = turn
	store.tasks[turn.ID] = []Task{{
		ID: "turn-1-a", TurnID: turn.ID, Ref: "a", TargetKind: plan.TargetAgent, TargetID: "a", Status: TaskPending,
	}}
	return store, turn
}

// 瞬时错误（超时 / 限流 / 上游不可用）直接让轮次失败：不再回栅栏、不再派发新任务。
func TestEngineTransientFailureFailsTurnWithoutReplan(t *testing.T) {
	for _, code := range []string{"run_timeout", "llm_timeout", "llm_rate_limited", "llm_upstream_error"} {
		t.Run(code, func(t *testing.T) {
			store, turn := seedSingleTaskStore()
			calls := 0
			engine := newTestEngine(t, store, Group{ID: "g", MemberIDs: []string{"a"}}, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
				calls++
				return TaskResult{Failed: true, ErrorCode: code, Content: "boom"}, nil
			}))
			at, done := startExecuteForTest(t, engine, context.Background(), turn, Group{ID: "g", MemberIDs: []string{"a"}})
			waitExecuteForTest(t, at, done)
			if calls != 1 {
				t.Fatalf("runner calls = %d, want 1 (no re-dispatch)", calls)
			}
			if got := store.snapshotTurn(turn.ID).Status; got != TurnFailed {
				t.Fatalf("turn status = %q, want failed", got)
			}
			if got := store.lastErrorCode[turn.ID]; got != code {
				t.Fatalf("turn error_code = %q, want %q", got, code)
			}
		})
	}
}

// 业务失败仍走既有再规划路径：本用例只断言轮次没有立刻判死（Planner 缺席时栅栏回落到规则决策）。
func TestEngineBusinessFailureStillReplans(t *testing.T) {
	store, turn := seedSingleTaskStore()
	calls := 0
	engine := newTestEngine(t, store, Group{ID: "g", MemberIDs: []string{"a"}}, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		calls++
		return TaskResult{Failed: true, ErrorCode: "tool_failed", Content: "tool failed"}, nil
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	at, done := startExecuteForTest(t, engine, ctx, turn, Group{ID: "g", MemberIDs: []string{"a"}})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if store.snapshotTurn(turn.ID).Replans > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	waitExecuteForTest(t, at, done)
	if got := store.snapshotTurn(turn.ID).Replans; got == 0 {
		t.Fatalf("business failure must enter replan, replans=%d status=%q", got, store.snapshotTurn(turn.ID).Status)
	}
	if calls < 1 {
		t.Fatalf("runner calls = %d", calls)
	}
}
