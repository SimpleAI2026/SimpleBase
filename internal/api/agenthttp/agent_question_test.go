// 文件说明：agent_question_test.go — 用户提问回答接口（POST /agent-runs/:runID/questions/:callID）的权限、时效与错误码
//
// 用法
//
//	go test ./internal/api/agenthttp -run 'TestAnswerQuestion'
//
// 调用架构
//
//	[上游] 无（测试入口）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agenthttp/agent_question_test.go
//	         │ 依赖
//	         ▼
//	[下游] internal/agentrun（AnswerQuestion）、internal/auth、internal/systemdb
//	[同包] run_events.go（AnswerQuestion handler）、agent_e2e_harness_test.go（harness）
//
// 主要符号
//
//	TestAnswerQuestionReadOnlyPrincipalForbidden(t *testing.T)
//	TestAnswerQuestionNonInitiatorForbidden(t *testing.T)
//	TestAnswerQuestionNotFoundExpiredAndSuccess(t *testing.T)

package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/testutil/fakellm"
)

// newQuestionHarness 构造注入了 QuestionHub 的 harness，测试直接持有等待表预登记问题。
func newQuestionHarness(t *testing.T) (*agentHarness, *agentrun.QuestionHub) {
	t.Helper()
	qh := agentrun.NewQuestionHub()
	hs := newAgentHarnessWithConfig(t, agentrun.Config{
		LLMConfigured: true, MaxConcurrentDefault: harnessMaxConcurrent, Questions: qh,
	}, nil, fakellm.Script{NonStreamContent: "ok"})
	return hs, qh
}

// seedQuestionRun 建一个 running 态的 run，并在等待表里预登记一个待答问题。
func seedQuestionRun(t *testing.T, hs *agentHarness, qh *agentrun.QuestionHub, runID, callID string, p auth.Principal) {
	t.Helper()
	ctx := context.Background()
	th, err := hs.store.CreateAgentThread(ctx, systemdb.AgentThread{ProjectID: "testprj1", Title: "q"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hs.store.CreateAgentRun(ctx, systemdb.AgentRun{
		ID: runID, ThreadID: th.ID, ProjectID: "testprj1",
		Status: systemdb.AgentRunRunning, StartedAt: time.Now().UTC(), InitiatorID: p.Actor(),
	}); err != nil {
		t.Fatal(err)
	}
	qh.Prepare(runID, callID, p.Actor())
}

// TestAnswerQuestionReadOnlyPrincipalForbidden SEC-04：只读主体不能回答问题（与确认同一判定）。
func TestAnswerQuestionReadOnlyPrincipalForbidden(t *testing.T) {
	hs, qh := newQuestionHarness(t)
	seedQuestionRun(t, hs, qh, "run-q1", "call-q1", userPrincipal("u1"))

	rec := hs.reqAs(http.MethodPost, "/agent-runs/run-q1/questions/call-q1",
		map[string]any{"action": "submit", "answer": "prod"}, auth.Principal{
			APIKeyID: "ro-key", TenantID: catalog.ReservedTenantID,
			ProjectIDs:  map[string]struct{}{"testprj1": {}},
			Permissions: map[auth.Permission]struct{}{auth.DatabaseRead: {}},
		})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only answer: got %d want 403, body=%s", rec.Code, rec.Body.String())
	}
}

// TestAnswerQuestionNonInitiatorForbidden 非发起人的同项目写主体不能回答（对应 spec「非发起人回答」）。
func TestAnswerQuestionNonInitiatorForbidden(t *testing.T) {
	hs, qh := newQuestionHarness(t)
	initiator := userPrincipal("u1")
	seedQuestionRun(t, hs, qh, "run-q2", "call-q2", initiator)

	// 同项目写主体但非发起人、无 project:admin（RoleUser 自带 project:admin，故显式构造）。
	other := auth.Principal{
		APIKeyID: "rw-key", TenantID: catalog.ReservedTenantID,
		ProjectIDs:  map[string]struct{}{"testprj1": {}},
		Permissions: map[auth.Permission]struct{}{auth.DatabaseWrite: {}},
	}
	rec := hs.reqAs(http.MethodPost, "/agent-runs/run-q2/questions/call-q2",
		map[string]any{"action": "submit", "answer": "prod"}, other)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-initiator answer: got %d want 403, body=%s", rec.Code, rec.Body.String())
	}

	// project:admin 即使不是发起人也能回答（与确认同一判定），但这里先验证被拒绝的提交
	// 没有消耗等待项：发起人仍可正常回答。
	if err := hs.agentRun.AnswerQuestion(context.Background(), "testprj1", initiator, "run-q2", "call-q2",
		cloudagent.Answer{Text: "prod"}); err != nil {
		t.Fatalf("initiator answer after deny = %v", err)
	}
}

// TestAnswerQuestionProjectAdminMayAnswerForInitiator 项目管理员不是发起人也能代答（与确认同一判定）。
func TestAnswerQuestionProjectAdminMayAnswerForInitiator(t *testing.T) {
	hs, qh := newQuestionHarness(t)
	seedQuestionRun(t, hs, qh, "run-qa", "call-qa", userPrincipal("u1"))

	admin := auth.Principal{
		APIKeyID: "admin-key", TenantID: catalog.ReservedTenantID,
		ProjectIDs:  map[string]struct{}{"testprj1": {}},
		Permissions: map[auth.Permission]struct{}{auth.DatabaseWrite: {}, auth.ProjectAdmin: {}},
	}
	rec := hs.reqAs(http.MethodPost, "/agent-runs/run-qa/questions/call-qa",
		map[string]any{"action": "submit", "answer": "prod"}, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("project-admin answer: got %d want 200, body=%s", rec.Code, rec.Body.String())
	}
}

// TestAnswerQuestionNotFoundExpiredAndSuccess 覆盖 404（未知问题）、409（已回答 / 过期）、200（成功）。
func TestAnswerQuestionNotFoundExpiredAndSuccess(t *testing.T) {
	hs, qh := newQuestionHarness(t)
	p := userPrincipal("u1")
	seedQuestionRun(t, hs, qh, "run-q3", "call-q3", p)

	// 未知 callID → 404 question_not_found。
	rec := hs.reqAs(http.MethodPost, "/agent-runs/run-q3/questions/missing",
		map[string]any{"action": "submit", "answer": "x"}, p)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown question: got %d want 404, body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "question_not_found")

	// run 不存在 → 404 not_found。
	rec = hs.reqAs(http.MethodPost, "/agent-runs/no-such-run/questions/call-q3",
		map[string]any{"action": "submit", "answer": "x"}, p)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown run: got %d want 404, body=%s", rec.Code, rec.Body.String())
	}

	// 成功回答 → 200。
	rec = hs.reqAs(http.MethodPost, "/agent-runs/run-q3/questions/call-q3",
		map[string]any{"action": "submit", "answer": "prod", "option_id": "std"}, p)
	if rec.Code != http.StatusOK {
		t.Fatalf("answer: got %d want 200, body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK     bool   `json:"ok"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Action != "submit" {
		t.Fatalf("answer response = %+v", out)
	}

	// 重复回答 → 409 question_expired，不产生第二次放行。
	rec = hs.reqAs(http.MethodPost, "/agent-runs/run-q3/questions/call-q3",
		map[string]any{"action": "submit", "answer": "prod2"}, p)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate answer: got %d want 409, body=%s", rec.Code, rec.Body.String())
	}
	assertErrorCode(t, rec.Body.Bytes(), "question_expired")
}

// TestAnswerQuestionDeclineAndValidation 拒绝（decline）与非法 action。
func TestAnswerQuestionDeclineAndValidation(t *testing.T) {
	hs, qh := newQuestionHarness(t)
	p := userPrincipal("u1")
	seedQuestionRun(t, hs, qh, "run-q4", "call-q4", p)

	// 非法 action → 400 invalid_request，且不消耗等待项。
	rec := hs.reqAs(http.MethodPost, "/agent-runs/run-q4/questions/call-q4",
		map[string]any{"action": "bogus", "answer": "x"}, p)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bogus action: got %d want 400, body=%s", rec.Code, rec.Body.String())
	}

	// decline → 200，等待项按拒绝放行。
	rec = hs.reqAs(http.MethodPost, "/agent-runs/run-q4/questions/call-q4",
		map[string]any{"action": "decline"}, p)
	if rec.Code != http.StatusOK {
		t.Fatalf("decline: got %d want 200, body=%s", rec.Code, rec.Body.String())
	}

	// 终态 run 上回答 → 409 question_expired。
	th, err := hs.store.CreateAgentThread(context.Background(), systemdb.AgentThread{ProjectID: "testprj1", Title: "q5"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hs.store.CreateAgentRun(context.Background(), systemdb.AgentRun{
		ID: "run-q5", ThreadID: th.ID, ProjectID: "testprj1",
		Status: systemdb.AgentRunCompleted, StartedAt: time.Now().UTC(), InitiatorID: p.Actor(),
	}); err != nil {
		t.Fatal(err)
	}
	qh.Prepare("run-q5", "call-q5", p.Actor())
	rec = hs.reqAs(http.MethodPost, "/agent-runs/run-q5/questions/call-q5",
		map[string]any{"action": "submit", "answer": "late"}, p)
	if rec.Code != http.StatusConflict {
		t.Fatalf("terminal run answer: got %d want 409, body=%s", rec.Code, rec.Body.String())
	}
}

// assertErrorCode 断言错误信封里的 code。
func assertErrorCode(t *testing.T, body []byte, want string) {
	t.Helper()
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v (%s)", err, body)
	}
	if env.Error.Code != want {
		t.Fatalf("error code = %q, want %q (body=%s)", env.Error.Code, want, body)
	}
}
