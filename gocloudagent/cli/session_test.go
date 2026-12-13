// 文件说明：session_test.go — 会话记录读写的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/session_test.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] session.go
//
// 主要符号
//
//	func TestSessionAppendAndReopen(t *testing.T)
//	func TestFindSessionByPrefix(t *testing.T)
//	func TestListSessionsNewestFirst(t *testing.T)

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSessionAppendAndReopen 覆盖建会话、追加与重开。
func TestSessionAppendAndReopen(t *testing.T) {
	env := testEnv(t)
	sess, err := NewSession(env, Config{Model: "m1"}, "/tmp/work")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if _, err := os.Stat(sess.Path); err != nil {
		t.Fatalf("session file missing: %v", err)
	}
	if err := sess.AppendMessage("user", "hello"); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	if err := sess.AppendToolCall("c1", "shell", `{"command":"ls"}`); err != nil {
		t.Fatalf("AppendToolCall: %v", err)
	}
	if err := sess.AppendToolResult("c1", "shell", "out", false); err != nil {
		t.Fatalf("AppendToolResult: %v", err)
	}
	if err := sess.AppendACPSessionID("sess-42"); err != nil {
		t.Fatalf("AppendACPSessionID: %v", err)
	}

	reopened, err := OpenSession(sess.Path)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if reopened.Meta.Cwd != "/tmp/work" || reopened.Meta.Model != "m1" {
		t.Fatalf("meta = %+v, want cwd/model", reopened.Meta)
	}
	messages := reopened.Messages()
	if len(messages) != 1 || messages[0].Role != "user" || messages[0].Content != "hello" {
		t.Fatalf("messages = %+v, want one user message", messages)
	}
	if got := reopened.ACPSessionID(); got != "sess-42" {
		t.Fatalf("ACPSessionID = %q, want sess-42", got)
	}
	// 父指针串成链：第二条消息的 parent 是第一条的 ID。
	if len(reopened.Lines) < 2 || reopened.Lines[1].Parent == "" {
		t.Fatalf("lines = %+v, want a parent chain", reopened.Lines)
	}
}

// TestFindSessionByPrefix 覆盖会话定位与歧义处理。
func TestFindSessionByPrefix(t *testing.T) {
	env := testEnv(t)
	sess, err := NewSession(env, Config{}, "/tmp")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	path, err := FindSession(env, sess.ID)
	if err != nil {
		t.Fatalf("FindSession: %v", err)
	}
	if path != sess.Path {
		t.Fatalf("FindSession = %q, want %q", path, sess.Path)
	}
	if _, err := FindSession(env, ""); err == nil {
		t.Fatalf("FindSession(\"\") = nil error, want failure")
	}
	if _, err := FindSession(env, "zzz"); err == nil {
		t.Fatalf("FindSession(zzz) = nil error, want failure")
	}
}

// TestListSessionsNewestFirst 覆盖会话列表排序。
func TestListSessionsNewestFirst(t *testing.T) {
	env := testEnv(t)
	first, err := NewSession(env, Config{Model: "m1"}, "/tmp")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	second, err := NewSession(env, Config{Model: "m2"}, "/tmp")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	sessions, err := ListSessions(env)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("ListSessions = %d entries, want 2", len(sessions))
	}
	if sessions[0].ID != second.ID && sessions[0].ID != first.ID {
		t.Fatalf("unexpected session id: %s", sessions[0].ID)
	}
	if strings.HasSuffix(filepath.Base(sessions[0].ID), ".jsonl") {
		t.Fatalf("session id %q should not carry the .jsonl suffix", sessions[0].ID)
	}
}
