// 文件说明：runtime_limits_test.go — gocloudagent/cloudagent 的单元测试（TestRunMaxIterationsReturnsPartialConclusion、TestRunCancelKeepsPartialResponse 等）
//
// 用法
//
//	go test ./gocloudagent/cloudagent -run 'TestRunMaxIterationsReturnsPartialConclusion|TestRunCancelKeepsPartialResponse'
//
// 调用架构
//
//	[上游] internal/agentbridge, internal/agentrun, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cloudagent/runtime_limits_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] callgate.go, callgate_test.go, confirmation.go, confirmation_test.go, errors.go 等 32 个
//
// 主要符号
//
//	type repeatingToolLLM struct{…}
//	(*repeatingToolLLM) Chat(context.Context, string, ChatRequest) (ChatResponse, error)
//	(l *repeatingToolLLM) Stream(ctx context.Context, project string, req ChatRequest) (TokenStream, error)
//	TestRunMaxIterationsReturnsPartialConclusion(t *testing.T)
//	type cancelStream struct{…}
//	(s *cancelStream) Next() (string, bool, error)
//	(*cancelStream) Close() error
//	type cancelLLM struct{…}
//	... 另有 3 个顶层符号

package cloudagent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	einotool "github.com/cloudwego/eino/components/tool"
)

type repeatingToolLLM struct{}

func (*repeatingToolLLM) Chat(context.Context, string, ChatRequest) (ChatResponse, error) {
	return ChatResponse{Content: `TOOL_CALL {"name":"echo","arguments":{}}`}, nil
}
func (l *repeatingToolLLM) Stream(ctx context.Context, project string, req ChatRequest) (TokenStream, error) {
	resp, err := l.Chat(ctx, project, req)
	return &onceStream{content: resp.Content}, err
}

func TestRunMaxIterationsReturnsPartialConclusion(t *testing.T) {
	rt := &Runtime{LLM: &repeatingToolLLM{}, Tools: []einotool.BaseTool{testTool(t, "echo", nil)}, MaxIterations: 1}
	result, err := rt.StartRun(context.Background(), RunRequest{
		ThreadID: "t", RunID: "r", UserText: "run",
		Agent: Agent{ID: "a", Name: "Agent"},
	}, nil)
	if err != nil || result.Reason != "max_iterations" || !strings.Contains(result.Content, "本轮预算已用尽（1 轮模型调用）") {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if strings.Contains(result.Content, "上限") {
		t.Fatalf("budget notice must not read as a failure: %q", result.Content)
	}
}

// 未配置 MaxIterations 时兜底 36：长任务不应因为默认值过小提前收尾。
func TestRunDefaultMaxIterations(t *testing.T) {
	rt := &Runtime{}
	if got := rt.maxIterations(); got != 36 {
		t.Fatalf("maxIterations=%d, want 36", got)
	}
}

type cancelStream struct {
	ctx   context.Context
	first bool
}

func (s *cancelStream) Next() (string, bool, error) {
	if !s.first {
		s.first = true
		return "partial answer", false, nil
	}
	<-s.ctx.Done()
	return "", false, s.ctx.Err()
}
func (*cancelStream) Close() error { return nil }

type cancelLLM struct{}

func (*cancelLLM) Chat(context.Context, string, ChatRequest) (ChatResponse, error) {
	return ChatResponse{}, errors.New("unexpected chat")
}
func (*cancelLLM) Stream(ctx context.Context, _ string, _ ChatRequest) (TokenStream, error) {
	return &cancelStream{ctx: ctx}, nil
}

func TestRunCancelKeepsPartialResponse(t *testing.T) {
	rt := &Runtime{LLM: &cancelLLM{}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result, err := rt.StartRun(ctx, RunRequest{ThreadID: "t", RunID: "r", UserText: "hello", Stream: true,
		Agent: Agent{ID: "a", Name: "General"}}, func(ev Event) {
		if ev.Type == "token" {
			rt.CancelRun("r")
		}
	})
	if !errors.Is(err, context.Canceled) || result.Content != "partial answer" || result.Reason != "canceled" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

// wrapUpLLM 记录每次 Chat 的请求：流式请求（带工具）永远返回工具调用，
// 非流式收尾请求返回一段结论（wrapErr 非空时模拟收尾失败）。
type wrapUpLLM struct {
	mu            sync.Mutex
	requests      []ChatRequest
	wrapErr       error
	wrapTruncated bool
}

func (l *wrapUpLLM) Chat(_ context.Context, _ string, req ChatRequest) (ChatResponse, error) {
	l.mu.Lock()
	l.requests = append(l.requests, req)
	l.mu.Unlock()
	// 文本协议下工具不在 req.Tools 里，而在 system 的协议说明里；带工具的请求永远回工具调用。
	for _, m := range req.Messages {
		if m.Role == "system" && strings.Contains(m.Content, "Available tools") {
			return ChatResponse{Content: `TOOL_CALL {"name":"echo","arguments":{}}`}, nil
		}
	}
	if l.wrapErr != nil {
		return ChatResponse{}, l.wrapErr
	}
	if l.wrapTruncated {
		return ChatResponse{Content: "结论：已执行 1 次工具；下一步：继续。", FinishReason: "length"}, nil
	}
	return ChatResponse{Content: "结论：已执行 1 次工具；下一步：继续。"}, nil
}
func (l *wrapUpLLM) Stream(ctx context.Context, project string, req ChatRequest) (TokenStream, error) {
	resp, err := l.Chat(ctx, project, req)
	return &onceStream{content: resp.Content}, err
}
func (l *wrapUpLLM) last() ChatRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.requests[len(l.requests)-1]
}

// fix-agent-skill-rejection-and-plan-output C1：预算耗尽后追加一次不带工具的收尾，
// 正文含结论；说明以「模型调用轮数」表述。
func TestRunMaxIterationsWrapUpWithoutTools(t *testing.T) {
	llm := &wrapUpLLM{}
	rt := &Runtime{LLM: llm, Tools: []einotool.BaseTool{testTool(t, "echo", nil)}, MaxIterations: 1}
	result, err := rt.StartRun(context.Background(), RunRequest{
		ThreadID: "t", RunID: "r", UserText: "run",
		Agent: Agent{ID: "a", Name: "Agent"},
	}, nil)
	if err != nil || result.Reason != "max_iterations" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if !strings.Contains(result.Content, "结论：已执行 1 次工具") || !strings.Contains(result.Content, "本轮预算已用尽") {
		t.Fatalf("wrap-up conclusion missing: %+v", result)
	}
	last := llm.last()
	if len(last.Tools) != 0 || last.MaxTokens == nil || *last.MaxTokens != wrapUpMaxTokens {
		t.Fatalf("wrap-up request must carry no tools and capped tokens: %+v", last)
	}
	for _, m := range last.Messages {
		if m.Role == "system" && strings.Contains(m.Content, "Available tools") {
			t.Fatalf("wrap-up request must not carry the tool protocol: %+v", last)
		}
	}
	joined := ""
	for _, m := range last.Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "echo") || !strings.Contains(joined, "预算已经用完") {
		t.Fatalf("wrap-up prompt missing transcript/nudge: %s", joined)
	}
}

// 收尾请求自身失败：保留既有结果，不报错。
func TestRunMaxIterationsWrapUpFailureKeepsResult(t *testing.T) {
	llm := &wrapUpLLM{wrapErr: errors.New("upstream down")}
	rt := &Runtime{LLM: llm, Tools: []einotool.BaseTool{testTool(t, "echo", nil)}, MaxIterations: 1}
	result, err := rt.StartRun(context.Background(), RunRequest{ThreadID: "t", RunID: "r", UserText: "run", Agent: Agent{ID: "a", Name: "Agent"}}, nil)
	if err != nil || result.Reason != "max_iterations" || !strings.Contains(result.Content, "本轮预算已用尽") {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

// 取消的 run 不发起收尾：wrapCalls 统计不带工具的 Chat（即收尾）次数。
type cancelWrapLLM struct {
	cancelLLM
	wrapCalls int32
}

func (l *cancelWrapLLM) Chat(ctx context.Context, scope string, req ChatRequest) (ChatResponse, error) {
	if len(req.Tools) == 0 {
		atomic.AddInt32(&l.wrapCalls, 1)
	}
	return l.cancelLLM.Chat(ctx, scope, req)
}

func TestRunCanceledNeverWrapsUp(t *testing.T) {
	llm := &cancelWrapLLM{}
	rt := &Runtime{LLM: llm}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := rt.StartRun(ctx, RunRequest{ThreadID: "t", RunID: "r", UserText: "hello", Stream: true, Agent: Agent{ID: "a", Name: "General"}}, func(ev Event) {
		if ev.Type == "token" {
			rt.CancelRun("r")
		}
	})
	if !errors.Is(err, context.Canceled) || atomic.LoadInt32(&llm.wrapCalls) != 0 {
		t.Fatalf("err=%v wrap-up calls=%d", err, llm.wrapCalls)
	}
}

// 收尾结论被 max_tokens 截断时仍采用已有正文（真实 run：长结论撞到 600 token 上限后整段丢失）。
func TestRunMaxIterationsWrapUpUsesTruncatedConclusion(t *testing.T) {
	llm := &wrapUpLLM{wrapTruncated: true}
	rt := &Runtime{LLM: llm, Tools: []einotool.BaseTool{testTool(t, "echo", nil)}, MaxIterations: 1}
	result, err := rt.StartRun(context.Background(), RunRequest{ThreadID: "t", RunID: "r", UserText: "run", Agent: Agent{ID: "a", Name: "Agent"}}, nil)
	if err != nil || !strings.Contains(result.Content, "结论：已执行 1 次工具") || result.Reason != "max_iterations" {
		t.Fatalf("truncated wrap-up must still be used: %+v err=%v", result, err)
	}
}
