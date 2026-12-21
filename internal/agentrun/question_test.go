package agentrun

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

func TestQuestionHubOwnershipDuplicateExpiryAndDrop(t *testing.T) {
	h := NewQuestionHub()
	h.Prepare("run-1", "q-1", "user:alice")

	// 非发起人且非管理员被拒绝，且通道保持待答。
	err := h.Answer("run-1", "q-1", cloudagent.Answer{Text: "hi"}, "user:bob", false)
	if !errors.Is(err, ErrQuestionDenied) {
		t.Fatalf("Answer(other user) = %v, want ErrQuestionDenied", err)
	}

	// 未知 callID 返回 ErrQuestionNotFound。
	err = h.Answer("run-1", "missing", cloudagent.Answer{Text: "hi"}, "user:alice", false)
	if !errors.Is(err, ErrQuestionNotFound) {
		t.Fatalf("Answer(missing) = %v, want ErrQuestionNotFound", err)
	}

	// 异步发起 Ask 并正常回答。
	resCh := make(chan cloudagent.Answer, 1)
	errCh := make(chan error, 1)
	go func() {
		ans, aerr := h.Ask(context.Background(), "run-1", "q-1", "user:alice", cloudagent.Question{Body: "env?"}, time.Second)
		resCh <- ans
		errCh <- aerr
	}()
	time.Sleep(15 * time.Millisecond)

	if err := h.Answer("run-1", "q-1", cloudagent.Answer{Text: "prod"}, "user:alice", false); err != nil {
		t.Fatalf("Answer(initiator) = %v", err)
	}
	// 重复回答返回 ErrQuestionExpired。
	if err := h.Answer("run-1", "q-1", cloudagent.Answer{Text: "prod2"}, "user:alice", false); !errors.Is(err, ErrQuestionExpired) {
		t.Fatalf("Answer(duplicate) = %v, want ErrQuestionExpired", err)
	}
	if aerr := <-errCh; aerr != nil {
		t.Fatalf("Ask err = %v", aerr)
	}
	if ans := <-resCh; ans.Text != "prod" {
		t.Fatalf("ans = %+v, want prod", ans)
	}

	// 超时后标记过期并清理 pending。
	if _, err := h.Ask(context.Background(), "run-1", "q-2", "user:alice", cloudagent.Question{Body: "late?"}, 15*time.Millisecond); !errors.Is(err, cloudagent.ErrQuestionTimeout) {
		t.Fatalf("Ask(timeout) = %v, want ErrQuestionTimeout", err)
	}
	if err := h.Answer("run-1", "q-2", cloudagent.Answer{Text: "late"}, "user:alice", false); !errors.Is(err, ErrQuestionExpired) {
		t.Fatalf("Answer(after timeout) = %v, want ErrQuestionExpired", err)
	}

	// DropRun 清理该 run 的全部键。
	h.DropRun("run-1")
	if err := h.Answer("run-1", "q-1", cloudagent.Answer{Text: "x"}, "user:alice", false); !errors.Is(err, ErrQuestionNotFound) {
		t.Fatalf("Answer(after DropRun) = %v, want ErrQuestionNotFound", err)
	}
}

func TestServiceAnswerQuestionChecksRunStatusAndAdmin(t *testing.T) {
	store := openAgentStore(t)
	ctx := context.Background()
	p := auth.Principal{UserID: "alice", Permissions: map[auth.Permission]struct{}{
		auth.DatabaseRead: {}, auth.DatabaseWrite: {},
	}}
	admin := auth.Principal{UserID: "admin", Permissions: map[auth.Permission]struct{}{auth.ProjectAdmin: {}}}
	other := auth.Principal{UserID: "bob", Permissions: map[auth.Permission]struct{}{auth.DatabaseWrite: {}}}

	th, err := store.CreateAgentThread(ctx, systemdb.AgentThread{ProjectID: "p1", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateAgentRun(ctx, systemdb.AgentRun{
		ID: "r1", ThreadID: th.ID, ProjectID: "p1", Status: systemdb.AgentRunRunning,
		StartedAt: time.Now().UTC(), InitiatorID: p.Actor(),
	})
	if err != nil {
		t.Fatal(err)
	}
	qh := NewQuestionHub()
	svc := NewServiceWithStore(Config{Questions: qh}, store, nil, nil)
	qh.Prepare(run.ID, "c1", p.Actor())

	if err := svc.AnswerQuestion(ctx, "p1", other, run.ID, "c1", cloudagent.Answer{Text: "no"}); !errors.Is(err, ErrQuestionDenied) {
		t.Fatalf("other user = %v, want ErrQuestionDenied", err)
	}
	if err := svc.AnswerQuestion(ctx, "p1", admin, run.ID, "c1", cloudagent.Answer{Text: "yes"}); err != nil {
		t.Fatalf("admin answer = %v", err)
	}

	// 终态 run 回答返回 ErrQuestionExpired。
	fin := time.Now().UTC()
	_ = store.UpdateAgentRunStatus(ctx, "p1", run.ID, systemdb.AgentRunCompleted, "", nil, &fin)
	if err := svc.AnswerQuestion(ctx, "p1", p, run.ID, "c1", cloudagent.Answer{Text: "late"}); !errors.Is(err, ErrQuestionExpired) {
		t.Fatalf("terminal run answer = %v, want ErrQuestionExpired", err)
	}
}
