// 文件说明：runtime_test.go — cloudagent Runtime：StartRun 成功/失败、准备与清理、环境白名单、错误映射、事件终态、线程占用与超时
//
// 用法
//
//	GOWORK=off go test ./cloudagent -run 'TestRuntime|TestStartRun|TestWrapACPError|TestPrepare|TestBuildEnv|TestCollector'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/cloudagent/runtime_test.go
//	         │ 依赖
//	         ▼
//	[下游] cloudagent/runtime.go, gocloudagent/acp

package cloudagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
)

type eventRecorder struct {
	mu     sync.Mutex
	events []Event
}

func (r *eventRecorder) emit(ev Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

func (r *eventRecorder) all() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

func (r *eventRecorder) find(typ string) []Event {
	var out []Event
	for _, ev := range r.all() {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

type capturedLogEntry struct {
	msg    string
	fields map[string]any
}

// captureLogger 把 Tracer 的结构化字段收集成 map，便于断言日志只含元数据。
type captureLogger struct {
	mu      sync.Mutex
	entries []capturedLogEntry
}

func (l *captureLogger) record(msg string, fields []zap.Field) {
	enc := zapcore.NewMapObjectEncoder()
	for _, f := range fields {
		f.AddTo(enc)
	}
	l.mu.Lock()
	l.entries = append(l.entries, capturedLogEntry{msg: msg, fields: enc.Fields})
	l.mu.Unlock()
}

func (l *captureLogger) Debug(msg string, fields ...zap.Field) { l.record(msg, fields) }
func (l *captureLogger) Info(msg string, fields ...zap.Field)  { l.record(msg, fields) }
func (l *captureLogger) Warn(msg string, fields ...zap.Field)  { l.record(msg, fields) }
func (l *captureLogger) Error(msg string, fields ...zap.Field) { l.record(msg, fields) }

func (l *captureLogger) find(msg string) []capturedLogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []capturedLogEntry
	for _, e := range l.entries {
		if e.msg == msg {
			out = append(out, e)
		}
	}
	return out
}

func (l *captureLogger) all() []capturedLogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]capturedLogEntry(nil), l.entries...)
}

type fakeExecutor struct {
	mu     sync.Mutex
	calls  int
	inputs []ExecutorInput
	fn     func(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error)
}

func (f *fakeExecutor) Run(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
	f.mu.Lock()
	f.calls++
	f.inputs = append(f.inputs, in)
	f.mu.Unlock()
	if f.fn != nil {
		return f.fn(ctx, in, emit)
	}
	return ExecutorResult{}, nil
}

func (f *fakeExecutor) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func defaultPrep() RunPreparation {
	return RunPreparation{
		Model:       "gpt-test",
		Instruction: "provider-system",
		Endpoint: ModelEndpoint{
			Mode: "gateway", BaseURL: "http://127.0.0.1:1/v1", Model: "gpt-test",
			EnvKey: "OPENAI_API_KEY", Provider: "openai", Framework: "codex-acp",
		},
		SecretEnv:   []string{"OPENAI_API_KEY=sk-test-0123456789"},
		ModelEnv:    []string{"MODEL=gpt-test"},
		MCPServers:  []MCPServer{{Type: "http", Name: "simplebase", URL: "http://127.0.0.1/mcp"}},
		SandboxMode: "read-only",
		Guardrails:  GuardrailLimits{Warn: 2, Pause: 4},
	}
}

func testRunRequest() RunRequest {
	return RunRequest{
		Agent:       Agent{ID: "agent-1", Module: "sql", SystemPrompt: "base-system"},
		ThreadID:    "thread-1",
		RunID:       "run-1",
		UserText:    "hello",
		Instruction: "user-instruction",
	}
}

func newRuntimeForTest(t *testing.T, prep RunPreparation, providerErr error, fn func(context.Context, ExecutorInput, acp.EmitFunc) (ExecutorResult, error)) (*Runtime, *fakeExecutor, *recordingProvider) {
	t.Helper()
	fake := &fakeExecutor{fn: fn}
	provider := &recordingProvider{prep: prep, err: providerErr}
	rt := &Runtime{
		Provider:      provider,
		Executor:      fake,
		Options:       RunOptions{WorkspaceRoot: t.TempDir(), CodexPath: "codex-test"},
		RunTimeout:    5 * time.Second,
		RunTimeoutMax: 10 * time.Second,
	}
	return rt, fake, provider
}

type recordingProvider struct {
	mu    sync.Mutex
	calls int
	req   RunRequest
	prep  RunPreparation
	err   error
}

func (p *recordingProvider) Prepare(_ context.Context, req RunRequest, _ func(Event)) (RunPreparation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.req = req
	return p.prep, p.err
}

func TestStartRunSuccess(t *testing.T) {
	t.Setenv("SIMPLEBASE_TOKEN", "host-secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("TZ", "UTC")
	prep := defaultPrep()
	prep.Notes = []string{"note-1", "note-2"}
	var cleanupCalls int
	prep.Cleanup = func() { cleanupCalls++ }
	var toolCallbacks []string
	prep.OnToolCall = func(callID string) { toolCallbacks = append(toolCallbacks, callID) }

	rec := &eventRecorder{}
	var workSeen string
	var inputSeen ExecutorInput
	fn := func(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
		workSeen = in.WorkDir
		inputSeen = in
		if info, err := os.Stat(in.WorkDir); err != nil || !info.IsDir() {
			t.Errorf("work dir missing during run: %v", err)
		}
		if rc, ok := RunContextFrom(ctx); !ok || rc.RunID != "run-1" || rc.ThreadID != "thread-1" || rc.Value != "opaque" || rc.Emit == nil {
			t.Errorf("run context = %+v ok=%v", rc, ok)
		}
		emit(acp.Event{Type: acp.EventToken, Content: "hello "})
		emit(acp.Event{Type: acp.EventToolCall, CallID: "c1", Name: "query", Arguments: `{"sql":"select 1"}`})
		emit(acp.Event{Type: acp.EventToolResult, CallID: "c1", Name: "query", Content: "1"})
		emit(acp.Event{Type: acp.EventToken, Content: "world"})
		emit(acp.Event{Type: acp.EventEnd, Reason: "stop"})
		return ExecutorResult{
			Content:   "hello world",
			Usage:     acp.Usage{PromptTokens: 10, CompletionTokens: 5, CachedTokens: 2, ReasoningTokens: 1},
			Framework: "codex-acp",
			Model:     "gpt-test",
		}, nil
	}
	rt, fake, provider := newRuntimeForTest(t, prep, nil, fn)
	rt.Options.Wrapper = []string{"hostwrap", "--"}
	req := testRunRequest()
	req.Context = "opaque"
	req.Headless = true
	parent := rt.Options.WorkspaceRoot

	res, err := rt.StartRun(context.Background(), req, rec.emit)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if provider.calls != 1 || provider.req.RunID != "run-1" {
		t.Fatalf("provider calls=%d req=%+v", provider.calls, provider.req)
	}
	if fake.count() != 1 {
		t.Fatalf("executor calls = %d", fake.count())
	}
	if res.Content != "hello world" || res.PromptTokens != 10 || res.CompletionTokens != 5 ||
		res.ReasoningTokens != 1 || res.CachedTokens != 2 || res.ToolCalls != 1 || res.Reason != "stop" ||
		res.Framework != "codex-acp" || res.Model != "gpt-test" || res.Provider != "openai" || res.LLMMode != "gateway" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(res.ToolCallsJSON, `"call_id":"c1"`) || !strings.Contains(res.ToolCallsJSON, `"name":"query"`) {
		t.Fatalf("ToolCallsJSON = %s", res.ToolCallsJSON)
	}
	if cleanupCalls != 1 {
		t.Fatalf("cleanup calls = %d, want 1", cleanupCalls)
	}
	if len(toolCallbacks) != 1 || toolCallbacks[0] != "c1" {
		t.Fatalf("OnToolCall = %v", toolCallbacks)
	}
	if _, err := os.Stat(workSeen); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("work dir not cleaned: %v", err)
	}
	if _, err := os.Stat(parent); err != nil {
		t.Fatalf("workspace parent removed: %v", err)
	}
	// 执行入参：布局、env 白名单、指令与选项。
	if inputSeen.RunID != "run-1" || inputSeen.UserText != "hello" || !strings.Contains(inputSeen.Instruction, "user-instruction") ||
		!strings.Contains(inputSeen.Instruction, "provider-system") || !strings.Contains(inputSeen.Instruction, "Tool status:\n- note-1\n- note-2") {
		t.Fatalf("executor input = %+v", inputSeen)
	}
	if inputSeen.SandboxMode != "read-only" || inputSeen.Guardrails != (GuardrailLimits{Warn: 2, Pause: 4}) || !inputSeen.Headless {
		t.Fatalf("executor options = %+v", inputSeen)
	}
	if inputSeen.CodexHome != filepath.Join(filepath.Dir(workSeen), "codex_home") ||
		inputSeen.TmpDir != filepath.Join(filepath.Dir(workSeen), "tmp") {
		t.Fatalf("layout = %s home=%s tmp=%s", workSeen, inputSeen.CodexHome, inputSeen.TmpDir)
	}
	envText := strings.Join(inputSeen.Env, "\n")
	for _, want := range []string{"OPENAI_API_KEY=sk-test-0123456789", "MODEL=gpt-test", "CODEX_PATH=codex-test", "LANG=en_US.UTF-8", "TZ=UTC", "PATH="} {
		if !strings.Contains(envText, want) {
			t.Fatalf("env missing %q: %s", want, envText)
		}
	}
	for _, banned := range []string{"SIMPLEBASE_TOKEN", "AWS_SECRET_ACCESS_KEY", "aws-secret", "host-secret"} {
		if strings.Contains(envText, banned) {
			t.Fatalf("env leaked %q: %s", banned, envText)
		}
	}
	if len(inputSeen.Wrapper) != 2 || inputSeen.Wrapper[0] != "hostwrap" {
		t.Fatalf("wrapper = %v", inputSeen.Wrapper)
	}
	if len(inputSeen.MCPServers) != 1 || inputSeen.MCPServers[0].Name != "simplebase" {
		t.Fatalf("mcp = %+v", inputSeen.MCPServers)
	}
	// 转发事件保留 RunID，且保留 end/stop 帧。
	tokens := rec.find("token")
	if len(tokens) != 2 || tokens[0].Content != "hello " || tokens[1].Content != "world" {
		t.Fatalf("token events = %+v", tokens)
	}
	for _, ev := range rec.all() {
		if ev.RunID != "run-1" {
			t.Fatalf("event missing run id: %+v", ev)
		}
	}
	ends := rec.find("end")
	if len(ends) != 1 || ends[0].Reason != "stop" {
		t.Fatalf("end events = %+v", ends)
	}
	// 线程占用已释放。
	if rt.IsRunActive("run-1") {
		t.Fatal("run still active after StartRun")
	}
	if err := rt.ClaimThread("thread-1", "another-run"); err != nil {
		t.Fatalf("thread still locked: %v", err)
	}
	rt.ReleaseThread("thread-1", "another-run")
}

func TestStartRunUsesExplicitWorkRootOverride(t *testing.T) {
	prep := defaultPrep()
	override := t.TempDir()
	prep.WorkRoot = override
	var workSeen string
	rt, _, _ := newRuntimeForTest(t, prep, nil, func(_ context.Context, in ExecutorInput, _ acp.EmitFunc) (ExecutorResult, error) {
		workSeen = in.WorkDir
		return ExecutorResult{Content: "ok"}, nil
	})
	if _, err := rt.StartRun(context.Background(), testRunRequest(), nil); err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if !strings.HasPrefix(workSeen, override) {
		t.Fatalf("work dir = %s, want under override %s", workSeen, override)
	}
	if _, err := os.Stat(workSeen); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("work dir not cleaned: %v", err)
	}
}

func TestStartRunPrepareFailureCleansUpAndSkipsExecutor(t *testing.T) {
	prep := defaultPrep()
	var cleanupCalls int
	prep.Cleanup = func() { cleanupCalls++ }
	providerErr := &RunError{Code: "llm_not_configured", Message: "项目模型未配置"}
	rt, fake, _ := newRuntimeForTest(t, prep, providerErr, nil)
	_, err := rt.StartRun(context.Background(), testRunRequest(), nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != "llm_not_configured" {
		t.Fatalf("err = %v, want llm_not_configured", err)
	}
	if fake.count() != 0 {
		t.Fatalf("executor called %d times after prepare failure", fake.count())
	}
	if cleanupCalls != 1 {
		t.Fatalf("cleanup calls = %d, want 1", cleanupCalls)
	}
}

func TestStartRunLLMNotConfigured(t *testing.T) {
	prep := defaultPrep()
	prep.Endpoint.BaseURL = ""
	var cleanupCalls int
	prep.Cleanup = func() { cleanupCalls++ }
	rt, fake, _ := newRuntimeForTest(t, prep, nil, nil)
	res, err := rt.StartRun(context.Background(), testRunRequest(), nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != "llm_not_configured" {
		t.Fatalf("err = %v, want llm_not_configured", err)
	}
	if res.Content != "" {
		t.Fatalf("result = %+v", res)
	}
	if fake.count() != 0 {
		t.Fatal("executor called without model endpoint")
	}
	if cleanupCalls != 1 {
		t.Fatalf("cleanup calls = %d, want 1", cleanupCalls)
	}
}

func TestStartRunExecutorErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name      string
		runErr    error
		code      string
		retryable bool
		resumable bool
		reason    string
	}{
		{"subprocess exit", &acp.RunError{Code: "subprocess_exit", Message: "gone"}, "subprocess_exit", true, true, "error"},
		{"queue overflow", &acp.RunError{Code: "queue_overflow", Message: "full"}, "queue_overflow", true, true, "error"},
		{"unauthorized", &acp.RunError{Code: "llm_unauthorized", Message: "bad key"}, "llm_auth_failed", false, false, "error"},
		{"provider incompatible", &acp.RunError{Code: "llm_provider_incompatible", Message: "no responses"}, "llm_provider_incompatible", false, false, "error"},
		{"handshake typed", &acp.HandshakeError{Stage: "session/new", Err: errors.New("nope")}, "acp_handshake_failed", true, false, "error"},
		{"handshake string fallback", fmt.Errorf("acp: initialize: %w", context.DeadlineExceeded), "acp_handshake_failed", true, false, "error"},
		{"missing binary", fmt.Errorf("acp: start agent: %w", errors.New("executable file not found")), "acp_unavailable", false, false, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(context.Context, ExecutorInput, acp.EmitFunc) (ExecutorResult, error) {
				return ExecutorResult{}, tc.runErr
			})
			res, err := rt.StartRun(context.Background(), testRunRequest(), nil)
			var re *RunError
			if !errors.As(err, &re) || re.Code != tc.code {
				t.Fatalf("err = %v, want code %s", err, tc.code)
			}
			if re.Retryable != tc.retryable || re.Resumable != tc.resumable {
				t.Fatalf("flags = %v/%v, want %v/%v", re.Retryable, re.Resumable, tc.retryable, tc.resumable)
			}
			if res.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", res.Reason, tc.reason)
			}
		})
	}
}

func TestStartRunCanceledAndDeadline(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
		is     error
	}{
		{"canceled", context.Canceled, "canceled", context.Canceled},
		{"deadline", context.DeadlineExceeded, "timeout", context.DeadlineExceeded},
		{"generic", errors.New("boom"), "error", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(context.Context, ExecutorInput, acp.EmitFunc) (ExecutorResult, error) {
				return ExecutorResult{}, tc.err
			})
			res, err := rt.StartRun(context.Background(), testRunRequest(), nil)
			if res.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", res.Reason, tc.reason)
			}
			if tc.is != nil {
				if !errors.Is(err, tc.is) {
					t.Fatalf("err = %v, want %v", err, tc.is)
				}
			} else if err == nil {
				t.Fatal("generic error was swallowed")
			}
		})
	}
}

func TestWrapACPErrorTable(t *testing.T) {
	secret := "api_key=sk-secret-0123456789"
	for _, tc := range []struct {
		name      string
		in        error
		code      string
		retryable bool
		resumable bool
	}{
		{"nil", nil, "", false, false},
		{"subprocess exit", &acp.RunError{Code: "subprocess_exit", Message: "x"}, "subprocess_exit", true, true},
		{"queue overflow", &acp.RunError{Code: "queue_overflow", Message: "x"}, "queue_overflow", true, true},
		{"unauthorized", &acp.RunError{Code: "llm_unauthorized", Message: "x"}, "llm_auth_failed", false, false},
		{"provider incompatible", &acp.RunError{Code: "llm_provider_incompatible", Message: "x"}, "llm_provider_incompatible", false, false},
		{"unknown run error passthrough", &acp.RunError{Code: "custom_code", Message: secret}, "custom_code", true, true},
		{"handshake typed", &acp.HandshakeError{Stage: "initialize", Err: errors.New("x")}, "acp_handshake_failed", true, false},
		{"handshake beats deadline", fmt.Errorf("wrap: %w", &acp.HandshakeError{Stage: "initialize", Err: context.DeadlineExceeded}), "acp_handshake_failed", true, false},
		{"handshake string fallback", errors.New("acp: session/new: boom"), "acp_handshake_failed", true, false},
		{"start agent", errors.New("acp: start agent: not found"), "acp_unavailable", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := wrapACPError(tc.in)
			if tc.code == "" {
				if out != nil {
					t.Fatalf("wrapACPError(nil) = %v, want nil", out)
				}
				return
			}
			var re *RunError
			if !errors.As(out, &re) || re.Code != tc.code {
				t.Fatalf("wrapACPError = %v, want code %s", out, tc.code)
			}
			if re.Retryable != tc.retryable || re.Resumable != tc.resumable {
				t.Fatalf("flags = %v/%v, want %v/%v", re.Retryable, re.Resumable, tc.retryable, tc.resumable)
			}
			if strings.Contains(re.Message, "sk-secret") {
				t.Fatalf("secret leaked in message: %q", re.Message)
			}
		})
	}
	// 取消与普通错误保持原类型。
	if out := wrapACPError(context.Canceled); !errors.Is(out, context.Canceled) {
		t.Fatalf("canceled = %v", out)
	}
	if out := wrapACPError(errors.New("plain")); out == nil || out.Error() != "plain" {
		t.Fatalf("plain = %v", out)
	}
}

// TestWrapACPErrorHandshakeDetail 锁定握手失败文案：必须带阶段与脱敏后的原因，
// 否则用户只看到「请检查实例配置」，无法判断是二进制缺失还是上游拒绝。
func TestWrapACPErrorHandshakeDetail(t *testing.T) {
	secret := "sk-secret-0123456789"
	cases := []struct {
		name string
		in   *acp.HandshakeError
		want []string
	}{
		{"stage and reason", &acp.HandshakeError{Stage: "session/new", Err: errors.New("unexpected status 401: x")}, []string{"session/new", "401"}},
		{"reason redacted", &acp.HandshakeError{Stage: "initialize", Err: errors.New("env OPENAI_API_KEY=" + secret)}, []string{"initialize"}},
		{"stage only", &acp.HandshakeError{Stage: "session/resume"}, []string{"session/resume"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var re *RunError
			if !errors.As(wrapACPError(tc.in), &re) {
				t.Fatalf("wrapACPError = %v, want RunError", wrapACPError(tc.in))
			}
			if re.Code != "acp_handshake_failed" {
				t.Fatalf("code = %q", re.Code)
			}
			for _, part := range tc.want {
				if !strings.Contains(re.Message, part) {
					t.Fatalf("message = %q, want it to contain %q", re.Message, part)
				}
			}
			if strings.Contains(re.Message, secret) {
				t.Fatalf("secret leaked in message: %q", re.Message)
			}
		})
	}
}

func TestStartRunEventErrorDrivesFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		emit        func(acp.EmitFunc)
		promptErr   error
		code        string
		messagePart string
		retryable   bool
		resumable   bool
		hasErrEvent bool
	}{
		{
			name: "401 event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "llm_unauthorized", Message: "bad credentials"})
				emit(acp.Event{Type: acp.EventEnd, Reason: "error", Code: "llm_unauthorized"})
			},
			code: "llm_auth_failed", hasErrEvent: true,
		},
		{
			name: "404 event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "llm_provider_incompatible", Message: "not supported"})
				emit(acp.Event{Type: acp.EventEnd, Reason: "error", Code: "llm_provider_incompatible"})
			},
			code: "llm_provider_incompatible", hasErrEvent: true,
		},
		{
			name: "max tokens event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "agent_error", Message: "模型输出达到长度上限"})
				emit(acp.Event{Type: acp.EventEnd, Reason: "error", Code: "agent_error"})
			},
			code:        "llm_upstream_error",
			messagePart: "长度上限",
			retryable:   true,
			resumable:   true,
			hasErrEvent: true,
		},
		{
			name: "end error without error event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventEnd, Reason: "error", Code: "llm_provider_incompatible"})
			},
			code: "llm_provider_incompatible",
		},
		{
			name: "subprocess exit event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "subprocess_exit", Message: "closed"})
			},
			code: "subprocess_exit", retryable: true, resumable: true, hasErrEvent: true,
		},
		{
			name: "queue overflow event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "queue_overflow", Message: "full"})
			},
			code: "queue_overflow", retryable: true, resumable: true, hasErrEvent: true,
		},
		{
			name: "handshake event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "acp_handshake_failed", Message: "bad handshake"})
			},
			code: "acp_handshake_failed", retryable: true, hasErrEvent: true,
		},
		{
			name: "empty code event",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Message: "mystery failure"})
			},
			code: "llm_upstream_error", messagePart: "mystery failure", retryable: true, resumable: true, hasErrEvent: true,
		},
		{
			name: "specific prompt error wins",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "llm_unauthorized", Message: "bad credentials"})
			},
			promptErr: &acp.RunError{Code: "subprocess_exit", Message: "gone"},
			code:      "subprocess_exit", retryable: true, resumable: true, hasErrEvent: true,
		},
		{
			name: "event error beats raw protocol error",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "llm_unauthorized", Message: "bad credentials"})
			},
			promptErr: errors.New("rpc boom"),
			code:      "llm_auth_failed", hasErrEvent: true,
		},
		{
			name: "event message is redacted",
			emit: func(emit acp.EmitFunc) {
				emit(acp.Event{Type: acp.EventError, Code: "agent_error", Message: "failed with api_key=sk-leak-0123456789"})
			},
			code:        "llm_upstream_error",
			messagePart: "[REDACTED]",
			retryable:   true,
			resumable:   true,
			hasErrEvent: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &eventRecorder{}
			rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(_ context.Context, _ ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
				tc.emit(emit)
				return ExecutorResult{Content: "partial"}, tc.promptErr
			})
			res, err := rt.StartRun(context.Background(), testRunRequest(), rec.emit)
			var re *RunError
			if !errors.As(err, &re) || re.Code != tc.code {
				t.Fatalf("err = %v, want code %s", err, tc.code)
			}
			if tc.messagePart != "" && !strings.Contains(re.Message, tc.messagePart) {
				t.Fatalf("message = %q, want contains %q", re.Message, tc.messagePart)
			}
			if re.Retryable != tc.retryable || re.Resumable != tc.resumable {
				t.Fatalf("flags = %v/%v, want %v/%v", re.Retryable, re.Resumable, tc.retryable, tc.resumable)
			}
			if res.Reason != "error" {
				t.Fatalf("result reason = %q, want error", res.Reason)
			}
			if strings.Contains(re.Message, "sk-leak") {
				t.Fatalf("secret leaked in error message: %q", re.Message)
			}
			// SSE 兼容：事件层仍收到原始错误码与 error/end 帧。
			errs := rec.find("error")
			if tc.hasErrEvent && len(errs) != 1 {
				t.Fatalf("cloudagent error events = %+v", errs)
			}
			if !tc.hasErrEvent && len(errs) != 0 {
				t.Fatalf("unexpected error events = %+v", errs)
			}
			for _, ev := range rec.find("error") {
				if tc.name != "empty code event" && ev.Code == "" {
					t.Fatalf("error event lost code: %+v", ev)
				}
				if strings.Contains(ev.Message, "sk-leak") {
					t.Fatalf("event message not redacted: %+v", ev)
				}
			}
		})
	}
}

func TestStartRunGuardrailPauseAndWarning(t *testing.T) {
	t.Run("pause wins over executor error", func(t *testing.T) {
		rec := &eventRecorder{}
		rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(_ context.Context, _ ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
			emit(acp.Event{Type: acp.EventGuardrail, GuardrailKind: "pause", GuardrailCount: 3, GuardrailTool: "read", CallID: "c1", Name: "read", Message: "连续相同调用 3 次"})
			emit(acp.Event{Type: acp.EventEnd, Reason: "stop"})
			return ExecutorResult{}, errors.New("late failure")
		})
		res, err := rt.StartRun(context.Background(), testRunRequest(), rec.emit)
		var re *RunError
		if !errors.As(err, &re) || re.Code != "guardrail_paused" {
			t.Fatalf("err = %v, want guardrail_paused", err)
		}
		if !strings.Contains(re.Message, "重复调用 `read` 3 次") {
			t.Fatalf("guardrail message missing tool/count diagnostic: %q", re.Message)
		}
		if res.Reason != "guardrail" {
			t.Fatalf("reason = %q, want guardrail", res.Reason)
		}
		if res.GuardrailKind != "pause" || res.GuardrailTool != "read" || res.GuardrailCount != 3 {
			t.Fatalf("guardrail metadata = %s/%s/%d", res.GuardrailKind, res.GuardrailTool, res.GuardrailCount)
		}
		warns := rec.find("guardrail_warning")
		if len(warns) != 1 || warns[0].GuardrailKind != "pause" || warns[0].GuardrailCount != 3 || warns[0].GuardrailTool != "read" {
			t.Fatalf("guardrail events = %+v", warns)
		}
	})
	t.Run("warn only keeps run success", func(t *testing.T) {
		rec := &eventRecorder{}
		rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(_ context.Context, _ ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
			emit(acp.Event{Type: acp.EventGuardrail, GuardrailKind: "warn", GuardrailCount: 2, GuardrailTool: "read"})
			emit(acp.Event{Type: acp.EventEnd, Reason: "stop"})
			return ExecutorResult{Content: "ok"}, nil
		})
		res, err := rt.StartRun(context.Background(), testRunRequest(), rec.emit)
		if err != nil || res.Reason != "stop" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if len(rec.find("guardrail_warning")) != 1 {
			t.Fatalf("warning events = %+v", rec.find("guardrail_warning"))
		}
	})
}

func TestStartRunGuardrailFinishLogFields(t *testing.T) {
	logger := &captureLogger{}
	rec := &eventRecorder{}
	rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(_ context.Context, _ ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
		emit(acp.Event{Type: acp.EventToken, Content: "SECRET_BODY_MUST_NOT_LEAK"})
		emit(acp.Event{Type: acp.EventToolCall, CallID: "c1", Name: "read", Arguments: `{"path":"SECRET_ARGS_MUST_NOT_LEAK"}`})
		emit(acp.Event{
			Type: acp.EventGuardrail, GuardrailKind: "pause", GuardrailCount: 8, GuardrailTool: "mcp__runtime__get_goal",
			CallID: "c1", Name: "read", Message: "guardrail triggered",
		})
		emit(acp.Event{Type: acp.EventEnd, Reason: "stop"})
		return ExecutorResult{Content: "SECRET_BODY_MUST_NOT_LEAK"}, nil
	})
	rt.Logger = logger

	_, err := rt.StartRun(context.Background(), testRunRequest(), rec.emit)
	var re *RunError
	if !errors.As(err, &re) || re.Code != "guardrail_paused" {
		t.Fatalf("err = %v, want guardrail_paused", err)
	}
	if !strings.Contains(re.Message, "重复调用 `mcp__runtime__get_goal` 8 次") {
		t.Fatalf("message missing diagnostic: %q", re.Message)
	}
	finishes := logger.find("gocloudagent: run finish")
	if len(finishes) != 1 {
		t.Fatalf("run finish entries = %+v", finishes)
	}
	fields := finishes[0].fields
	if fields["reason"] != "guardrail" || fields["guardrail_kind"] != "pause" ||
		fields["guardrail_tool"] != "mcp__runtime__get_goal" || fields["guardrail_count"] != int64(8) {
		t.Fatalf("run finish fields = %+v", fields)
	}
	for _, entry := range logger.all() {
		for key, value := range entry.fields {
			text := fmt.Sprint(value)
			if strings.Contains(text, "SECRET_BODY_MUST_NOT_LEAK") || strings.Contains(text, "SECRET_ARGS_MUST_NOT_LEAK") {
				t.Fatalf("log leaked content/arguments in %s.%s = %q", entry.msg, key, text)
			}
			switch key {
			case "arguments", "content", "body", "request", "headers":
				t.Fatalf("log field %q must not carry payload: %s", key, entry.msg)
			}
		}
	}
}

func TestStartRunIdleTimeout(t *testing.T) {
	rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(ctx context.Context, _ ExecutorInput, _ acp.EmitFunc) (ExecutorResult, error) {
		<-ctx.Done()
		return ExecutorResult{}, ctx.Err()
	})
	rt.RunTimeout = 50 * time.Millisecond
	rt.RunTimeoutMax = 500 * time.Millisecond
	res, err := rt.StartRun(context.Background(), testRunRequest(), nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != RunErrorCodeRunTimeout || !re.Retryable || !re.Resumable {
		t.Fatalf("err = %v, want run_timeout", err)
	}
	if res.Reason != "timeout" {
		t.Fatalf("reason = %q, want timeout", res.Reason)
	}
}

func TestStartRunHardTimeoutWithProgress(t *testing.T) {
	rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(ctx context.Context, _ ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return ExecutorResult{}, ctx.Err()
			case <-ticker.C:
				emit(acp.Event{Type: acp.EventToken, Content: "x"})
			}
		}
	})
	rt.RunTimeout = 100 * time.Millisecond
	rt.RunTimeoutMax = 220 * time.Millisecond
	res, err := rt.StartRun(context.Background(), testRunRequest(), nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != RunErrorCodeRunTimeout {
		t.Fatalf("err = %v, want run_timeout", err)
	}
	if res.Reason != "timeout" {
		t.Fatalf("reason = %q, want timeout", res.Reason)
	}
}

func TestStartRunThreadBusyAndCancel(t *testing.T) {
	started := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(ctx context.Context, _ ExecutorInput, _ acp.EmitFunc) (ExecutorResult, error) {
		mu.Lock()
		n := calls
		calls++
		mu.Unlock()
		if n == 0 {
			close(started)
			<-ctx.Done()
			return ExecutorResult{}, ctx.Err()
		}
		return ExecutorResult{Content: "ok"}, nil
	})
	type runOut struct {
		res RunResult
		err error
	}
	first := make(chan runOut, 1)
	go func() {
		req := testRunRequest()
		res, err := rt.StartRun(context.Background(), req, nil)
		first <- runOut{res, err}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first run did not start")
	}
	if !rt.IsRunActive("run-1") {
		t.Fatal("run not active while executing")
	}
	secondReq := testRunRequest()
	secondReq.RunID = "run-2"
	_, err := rt.StartRun(context.Background(), secondReq, nil)
	if !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("second StartRun = %v, want ErrThreadBusy", err)
	}
	if got := ClassifyError(err); got == nil || got.Code != "agent_thread_busy" {
		t.Fatalf("classify thread busy = %+v", got)
	}
	if !rt.CancelRun("run-1") {
		t.Fatal("CancelRun returned false for active run")
	}
	select {
	case out := <-first:
		if !errors.Is(out.err, context.Canceled) || out.res.Reason != "canceled" {
			t.Fatalf("first run = res=%+v err=%v, want canceled", out.res, out.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first run did not cancel")
	}
	if rt.IsRunActive("run-1") {
		t.Fatal("run still active after cancel")
	}
	// 线程锁已释放，后续 run 可执行。
	thirdReq := testRunRequest()
	thirdReq.RunID = "run-3"
	res, err := rt.StartRun(context.Background(), thirdReq, nil)
	if err != nil || res.Content != "ok" {
		t.Fatalf("third run = %+v, %v", res, err)
	}
	if rt.CancelRun("missing-run") {
		t.Fatal("CancelRun returned true for unknown run")
	}
}

func TestThreadClaimReleaseHelpers(t *testing.T) {
	rt := &Runtime{}
	if err := rt.ClaimThread("t", "r"); err != nil {
		t.Fatalf("ClaimThread: %v", err)
	}
	if !rt.IsRunActive("r") {
		t.Fatal("IsRunActive = false after claim")
	}
	if err := rt.ClaimThread("t", "other"); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("second claim = %v, want ErrThreadBusy", err)
	}
	// 同一 run 重入幂等。
	if err := rt.ClaimThread("t", "r"); err != nil {
		t.Fatalf("same run claim = %v", err)
	}
	rt.ReleaseThread("t", "r")
	if rt.IsRunActive("r") {
		t.Fatal("IsRunActive = true after release")
	}
	if rt.IsRunActive("") {
		t.Fatal("empty run id must not be active")
	}
	var nilRuntime *Runtime
	if err := nilRuntime.ClaimThread("t", "r"); err == nil {
		t.Fatal("nil runtime ClaimThread should fail")
	}
	nilRuntime.ReleaseThread("t", "r")
	// 空 ids 不占用线程。
	if err := (&Runtime{}).ClaimThread("", "r"); err != nil {
		t.Fatalf("empty thread claim = %v", err)
	}
}

func TestRuntimeCapabilities(t *testing.T) {
	var nilRuntime *Runtime
	if ok, reason := nilRuntime.Capabilities(); ok || !strings.Contains(reason, "not configured") {
		t.Fatalf("nil runtime capabilities = %v %q", ok, reason)
	}
	missing := &Runtime{Options: RunOptions{Command: "definitely-missing-codex-acp-binary"}}
	if ok, reason := missing.Capabilities(); ok || !strings.Contains(reason, "not found") {
		t.Fatalf("missing binary capabilities = %v %q", ok, reason)
	}
	bin := filepath.Join(t.TempDir(), "fake-acp")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	okRuntime := &Runtime{Options: RunOptions{Command: bin}}
	if ok, reason := okRuntime.Capabilities(); !ok || reason != "" {
		t.Fatalf("existing binary capabilities = %v %q", ok, reason)
	}
}

func TestBuildEnvWhitelist(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("TZ", "UTC")
	t.Setenv("SIMPLEBASE_AGENT_API_KEY", "leak")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "leak")
	t.Setenv("HOME", "/home/host")
	r := &Runtime{Options: RunOptions{CodexPath: "codex-custom"}}
	env := r.buildEnv(RunPreparation{
		ModelEnv:  []string{"MODEL=m"},
		SecretEnv: []string{"OPENAI_API_KEY=sk-test"},
	})
	joined := strings.Join(env, "\n")
	for _, want := range []string{"PATH=", "LANG=en_US.UTF-8", "TZ=UTC", "CODEX_PATH=codex-custom", "MODEL=m", "OPENAI_API_KEY=sk-test"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("env missing %q: %s", want, joined)
		}
	}
	for _, banned := range []string{"SIMPLEBASE_", "AWS_", "HOME="} {
		if strings.Contains(joined, banned) {
			t.Fatalf("env leaked %q: %s", banned, joined)
		}
	}
	// 默认 CodexPath 为 codex。
	if env := (&Runtime{}).buildEnv(RunPreparation{}); !strings.Contains(strings.Join(env, "\n"), "CODEX_PATH=codex") {
		t.Fatalf("default CODEX_PATH missing: %v", env)
	}
}

func TestPrepareDefaultsAndInstructionAssembly(t *testing.T) {
	r := &Runtime{}
	req := RunRequest{
		Agent:       Agent{ID: "agent-1", SystemPrompt: "sys", ModelOverride: "override-model"},
		Instruction: "extra",
	}
	prep, err := r.prepare(context.Background(), req, nil)
	var re *RunError
	if !errors.As(err, &re) || re.Code != "llm_not_configured" {
		t.Fatalf("prepare without endpoint = %v, want llm_not_configured", err)
	}
	if prep.Model != "override-model" || prep.ModelScope != "agent-1" || prep.Instruction != "extra\n\nsys" {
		t.Fatalf("prep = %+v", prep)
	}

	providerPrep := RunPreparation{
		Model:       "",
		Instruction: "provider-sys",
		Endpoint:    ModelEndpoint{BaseURL: "http://x/v1", Model: "endpoint-model"},
	}
	r = &Runtime{Provider: RunProviderFunc(func(context.Context, RunRequest, func(Event)) (RunPreparation, error) {
		return providerPrep, nil
	})}
	prep, err = r.prepare(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prep.Model != "endpoint-model" || prep.ModelScope != "agent-1" || prep.Endpoint.EnvKey != "OPENAI_API_KEY" ||
		prep.Instruction != "extra\n\nprovider-sys" {
		t.Fatalf("prep = %+v", prep)
	}

	providerErr := errors.New("provider failed")
	r = &Runtime{Provider: RunProviderFunc(func(context.Context, RunRequest, func(Event)) (RunPreparation, error) {
		return RunPreparation{Instruction: "partial"}, providerErr
	})}
	if _, err := r.prepare(context.Background(), req, nil); !errors.Is(err, providerErr) {
		t.Fatalf("prepare provider error = %v", err)
	}
}

func TestStartRunTruncatesUserText(t *testing.T) {
	var got string
	rt, _, _ := newRuntimeForTest(t, defaultPrep(), nil, func(_ context.Context, in ExecutorInput, _ acp.EmitFunc) (ExecutorResult, error) {
		got = in.UserText
		return ExecutorResult{}, nil
	})
	req := testRunRequest()
	req.UserText = strings.Repeat("x", maxUserChars+50)
	if _, err := rt.StartRun(context.Background(), req, nil); err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if len(got) <= maxUserChars || !strings.Contains(got, "truncated") || !strings.HasPrefix(got, strings.Repeat("x", maxUserChars)) {
		t.Fatalf("truncated user text len=%d tail=%q", len(got), got[max(len(got)-20, 0):])
	}
}

func TestWorkRootCreatesMissingParentAndCleansRunDir(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "nested", "agent-runs")
	rt := &Runtime{Options: RunOptions{WorkspaceRoot: parent}}
	work, cleanup, err := rt.workRoot("run-workspace", "")
	if err != nil {
		t.Fatalf("workRoot: %v", err)
	}
	// 返回路径必须是绝对的：子进程以 work/ 为 cwd 并用它派生 HOME / CODEX_HOME / TMPDIR，
	// 相对路径会被解析成 work/ 下不存在的位置（codex-acp 直接以「配置加载失败」退出）。
	if !filepath.IsAbs(work) {
		t.Fatalf("work = %s, want absolute", work)
	}
	if filepath.Dir(filepath.Dir(work)) != parent {
		t.Fatalf("work = %s, want under %s", work, parent)
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatalf("work dir missing: %v", err)
	}
	cleanup()
	if _, err := os.Stat(work); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("work dir not cleaned: %v", err)
	}
}

// TestWorkRootAbsoluteWithRelativeParent 覆盖 data_dir 默认 ./data 的形态：
// 相对的 workspace_root 也必须产出绝对路径（codex-acp 以 work/ 为 cwd 解析 CODEX_HOME）。
func TestWorkRootAbsoluteWithRelativeParent(t *testing.T) {
	base := t.TempDir()
	if err := os.Chdir(base); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	rt := &Runtime{Options: RunOptions{WorkspaceRoot: "./data/agent-runs"}}
	work, cleanup, err := rt.workRoot("run-workspace", "")
	if err != nil {
		t.Fatalf("workRoot: %v", err)
	}
	if !filepath.IsAbs(work) {
		t.Fatalf("work = %s, want absolute", work)
	}
	layout := workspaceLayout(work)
	for _, dir := range []string{layout.work, layout.codexHome, layout.tmpDir} {
		if !filepath.IsAbs(dir) {
			t.Fatalf("dir = %s, want absolute", dir)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("dir missing: %v", err)
		}
	}
	cleanup()
}

type fakeQuestionWaiter struct {
	fn func(ctx context.Context, runID, callID, initiator string, q Question, timeout time.Duration) (Answer, error)
}

func (f fakeQuestionWaiter) Ask(ctx context.Context, runID, callID, initiator string, q Question, timeout time.Duration) (Answer, error) {
	return f.fn(ctx, runID, callID, initiator, q, timeout)
}

func TestStartRunQuestionPausesIdleClockAndTimeoutDoesNotFail(t *testing.T) {
	// 空闲超时设 50ms，硬上限设 400ms；提问等待 120ms（超过空闲超时，但未超硬上限），
	// 期间空闲计时被暂停，回答后 run 正常完成。
	rt := &Runtime{
		Provider: RunProviderFunc(func(context.Context, RunRequest, func(Event)) (RunPreparation, error) {
			return defaultPrep(), nil
		}),
		Questions: fakeQuestionWaiter{fn: func(ctx context.Context, runID, callID, initiator string, q Question, timeout time.Duration) (Answer, error) {
			time.Sleep(120 * time.Millisecond)
			return Answer{Text: "staging"}, nil
		}},
		RunTimeout:    50 * time.Millisecond,
		RunTimeoutMax: 400 * time.Millisecond,
		Executor: &fakeExecutor{fn: func(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
			if in.OnQuestion == nil {
				return ExecutorResult{}, errors.New("expected non-nil OnQuestion")
			}
			ans, err := in.OnQuestion(ctx, Question{CallID: "q-1", Body: "which env?"})
			if err != nil {
				return ExecutorResult{}, err
			}
			return ExecutorResult{Content: "done:" + ans.Text}, nil
		}},
	}
	rec := &eventRecorder{}
	res, err := rt.StartRun(context.Background(), testRunRequest(), rec.emit)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if res.Content != "done:staging" {
		t.Fatalf("content = %q, want done:staging", res.Content)
	}
	if len(rec.find(EventTypeQuestionRequired)) != 1 || len(rec.find(EventTypeQuestionResolved)) != 1 {
		t.Fatalf("events = %+v", rec.all())
	}

	// 提问超时不导致 run 失败。
	rtTimeout := &Runtime{
		Provider: RunProviderFunc(func(context.Context, RunRequest, func(Event)) (RunPreparation, error) {
			return defaultPrep(), nil
		}),
		Questions: fakeQuestionWaiter{fn: func(context.Context, string, string, string, Question, time.Duration) (Answer, error) {
			return Answer{TimedOut: true}, ErrQuestionTimeout
		}},
		Executor: &fakeExecutor{fn: func(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
			ans, err := in.OnQuestion(ctx, Question{CallID: "q-2", Body: "which env?"})
			if !errors.Is(err, ErrQuestionTimeout) || !ans.TimedOut {
				return ExecutorResult{}, fmt.Errorf("unexpected answer %+v / %v", ans, err)
			}
			return ExecutorResult{Content: "continued after timeout"}, nil
		}},
	}
	rec2 := &eventRecorder{}
	res2, err := rtTimeout.StartRun(context.Background(), testRunRequest(), rec2.emit)
	if err != nil {
		t.Fatalf("StartRun(timeout): %v", err)
	}
	if res2.Content != "continued after timeout" {
		t.Fatalf("content = %q", res2.Content)
	}
	resolved := rec2.find(EventTypeQuestionResolved)
	if len(resolved) != 1 || resolved[0].Resolved == nil || *resolved[0].Resolved {
		t.Fatalf("resolved = %+v", resolved)
	}

	// headless 不提供 OnQuestion，且 AwaitQuestion 直接报 ErrQuestionUnavailable 不发事件。
	var gotNilHandler bool
	rtHeadless := &Runtime{
		Provider: RunProviderFunc(func(context.Context, RunRequest, func(Event)) (RunPreparation, error) { return defaultPrep(), nil }),
		Questions: fakeQuestionWaiter{fn: func(context.Context, string, string, string, Question, time.Duration) (Answer, error) {
			return Answer{}, nil
		}},
		Executor: &fakeExecutor{fn: func(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
			gotNilHandler = in.OnQuestion == nil
			return ExecutorResult{}, nil
		}},
	}
	reqHeadless := testRunRequest()
	reqHeadless.Headless = true
	if _, err := rtHeadless.StartRun(context.Background(), reqHeadless, nil); err != nil {
		t.Fatalf("StartRun(headless): %v", err)
	}
	if !gotNilHandler {
		t.Fatal("headless run must not inject OnQuestion")
	}
	rec3 := &eventRecorder{}
	if _, err := AwaitQuestion(context.Background(), AskQuestionRequest{
		RunID: "r1", CallID: "q3", Headless: true, Waiter: rt.Questions, Emit: rec3.emit,
	}); !errors.Is(err, ErrQuestionUnavailable) {
		t.Fatalf("AwaitQuestion(headless) = %v, want ErrQuestionUnavailable", err)
	}
	if len(rec3.all()) != 0 {
		t.Fatalf("headless must emit no question events: %+v", rec3.all())
	}
}
