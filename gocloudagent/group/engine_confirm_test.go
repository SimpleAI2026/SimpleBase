// 文件说明：engine_confirm_test.go — 群计划确认成功/拒绝路径：确认前不执行、批准后调度执行、拒绝落 rejected 并释放占用
//
// 用法
//
//	GOWORK=off go test ./group -run TestEngineConfirmPlan
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/group/engine_confirm_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 engine.go, engine_control.go；同包测试 helper engine_test.go

package group

import (
	"context"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

func TestEngineConfirmPlanApprovesAndExecutes(t *testing.T) {
	store := newTestStore()
	ran := make(chan struct{}, 1)
	runner := runnerFunc(func(_ context.Context, in TaskInput, _ func(Event)) (TaskResult, error) {
		in.OnRunID("run-1")
		ran <- struct{}{}
		return TaskResult{Content: "done", RunID: "run-1"}, nil
	})
	g := Group{
		ID: "g", MemberIDs: []string{"a"},
		Policy: Policy{Confirm: plan.ConfirmPolicy{Mode: plan.ConfirmAlways}},
	}
	engine := newTestEngine(t, store, g, runner)
	turn, err := engine.Submit(context.Background(), TurnInput{ThreadID: "thread", GroupID: "g", UserText: "go"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	t.Cleanup(func() { _, _ = engine.Cancel(context.Background(), turn.ID) })
	waitTurnStatus(t, store, turn.ID, TurnAwaitingPlanConfirm)
	select {
	case <-ran:
		t.Fatal("runner executed before plan approval")
	default:
	}
	if got := store.releaseCount(); got != 0 {
		t.Fatalf("claim released before approval: %d", got)
	}

	got, err := engine.ConfirmPlan(context.Background(), turn.ID, Approval{Approve: true})
	if err != nil {
		t.Fatalf("ConfirmPlan: %v", err)
	}
	if got.Status != TurnRunning {
		t.Fatalf("status after approve = %q, want running", got.Status)
	}
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("runner was not invoked after approval")
	}
	waitTurnStatus(t, store, turn.ID, TurnCompleted)
	if tasks := store.snapshotTasks(turn.ID); len(tasks) != 1 || tasks[0].RunID != "run-1" {
		t.Fatalf("tasks = %+v", tasks)
	}
	if got := store.releaseCount(); got != 1 {
		t.Fatalf("Release calls = %d, want 1", got)
	}
}

func TestEngineConfirmPlanRejectsWithoutRunning(t *testing.T) {
	store := newTestStore()
	runner := runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		t.Error("runner must not execute a rejected plan")
		return TaskResult{}, nil
	})
	g := Group{
		ID: "g", MemberIDs: []string{"a"},
		Policy: Policy{Confirm: plan.ConfirmPolicy{Mode: plan.ConfirmAlways}},
	}
	engine := newTestEngine(t, store, g, runner)
	turn, err := engine.Submit(context.Background(), TurnInput{ThreadID: "thread", GroupID: "g", UserText: "go"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitTurnStatus(t, store, turn.ID, TurnAwaitingPlanConfirm)
	got, err := engine.ConfirmPlan(context.Background(), turn.ID, Approval{Approve: false})
	if err != nil {
		t.Fatalf("ConfirmPlan reject: %v", err)
	}
	if got.Status != TurnRejected {
		t.Fatalf("status after reject = %q, want rejected", got.Status)
	}
	if got := store.releaseCount(); got != 1 {
		t.Fatalf("Release calls = %d, want 1", got)
	}
	// 确认非法状态返回 ErrIllegalTransition。
	if _, err := engine.ConfirmPlan(context.Background(), turn.ID, Approval{Approve: true}); err == nil {
		t.Fatal("ConfirmPlan on rejected turn must fail")
	}
}

func TestEngineConfirmPlanRejectsVersionMismatch(t *testing.T) {
	store := newTestStore()
	g := Group{
		ID: "g", MemberIDs: []string{"a"},
		Policy: Policy{Confirm: plan.ConfirmPolicy{Mode: plan.ConfirmAlways}},
	}
	engine := newTestEngine(t, store, g, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		return TaskResult{Content: "done"}, nil
	}))
	turn, err := engine.Submit(context.Background(), TurnInput{ThreadID: "thread", GroupID: "g", UserText: "go"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	t.Cleanup(func() { _, _ = engine.Cancel(context.Background(), turn.ID) })
	waitTurnStatus(t, store, turn.ID, TurnAwaitingPlanConfirm)
	current := store.snapshotTurn(turn.ID)
	if _, err := engine.ConfirmPlan(context.Background(), turn.ID, Approval{Approve: true, ExpectedVersion: current.Version + 5}); err == nil {
		t.Fatal("ConfirmPlan with stale version must fail")
	}
	if got := store.snapshotTurn(turn.ID).Status; got != TurnAwaitingPlanConfirm {
		t.Fatalf("status changed after version mismatch: %q", got)
	}
}
