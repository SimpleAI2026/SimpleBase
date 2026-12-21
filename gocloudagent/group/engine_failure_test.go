// 文件说明：engine_failure_test.go — 子 run 带错误码失败不再消耗再规划预算（C 组语义）
//
// 用法
//
//	go test ./gocloudagent/group -run 'TestEngineCodedFailure'
//
// 调用架构：fake Store / Runner / scripted Planner → Engine.execute → 轮次终态断言。
// 主要符号：TestEngineCodedFailureFailsTurnWithoutPlanner、TestEngineCodedFailureHandoverCarriesCode。

package group

import (
	"context"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// codedFailureCodes 是「任何已登记错误码」的代表：瞬时码与非瞬时码都必须走同一收尾路径。
var codedFailureCodes = []string{
	"run_timeout", "llm_timeout", "llm_rate_limited", "llm_upstream_error",
	"subprocess_exit", "acp_handshake_failed", "acp_unavailable", "tool_failed", "guardrail_paused",
}

// 带错误码的失败一律直接判轮次失败：不调 Planner、不消耗再规划预算。
func TestEngineCodedFailureFailsTurnWithoutPlanner(t *testing.T) {
	for _, code := range codedFailureCodes {
		t.Run(code, func(t *testing.T) {
			store, turn := seedSingleTaskStore()
			chat := &scriptedChat{decisions: []plan.Decision{agentDecision("")}}
			engine := newTestEngineWithPlanner(t, store, Group{ID: "g", MemberIDs: []string{"a"}},
				runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
					return TaskResult{Failed: true, ErrorCode: code, Content: "boom"}, nil
				}), chat)

			at, done := startExecuteForTest(t, engine, context.Background(), turn, Group{ID: "g", MemberIDs: []string{"a"}})
			waitExecuteForTest(t, at, done)

			got := store.snapshotTurn(turn.ID)
			if got.Status != TurnFailed {
				t.Fatalf("turn status = %q, want failed", got.Status)
			}
			if got.Replans != 0 {
				t.Fatalf("replans = %d, want 0 (coded failure must not consume replan budget)", got.Replans)
			}
			if chat.calls != 0 {
				t.Fatalf("planner calls = %d, want 0 (coded failure must not replan)", chat.calls)
			}
			if ec := store.lastErrorCode[turn.ID]; ec != code {
				t.Fatalf("turn error_code = %q, want %q", ec, code)
			}
		})
	}
}

// 未带错误码的失败仍走再规划：这类失败是「分工拆错 / 计划不可执行」的信号。
// 组里必须有多个成员：单成员会命中 fence 的规则短路，不经过规划模型。
func TestEngineUncodedFailureStillReplans(t *testing.T) {
	store, turn := seedSingleTaskStore()
	chat := &scriptedChat{decisions: []plan.Decision{agentDecision(""), agentDecision("")}}
	g := Group{ID: "g", MemberIDs: []string{"a", "b"}}
	engine := newTestEngineWithPlanner(t, store, g,
		runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
			// 失败但 Code 为空：只有结果文本，没有分类码。
			return TaskResult{Failed: true, Content: "plan was wrong"}, nil
		}), chat)

	at, done := startExecuteForTest(t, engine, context.Background(), turn, g)
	waitExecuteForTest(t, at, done)

	if got := store.snapshotTurn(turn.ID).Replans; got == 0 {
		t.Fatalf("uncoded failure must replan, replans=%d", got)
	}
	if chat.calls == 0 {
		t.Fatal("planner must be consulted for uncoded failure")
	}
}

// 预算用尽转人工时，人工任务正文必须携带失败任务的错误码与可读原因。
func TestEngineHandoverCarriesFailureCode(t *testing.T) {
	store, turn := seedSingleTaskStore()
	g := Group{ID: "g", MemberIDs: []string{"a"}, HumanID: "user:u1", Policy: Policy{MaxReplans: -1}}
	engine := newTestEngine(t, store, g, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		// 无分类码的失败经再规划路径收尾，预算为 -1 时直接转人工。
		return TaskResult{Failed: true, Content: "plan was wrong"}, nil
	}))

	// 先让任务失败一次，再由 settle 走 handover。
	at, done := startExecuteForTest(t, engine, context.Background(), turn, g)
	waitExecuteForTest(t, at, done)

	tasks := store.snapshotTasks(turn.ID)
	var human *Task
	for i := range tasks {
		if tasks[i].TargetKind == plan.TargetHuman {
			human = &tasks[i]
		}
	}
	if human == nil {
		t.Fatalf("human task missing: %+v", tasks)
	}
	// 失败任务正文（含原因）必须出现在人工任务里，而不是被固定文案覆盖。
	if !strings.Contains(human.Message, "plan was wrong") {
		t.Fatalf("human task must carry the failed task reason, got %q", human.Message)
	}
}

// 人工任务正文必须同时带失败任务的 ref、错误码与原因；多任务失败时逐条列出。
func TestEngineHandoverMessageListsFailedTasks(t *testing.T) {
	store := newTestStore()
	turn := Turn{ID: "turn-1", ThreadID: "thread", GroupID: "g", Status: TurnRunning, Decision: agentDecision("")}
	store.turns[turn.ID] = turn
	store.tasks[turn.ID] = []Task{
		{ID: "turn-1-a", TurnID: turn.ID, Ref: "a", TargetKind: plan.TargetAgent, TargetID: "a", Status: TaskFailed,
			Result: "tool blew up", ErrorCode: "tool_failed"},
		{ID: "turn-1-b", TurnID: turn.ID, Ref: "b", TargetKind: plan.TargetAgent, TargetID: "b", Status: TaskBlocked},
		{ID: "turn-1-c", TurnID: turn.ID, Ref: "c", TargetKind: plan.TargetAgent, TargetID: "a", Status: TaskCompleted, Result: "fine"},
	}
	engine := newTestEngine(t, store, Group{ID: "g", MemberIDs: []string{"a"}}, runnerFunc(nil))

	msg := engine.handoverMessage(context.Background(), turn)
	for _, want := range []string{"tool_failed", "tool blew up", "失败任务 a", "失败任务 b"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("handover message missing %q: %q", want, msg)
		}
	}
	// 已完成任务不进人工正文。
	if strings.Contains(msg, "失败任务 c") {
		t.Fatalf("completed task leaked into handover: %q", msg)
	}
	// 不再用固定文案盖掉原因。
	if strings.Contains(msg, "再规划次数已用完") {
		t.Fatalf("handover must not mask the cause: %q", msg)
	}
}
