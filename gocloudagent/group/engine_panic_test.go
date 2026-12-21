// 文件说明：engine_panic_test.go — 后台执行 goroutine 的 panic 收敛测试
//
// 用法
//
//	go test ./gocloudagent/group -run 'TestEngineExecutePanic'
//
// 调用架构：fake Store / panic Runner → Engine.execute（recover）→ 轮次终态与错误码断言。
// 主要符号：TestEngineExecutePanicFailsTurnInsteadOfCrashing。

package group

import (
	"context"
	"strings"
	"testing"
)

// Runner 内的 panic 不得带走进程：轮次应以 internal_panic 失败并释放线程。
func TestEngineExecutePanicFailsTurnInsteadOfCrashing(t *testing.T) {
	store, turn := seedSingleTaskStore()
	engine := newTestEngine(t, store, Group{ID: "g", MemberIDs: []string{"a"}}, runnerFunc(func(context.Context, TaskInput, func(Event)) (TaskResult, error) {
		panic("boom")
	}))
	at, done := startExecuteForTest(t, engine, context.Background(), turn, Group{ID: "g", MemberIDs: []string{"a"}})
	waitExecuteForTest(t, at, done)

	if got := store.snapshotTurn(turn.ID).Status; got != TurnFailed {
		t.Fatalf("turn status = %q, want failed", got)
	}
	if got := store.lastErrorCode[turn.ID]; !strings.HasPrefix(got, "internal_panic") {
		t.Fatalf("turn error_code = %q, want internal_panic prefix", got)
	}
	if store.releaseCount() == 0 {
		t.Fatal("thread was not released after panic")
	}
}
