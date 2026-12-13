// 文件说明：repl_test.go — REPL 指令与多轮对话的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/repl_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/acp（假 Agent）
//	[同包] repl.go, fake_agent_test.go
//
// 主要符号
//
//	func TestREPLHandlesSlashCommands(t *testing.T)
//	func TestREPLRunsConversationTurns(t *testing.T)

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestReplOptions 构造指向假 Agent 的 REPL 参数。
func newTestReplOptions(t *testing.T, stdin string) (replOptions, Config) {
	t.Helper()
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"GOCLOUDAGENT_HOME=" + filepath.Join(home, ".gocloudagent"),
		"PATH=" + os.Getenv("PATH"),
	}
	cfg := Config{
		BaseURL:   "https://example.invalid/v1",
		APIKey:    "sk-test-0123456789abcdef",
		Model:     "test-model",
		Command:   fakeAgentCommand(t),
		Workspace: t.TempDir(),
	}
	return replOptions{
		Env:      env,
		Config:   cfg,
		Stdout:   &bytes.Buffer{},
		Stderr:   &bytes.Buffer{},
		Stdin:    strings.NewReader(stdin),
		ExtraEnv: []string{fakeAgentEnv + "=1", fakeScriptEnv + "=basic"},
	}, cfg
}

// TestREPLHandlesSlashCommands 覆盖 /help、/new、/status 与 /exit。
func TestREPLHandlesSlashCommands(t *testing.T) {
	opts, cfg := newTestReplOptions(t, "/help\n/status\n/new\n/exit\n")
	var out bytes.Buffer
	opts.Stdout = &out
	if code := runREPL(context.Background(), opts, cfg); code != exitOK {
		t.Fatalf("runREPL exit = %d, want 0", code)
	}
	text := out.String()
	if !strings.Contains(text, "commands:") {
		t.Fatalf("output = %q, want the help text", text)
	}
	if !strings.Contains(text, "session:") {
		t.Fatalf("output = %q, want the status line", text)
	}
	if !strings.Contains(text, "new session:") {
		t.Fatalf("output = %q, want the new session line", text)
	}
}

// TestREPLRunsConversationTurns 断言普通输入会走 ACP 会话并落进会话文件。
func TestREPLRunsConversationTurns(t *testing.T) {
	opts, cfg := newTestReplOptions(t, "hello there\n/exit\n")
	var out bytes.Buffer
	opts.Stdout = &out
	if code := runREPL(context.Background(), opts, cfg); code != exitOK {
		t.Fatalf("runREPL exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("output = %q, want the assistant reply", out.String())
	}
	sessions, err := ListSessions(opts.Env)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(sessions))
	}
	sess, err := OpenSession(filepath.Join(HomeDir(opts.Env), "sessions", sessions[0].ID+".jsonl"))
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	messages := sess.Messages()
	if len(messages) != 2 {
		t.Fatalf("messages = %d, want user + assistant", len(messages))
	}
	if messages[0].Role != "user" || messages[0].Content != "hello there" {
		t.Fatalf("first message = %+v, want the user turn", messages[0])
	}
	if messages[1].Role != "assistant" || !strings.Contains(messages[1].Content, "hello") {
		t.Fatalf("second message = %+v, want the assistant turn", messages[1])
	}
}
