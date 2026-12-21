// 文件说明：state_model_test.go — INV-6 轮次状态机、seq 与停机保持律 BFS
//
// 用法：GOWORK=off go test -race ./group -run TestAgentLifecycleBFS
//
// 调用架构：本文件 → group/state.go 的真实迁移表；不复制迁移白名单。
package group

import "testing"

type lifecycleState struct {
	Status   string
	Seq      uint64
	Stopping bool
}

func lifecycleNext(state lifecycleState) []lifecycleState {
	var out []lifecycleState
	if !state.Stopping && state.Seq < 4 {
		for _, target := range []string{
			TurnPlanning, TurnAwaitingPlanConfirm, TurnRunning, TurnWaitingHuman,
			TurnCompleted, TurnFailed, TurnCanceled, TurnRejected, TurnInterrupted,
		} {
			if CanTurnTransition(state.Status, target) {
				out = append(out, lifecycleState{Status: target, Seq: state.Seq + 1})
			}
		}
	}
	if !state.Stopping {
		next := lifecycleState{Status: state.Status, Seq: state.Seq, Stopping: true}
		if state.Status == TurnPlanning || state.Status == TurnRunning {
			next.Status = TurnCanceled
			next.Seq++
		}
		out = append(out, next)
	}
	return out
}

func TestAgentLifecycleBFS(t *testing.T) {
	initial := lifecycleState{Status: TurnPlanning}
	queue := []lifecycleState{initial}
	seen := map[lifecycleState]bool{initial: true}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		if TerminalTurn(state.Status) {
			for _, target := range []string{TurnPlanning, TurnRunning, TurnCompleted, TurnFailed, TurnCanceled, TurnInterrupted} {
				if CanTurnTransition(state.Status, target) {
					t.Fatalf("终态存在引擎出边: %s -> %s", state.Status, target)
				}
			}
		}
		for _, next := range lifecycleNext(state) {
			if next.Seq < state.Seq {
				t.Fatalf("seq 回退: before=%+v after=%+v", state, next)
			}
			if next.Stopping && (next.Status == TurnWaitingHuman || next.Status == TurnAwaitingPlanConfirm) {
				if state.Status != next.Status || state.Seq != next.Seq {
					t.Fatalf("停机修改等待态: before=%+v after=%+v", state, next)
				}
			}
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, status := range []string{TurnWaitingHuman, TurnAwaitingPlanConfirm} {
		state := lifecycleState{Status: status, Seq: 9}
		next := lifecycleNext(state)
		if len(next) != 1 || next[0].Status != status || next[0].Seq != 9 || !next[0].Stopping {
			t.Fatalf("等待态停机结果错误: %s -> %+v", status, next)
		}
	}
	if CanTurnTransition(TurnCompleted, TurnRunning) {
		t.Fatal("终态吸收反例未被拒绝")
	}
	if !CanTurnRevive(TurnFailed, TurnRunning) {
		t.Fatal("显式人工恢复通道被误删")
	}
	t.Logf("生命周期模型已探索 %d 个状态", len(seen))
}
