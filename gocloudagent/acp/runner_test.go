// 文件说明：runner_test.go — Runner 端到端：握手、流式、工具帧、子代理嵌套、大输出截断、进程退出、用例护栏
//
// 用法
//
//	go test ./acp/ -race
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/runner_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 fake_agent_test.go

package acp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// selfBinary 返回测试二进制路径（作为假 Agent 的执行体）。
func selfBinary(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

// startFakeRunner 起一个连到假 Agent 的 Runner。
func startFakeRunner(t *testing.T, script string) (*Runner, string) {
	t.Helper()
	return startFakeRunnerWith(t, script, nil)
}

// startFakeRunnerWith 与 startFakeRunner 相同，但允许在构造前调整 RunnerConfig（如注入 Warn）。
func startFakeRunnerWith(t *testing.T, script string, mutate func(*RunnerConfig)) (*Runner, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := CodexConfig{
		Model:        "gpt-test",
		BaseURL:      "http://127.0.0.1:1/v1",
		Instructions: "you are a test agent",
		SandboxMode:  "read-only",
		MCPServers:   []MCPServer{{Type: "http", Name: "simplebase", URL: "http://127.0.0.1:1/mcp"}},
		WorkRoot:     dir,
	}
	p := NewCodexProfile(cfg)

	// 用包装器把「假 Agent 二进制」插进 codexProfile 的命令行：Profile.Command 返回
	// codex-acp，实际执行时被替换为测试二进制。
	rcfg := RunnerConfig{
		Profile:          &scriptProfile{Profile: p, script: script, t: t},
		WorkDir:          dir,
		Env:              append(os.Environ(), "FAKE_ACP_AGENT=1", "FAKE_ACP_SCRIPT="+script),
		HandshakeTimeout: 10 * time.Second,
		CloseGrace:       200 * time.Millisecond,
	}
	if mutate != nil {
		mutate(&rcfg)
	}
	r := NewRunner(rcfg)
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o700); err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	return r, dir
}

// scriptProfile 用测试二进制替换 Profile 的命令，并把脚本透传给假 Agent。
type scriptProfile struct {
	Profile
	script string
	t      *testing.T
}

func (p *scriptProfile) Command(workDir string) (string, []string) {
	return selfBinary(p.t), nil
}

// SplitNotice 转发给被包装的 Profile：可选接口只在具体类型的方法集里，内嵌 Profile 接口不会自动带上。
func (p *scriptProfile) SplitNotice(text string) (string, string) {
	if nc, ok := p.Profile.(NoticeClassifier); ok {
		return nc.SplitNotice(text)
	}
	return "", text
}

func (p *scriptProfile) Prepare(workDir string) ([]string, error) {
	env, err := p.Profile.Prepare(workDir)
	if err != nil {
		return nil, err
	}
	return append(env, "FAKE_ACP_AGENT=1", "FAKE_ACP_SCRIPT="+p.script), nil
}

type recorder struct {
	mu     sync.Mutex
	events []Event
}

func (r *recorder) emit(ev Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

func (r *recorder) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.events))
	for _, ev := range r.events {
		out = append(out, string(ev.Type))
	}
	return out
}

func (r *recorder) first(kind EventType) (Event, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ev := range r.events {
		if ev.Type == kind {
			return ev, true
		}
	}
	return Event{}, false
}

func TestRunnerBasicStream(t *testing.T) {
	r, _ := startFakeRunner(t, "basic")
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if r.SessionID() != "sess-1" {
		t.Fatalf("session id = %q", r.SessionID())
	}
	rec := &recorder{}
	res, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if res.Usage.PromptTokens != 11 || res.Usage.CompletionTokens != 7 || res.Usage.CachedTokens != 3 {
		t.Fatalf("usage = %+v", res.Usage)
	}
	types := strings.Join(rec.types(), ",")
	if !strings.Contains(types, "token") || !strings.Contains(types, "tool_call") || !strings.Contains(types, "tool_result") {
		t.Fatalf("events = %s", types)
	}
	if last := rec.types()[len(rec.events)-1]; last != "end" {
		t.Fatalf("last event = %s", last)
	}
	tc, _ := rec.first(EventToolCall)
	if tc.Name != "commandExecution" || !strings.Contains(tc.Arguments, "echo hi") {
		t.Fatalf("tool_call = %+v", tc)
	}
	tr, _ := rec.first(EventToolResult)
	if !strings.Contains(tr.Content, "hi") || tr.IsError {
		t.Fatalf("tool_result = %+v", tr)
	}
}

func TestRunnerSubagentNesting(t *testing.T) {
	r, _ := startFakeRunner(t, "subagent")
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	if _, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	var nested bool
	for _, ev := range rec.events {
		if ev.Type == EventToolCall && ev.ParentCallID == "sess-1:subagent:t1" {
			nested = true
		}
	}
	if !nested {
		t.Fatalf("child tool call not nested: %+v", rec.events)
	}
}

func TestRunnerLargeLineTruncated(t *testing.T) {
	r, _ := startFakeRunner(t, "bigline")
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	if _, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	tr, ok := rec.first(EventToolResult)
	if !ok {
		t.Fatalf("no tool_result: %v", rec.types())
	}
	if !tr.Truncated || len(tr.Content) > maxToolResultBytes {
		t.Fatalf("result not truncated: len=%d truncated=%v", len(tr.Content), tr.Truncated)
	}
}

func TestRunnerSubprocessExit(t *testing.T) {
	r, _ := startFakeRunner(t, "exit")
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	_, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
	if err == nil {
		t.Fatalf("expected error on subprocess exit, got nil")
	}
	var re *RunError
	if !asRunError(err, &re) || re.Code != "subprocess_exit" {
		t.Fatalf("err = %v", err)
	}
}

func asRunError(err error, out **RunError) bool {
	for err != nil {
		if e, ok := err.(*RunError); ok {
			*out = e
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestGuardrailsPause(t *testing.T) {
	g := newGuard(GuardLimits{Warn: 2, Pause: 3})
	if _, stop := g.observe("read", `{"p":"a"}`); stop {
		t.Fatal("first call must not stop")
	}
	ev, stop := g.observe("read", `{"p":"a"}`)
	if ev.Kind != "warn" || stop {
		t.Fatalf("second call: %+v stop=%v", ev, stop)
	}
	ev, stop = g.observe("read", `{ "p" : "a" }`)
	if ev.Kind != "pause" || !stop {
		t.Fatalf("third call: %+v stop=%v", ev, stop)
	}
	// 不同入参立刻清零。
	if ev, stop := g.observe("read", `{"p":"b"}`); ev.Kind != "" || stop {
		t.Fatalf("different args must reset: %+v", ev)
	}
}

func TestRenderCodexConfigHidesSecret(t *testing.T) {
	out := renderCodexConfig(CodexConfig{
		Model:        "m",
		BaseURL:      "https://api.example.com/v1/",
		EnvKey:       "OPENAI_API_KEY",
		Instructions: "secret-free",
		SandboxMode:  "read-only",
		MCPServers:   []MCPServer{{Type: "http", Name: "simplebase", URL: "http://x/mcp", Headers: []HTTPHeader{{Name: "Authorization", Value: "Bearer tok"}}}},
	})
	if strings.Contains(out, "sk-") {
		t.Fatal("config must not contain a key")
	}
	if !strings.Contains(out, `base_url = "https://api.example.com/v1"`) {
		t.Fatalf("base_url not trimmed: %s", out)
	}
	if !strings.Contains(out, `env_key = "OPENAI_API_KEY"`) || !strings.Contains(out, `wire_api = "responses"`) {
		t.Fatalf("provider block wrong: %s", out)
	}
	if !strings.Contains(out, `[mcp_servers.simplebase]`) || !strings.Contains(out, `Authorization = "Bearer tok"`) {
		t.Fatalf("mcp block wrong: %s", out)
	}
}

func TestShrinkLineTruncatesToolOutput(t *testing.T) {
	big := strings.Repeat("y", 12<<20)
	line := []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed","rawOutput":"` + big + `"}}}` + "\n")
	out, err := shrinkLine(line, passLineBytes)
	if err != nil {
		t.Fatalf("shrink: %v", err)
	}
	if len(out) >= passLineBytes {
		t.Fatalf("still too large: %d", len(out))
	}
	if !strings.Contains(string(out), "truncated") {
		t.Fatal("missing truncation marker")
	}
}

// TestRunnerKernelNoticeStaysOutOfReply 是 A-08 的端到端回归：假 Agent 先发 codex 的模型元数据告警再发正文，
// 回复与 token 帧只含正文，告警经 RunnerConfig.Warn 落日志。
func TestRunnerKernelNoticeStaysOutOfReply(t *testing.T) {
	var mu sync.Mutex
	var warns []string
	r, _ := startFakeRunnerWith(t, "notice", func(cfg *RunnerConfig) {
		cfg.Warn = func(msg string, _ error) {
			mu.Lock()
			defer mu.Unlock()
			warns = append(warns, msg)
		}
	})
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	if _, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	var content strings.Builder
	for _, ev := range rec.events {
		if ev.Type == EventToken {
			content.WriteString(ev.Content)
		}
	}
	if content.String() != "OK" {
		t.Fatalf("token content = %q, want only the reply", content.String())
	}
	mu.Lock()
	defer mu.Unlock()
	var noticed bool
	for _, w := range warns {
		if strings.Contains(w, "kernel notice") && strings.Contains(w, "fake-model") {
			noticed = true
		}
	}
	if !noticed {
		t.Fatalf("warns = %v, want the dropped kernel notice logged", warns)
	}
}
