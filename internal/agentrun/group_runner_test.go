// 文件说明：group_runner_test.go — 协作子 run 的事件发布顺序与结束原因回归测试。
//
// 用法：
//
//	go test ./internal/agentrun -run 'TestCollabGroupRunnerRunTask'
//
// 调用架构：测试直接驱动 collabGroupRunner.RunTask，经真实系统库夹具创建轮次与任务，
// 在 OnRunID 回调中同步验证事件环已可续接，避免依赖 goroutine 时序。
package agentrun

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

type groupRunnerChat struct {
	streamErr error
}

func (groupRunnerChat) Chat(context.Context, string, agentcore.ChatRequest) (agentcore.ChatResponse, error) {
	return agentcore.ChatResponse{Content: "ok", FinishReason: "stop"}, nil
}

func (c groupRunnerChat) Stream(context.Context, string, agentcore.ChatRequest) (agentcore.TokenStream, error) {
	if c.streamErr != nil {
		return nil, c.streamErr
	}
	return nil, errors.New("stream fallback")
}

func setupCollabGroupRunnerTask(t *testing.T, chat agentcore.ChatClient) (*Service, *collabGroupRunner, group.TaskInput) {
	t.Helper()
	store := openAgentStore(t)
	agentID := seedProject(t, store)
	ctx := context.Background()
	thread, err := store.CreateAgentThreadWithWorkspace(ctx, systemdb.AgentThread{ProjectID: "testprj1", Title: "group"},
		systemdb.AgentThreadWorkspace{TagID: systemdb.AgentTagGeneral, DispatchMode: systemdb.DispatchCollaborative, Source: systemdb.ThreadSourceWorkspace})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAgentThreadCollab(ctx, systemdb.AgentThreadCollab{ProjectID: "testprj1", ThreadID: thread.ID, TagID: systemdb.AgentTagGeneral}); err != nil {
		t.Fatal(err)
	}
	turn, _, err := store.CreateAgentTurn(ctx, systemdb.AgentTurn{
		ID: "turn-runner", ProjectID: "testprj1", ThreadID: thread.ID, TagID: systemdb.AgentTagGeneral, Status: group.TurnRunning,
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateAgentTask(ctx, systemdb.AgentTask{
		ID: "task-runner", ProjectID: "testprj1", TurnID: turn.ID, ThreadID: thread.ID, Seq: 1,
		TargetKind: systemdb.TaskTargetAgent, TargetID: agentID, Instruction: "work", Status: group.TaskRunning,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := NewServiceWithStore(Config{}, store, &cloudagent.Runtime{LLM: chat, RunTimeout: time.Minute, ToolProtocol: "native"}, nil)
	runner := &collabGroupRunner{svc: s, projectID: "testprj1"}
	input := group.TaskInput{TurnID: turn.ID, TaskID: task.ID, AgentID: agentID, Message: "work"}
	return s, runner, input
}

func TestCollabGroupRunnerRunTaskInitializesEventsBeforePublish(t *testing.T) {
	s, runner, input := setupCollabGroupRunnerTask(t, groupRunnerChat{})
	ctx := withCollabGroupIdentity(context.Background(), auth.Principal{UserID: "u1"}, "", false)
	input.OnRunID = func(runID string) {
		frames, gap, live, sub := s.ReplayRunEvents(runID, 0)
		if gap || !live || sub == nil || len(frames) != 1 || frames[0].Event.Type != "run" {
			t.Fatalf("replay at publish: frames=%+v gap=%v live=%v sub=%v", frames, gap, live, sub)
		}
		defer sub.Close()
		s.AppendEvent(runID, cloudagent.Event{Type: "token", RunID: runID, Content: "next"})
		select {
		case frame := <-sub.Chan():
			if frame.Event.Type != "token" || frame.Event.Content != "next" {
				t.Fatalf("live frame = %+v", frame)
			}
		case <-time.After(time.Second):
			t.Fatal("live token was not delivered")
		}
	}
	result, err := runner.RunTask(ctx, input, func(group.Event) {})
	if err != nil || result.Failed || result.Content != "ok" {
		t.Fatalf("RunTask result=%+v err=%v", result, err)
	}
}

func TestCollabGroupRunnerRunTaskPreservesTimeout(t *testing.T) {
	s, runner, input := setupCollabGroupRunnerTask(t, groupRunnerChat{streamErr: context.DeadlineExceeded})
	ctx := withCollabGroupIdentity(context.Background(), auth.Principal{UserID: "u1"}, "", false)
	runID := ""
	input.OnRunID = func(id string) { runID = id }
	result, err := runner.RunTask(ctx, input, func(group.Event) {})
	if err != nil || !result.Failed || result.ErrorCode != "llm_timeout" {
		t.Fatalf("RunTask result=%+v err=%v", result, err)
	}
	frames, gap, _, sub := s.ReplayRunEvents(runID, 0)
	if sub != nil {
		sub.Close()
	}
	if gap {
		t.Fatal("completed run must remain replayable")
	}
	var endReason, endCode string
	for _, frame := range frames {
		if frame.Event.Type == "end" {
			endReason, endCode = frame.Event.Reason, frame.Event.Code
		}
	}
	if endReason != "timeout" {
		t.Fatalf("end reason = %q, want timeout", endReason)
	}
	if endCode != "llm_timeout" {
		t.Fatalf("end code = %q, want llm_timeout", endCode)
	}
	row, err := s.ports.Runs.GetAgentRun(context.Background(), "testprj1", runID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != systemdb.AgentRunFailed || row.ErrorCode != "llm_timeout" {
		t.Fatalf("run after timeout = %+v", row)
	}
}

func TestCollabGroupRunnerRunEventHeartbeats(t *testing.T) {
	s, _, _ := setupCollabGroupRunnerTask(t, groupRunnerChat{})
	track, stop := s.startRunEventHeartbeats("run-heartbeat", 10*time.Millisecond)
	track(cloudagent.Event{Type: "tool_call", CallID: "call-1"})
	deadline := time.Now().Add(time.Second)
	found := false
	for time.Now().Before(deadline) && !found {
		frames, _, _, sub := s.ReplayRunEvents("run-heartbeat", 0)
		if sub != nil {
			sub.Close()
		}
		for _, frame := range frames {
			if frame.Event.Type == "tool_progress" && frame.Event.CallID == "call-1" && frame.Event.ElapsedMS > 0 {
				found = true
			}
		}
		if !found {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !found {
		t.Fatal("active group tool did not emit tool_progress")
	}
	track(cloudagent.Event{Type: "tool_result", CallID: "call-1"})
	stop()
	frames, _, _, _ := s.ReplayRunEvents("run-heartbeat", 0)
	count := 0
	for _, frame := range frames {
		if frame.Event.Type == "tool_progress" {
			count++
		}
	}
	time.Sleep(30 * time.Millisecond)
	frames, _, _, _ = s.ReplayRunEvents("run-heartbeat", 0)
	next := 0
	for _, frame := range frames {
		if frame.Event.Type == "tool_progress" {
			next++
		}
	}
	if next != count {
		t.Fatalf("heartbeat after tool result: before=%d after=%d", count, next)
	}
}

// stalledChat 永远不产生 token：用来制造 run 级空闲超时（run_timeout）。
type stalledChat struct{}

func (stalledChat) Chat(ctx context.Context, _ string, _ agentcore.ChatRequest) (agentcore.ChatResponse, error) {
	<-ctx.Done()
	return agentcore.ChatResponse{}, ctx.Err()
}

func (stalledChat) Stream(ctx context.Context, _ string, _ agentcore.ChatRequest) (agentcore.TokenStream, error) {
	return &stalledStream{ctx: ctx}, nil
}

type stalledStream struct{ ctx context.Context }

func (s *stalledStream) Next() (string, bool, error) {
	<-s.ctx.Done()
	return "", false, s.ctx.Err()
}

func (*stalledStream) Close() error { return nil }

// run 级超时：任务失败码为 run_timeout，结束帧同时带 reason=timeout 与 code=run_timeout。
func TestCollabGroupRunnerRunTaskRunTimeoutCode(t *testing.T) {
	s, runner, input := setupCollabGroupRunnerTask(t, stalledChat{})
	s.runtime.RunTimeout = 60 * time.Millisecond
	ctx := withCollabGroupIdentity(context.Background(), auth.Principal{UserID: "u1"}, "", false)
	runID := ""
	input.OnRunID = func(id string) { runID = id }
	result, err := runner.RunTask(ctx, input, func(group.Event) {})
	if err != nil || !result.Failed || result.ErrorCode != "run_timeout" {
		t.Fatalf("RunTask result=%+v err=%v", result, err)
	}
	frames, _, _, sub := s.ReplayRunEvents(runID, 0)
	if sub != nil {
		sub.Close()
	}
	var reason, code string
	for _, frame := range frames {
		if frame.Event.Type == "end" {
			reason, code = frame.Event.Reason, frame.Event.Code
		}
	}
	if reason != "timeout" || code != "run_timeout" {
		t.Fatalf("end frame reason=%q code=%q, want timeout/run_timeout", reason, code)
	}
}
