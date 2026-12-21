// 文件说明：engine_transient_test.go — 子 run 瞬时错误不再自动再规划的测试
//
// 用法
//
//	go test ./gocloudagent/group -run 'TestEngineTransient'
//
// 调用架构：fake Store / Runner → Engine.execute → 轮次终态断言。
// 主要符号：TestEngineTransientFailureFailsTurnWithoutReplan、TestEngineBusinessFailureFailsTurnWithoutReplan。

package group

import (
	"context"
	"testing"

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

// 业务失败同样带错误码：按 C 组语义直接判轮次失败，不再回栅栏再规划。
// （旧用例断言「业务失败仍进入再规划」，该语义已被提案显式替换。）
func TestEngineBusinessFailureFailsTurnWithoutReplan(t *testing.T) {
	store, turn := seedSingleTaskStore()
	calls := 0
	engine := newTestEngine(t, store, Group{ID: "g", MemberIDs: []string{"a"}}, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		calls++
		return TaskResult{Failed: true, ErrorCode: "tool_failed", Content: "tool failed"}, nil
	}))
	at, done := startExecuteForTest(t, engine, context.Background(), turn, Group{ID: "g", MemberIDs: []string{"a"}})
	waitExecuteForTest(t, at, done)

	if calls != 1 {
		t.Fatalf("runner calls = %d, want 1 (no re-dispatch)", calls)
	}
	if got := store.snapshotTurn(turn.ID).Status; got != TurnFailed {
		t.Fatalf("turn status = %q, want failed", got)
	}
	if got := store.snapshotTurn(turn.ID).Replans; got != 0 {
		t.Fatalf("replans = %d, want 0", got)
	}
	if got := store.lastErrorCode[turn.ID]; got != "tool_failed" {
		t.Fatalf("error_code = %q, want tool_failed", got)
	}
}
