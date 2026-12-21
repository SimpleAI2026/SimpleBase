package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

type stubQuestionWaiter struct {
	fn func(ctx context.Context, runID, callID, initiator string, q cloudagent.Question, timeout time.Duration) (cloudagent.Answer, error)
}

func (s stubQuestionWaiter) Ask(ctx context.Context, runID, callID, initiator string, q cloudagent.Question, timeout time.Duration) (cloudagent.Answer, error) {
	return s.fn(ctx, runID, callID, initiator, q, timeout)
}

func TestAskUserToolValidationInteractiveHeadlessAndCancel(t *testing.T) {
	var emitted []cloudagent.Event
	emit := func(ev cloudagent.Event) { emitted = append(emitted, ev) }

	provider := &RuntimeProvider{
		Questions: stubQuestionWaiter{fn: func(ctx context.Context, runID, callID, initiator string, q cloudagent.Question, timeout time.Duration) (cloudagent.Answer, error) {
			if q.Body != "选哪种风格？\n\n首页需要确认" || len(q.Options) != 1 || q.Options[0].ID != "jd" {
				return cloudagent.Answer{}, errors.New("unexpected question payload")
			}
			return cloudagent.Answer{OptionID: "jd", Text: "京东红"}, nil
		}},
		QuestionTimeout: 5 * time.Minute,
	}

	req := cloudagent.RunRequest{
		RunID:   "run-1",
		Subject: "user:alice",
		Context: RunContext{ProjectID: "p1", Principal: auth.Principal{UserID: "alice"}},
	}
	set, err := provider.MCPTools(req)
	if err != nil {
		t.Fatalf("MCPTools: %v", err)
	}
	tool, ok := set.Find("ask_user")
	if !ok || !tool.ReadOnly {
		t.Fatalf("ask_user tool missing or not readonly: ok=%v tool=%+v", ok, tool)
	}

	// 参数校验：question 必填。
	runCtx := cloudagent.WithRunContext(context.Background(), cloudagent.RunContext{RunID: "run-1", Emit: emit})
	if _, err := tool.Invoke(runCtx, `{}`); err == nil || !strings.Contains(err.Error(), "question is required") {
		t.Fatalf("empty question err = %v", err)
	}

	// 正常回答：发出 question_required / question_resolved 并返回答案 JSON。
	out, err := tool.Invoke(runCtx, `{"title":"风格确认","question":"选哪种风格？","context":"首页需要确认","options":[{"id":"jd","label":"京东风格"}]}`)
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("unmarshal output: %v (%s)", err, out)
	}
	if decoded["option_id"] != "jd" || decoded["answer"] != "京东红" {
		t.Fatalf("decoded = %+v", decoded)
	}
	if len(emitted) != 2 || emitted[0].Type != cloudagent.EventTypeQuestionRequired || emitted[1].Type != cloudagent.EventTypeQuestionResolved {
		t.Fatalf("emitted = %+v", emitted)
	}

	// headless 直接不可用，不触发 Waiter，也不发事件。
	emitted = nil
	headlessReq := req
	headlessReq.Headless = true
	hSet, err := provider.MCPTools(headlessReq)
	if err != nil {
		t.Fatalf("MCPTools(headless): %v", err)
	}
	hTool, _ := hSet.Find("ask_user")
	hOut, err := hTool.Invoke(runCtx, `{"question":"anyone there?"}`)
	if err != nil {
		t.Fatalf("Invoke(headless): %v", err)
	}
	if !strings.Contains(hOut, `"unavailable":true`) || len(emitted) != 0 {
		t.Fatalf("headless out=%s emitted=%+v", hOut, emitted)
	}

	// 等待期间上下文取消。
	cancelProvider := &RuntimeProvider{
		Questions: stubQuestionWaiter{fn: func(ctx context.Context, _ string, _ string, _ string, _ cloudagent.Question, _ time.Duration) (cloudagent.Answer, error) {
			<-ctx.Done()
			return cloudagent.Answer{}, ctx.Err()
		}},
	}
	cSet, _ := cancelProvider.MCPTools(req)
	cTool, _ := cSet.Find("ask_user")
	cctx, cancel := context.WithCancel(runCtx)
	cancel()
	if _, err := cTool.Invoke(cctx, `{"question":"wait?"}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v, want Canceled", err)
	}
}
