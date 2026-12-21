// 文件说明：lease_fencing.go — INV-2 单写租约的有界 Go 模型检查器
//
// 用法：filedb 与 ducklake 的 TestLeaseFencing 调用 CheckLeaseFencing。
//
// 调用架构：包测试 → 本文件；仅标准库，与 specs/formal/SingleWriterLease.tla 同构。
package testutil

import "testing"

type FencingState struct {
	Held        [2]bool
	Paused      [2]bool
	Checked     [2]bool
	Clocks      [2]int
	Epochs      [2]int64
	Current     int
	RemoteEpoch int64
	RemoteSeq   int64
	NextSeq     [2]int64
}

func InitialFencingState() FencingState {
	return FencingState{
		Held: [2]bool{true, false}, Epochs: [2]int64{1, 2},
		NextSeq: [2]int64{1, 1},
	}
}

func FencingPublish(state FencingState, writer int) (FencingState, bool) {
	if !state.Checked[writer] || state.RemoteSeq >= 3 {
		return state, false
	}
	state.Checked[writer] = false
	epoch := state.Epochs[writer]
	seq := state.NextSeq[writer]
	currentEpoch := state.Epochs[state.Current]
	accepted := state.Held[writer] && epoch == currentEpoch && seq == state.RemoteSeq+1
	if !accepted {
		if epoch < currentEpoch || seq <= state.RemoteSeq {
			state.Held[writer] = false
		}
		return state, false
	}
	state.RemoteEpoch = epoch
	state.RemoteSeq = seq
	state.NextSeq[writer]++
	return state, true
}

func FencingNext(state FencingState) []FencingState {
	out := []FencingState{}
	for writer := 0; writer < 2; writer++ {
		if state.Held[writer] && !state.Paused[writer] {
			next := state
			next.Checked[writer] = true
			out = append(out, next)
			if state.Clocks[writer] < 2 {
				next = state
				next.Clocks[writer]++
				out = append(out, next)
			}
		}
		next, _ := FencingPublish(state, writer)
		if next != state {
			out = append(out, next)
		}
		next = state
		next.Paused[writer] = !next.Paused[writer]
		out = append(out, next)
		for _, delta := range []int{-1, 1} {
			clock := state.Clocks[writer] + delta
			if clock >= -1 && clock <= 2 {
				next = state
				next.Clocks[writer] = clock
				out = append(out, next)
			}
		}
	}
	if state.Current == 0 {
		next := state
		next.Current = 1
		next.Held[0] = false
		next.Held[1] = true
		next.Checked[1] = false
		next.NextSeq[1] = next.RemoteSeq + 1
		out = append(out, next)
	}
	return out
}

func CheckLeaseFencing(t *testing.T) {
	t.Helper()
	initial := InitialFencingState()
	queue := []FencingState{initial}
	seen := map[FencingState]bool{initial: true}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		if state.RemoteEpoch > state.Epochs[state.Current] {
			t.Fatalf("旧纪元覆盖了当前租约: %+v", state)
		}
		for _, next := range FencingNext(state) {
			if next.RemoteSeq < state.RemoteSeq || next.RemoteEpoch < state.RemoteEpoch {
				t.Fatalf("远端 (epoch, seq) 非单调: before=%+v after=%+v", state, next)
			}
			if !seen[next] {
				if len(seen) >= 200000 {
					t.Fatal("租约模型超过 200000 状态上限")
				}
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	stale := initial
	stale.Current = 1
	stale.Held = [2]bool{false, true}
	stale.Checked[0] = true
	if _, accepted := FencingPublish(stale, 0); accepted {
		t.Fatal("检查后被抢占的旧写者仍发布成功")
	}
	t.Logf("单写租约模型已探索 %d 个状态", len(seen))
}
