// 文件说明：session_resume_test.go — CLI run/resume 记录并传递 ACP 会话 id，恢复时经 session/resume 握手
//
// 用法
//
//	GOWORK=off go test ./cli -run TestRunAndResume
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/cli/session_resume_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 repl.go, session.go, fake_agent_test.go

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createOutputFile(t *testing.T, dir, name string) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestRunAndResumePassACPSessionID(t *testing.T) {
	env := testEnv(t)
	home := HomeDir(env)
	workspace := t.TempDir()
	methods := filepath.Join(home, "methods.log")
	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","api_key":"sk-test-0123456789abcdef","model":"m","command":"`+fakeAgentCommand(t)+`","workspace":"`+workspace+`"}`, 0o600)
	extra := []string{fakeAgentEnv + "=1", fakeScriptEnv + "=basic", fakeMethodsEnv + "=" + methods}

	dir := t.TempDir()
	code := Run(Options{
		Env: env, Stdout: createOutputFile(t, dir, "out1"), Stderr: createOutputFile(t, dir, "err1"),
		Prompt: "hello", Headless: true, ExtraEnv: extra,
	})
	if code != exitOK {
		t.Fatalf("run exit = %d", code)
	}
	sessions, err := ListSessions(env)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %v err=%v", sessions, err)
	}
	sessionPath := filepath.Join(home, "sessions", sessions[0].ID+".jsonl")
	sessionRaw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if !strings.Contains(string(sessionRaw), `"type":"session_id"`) || !strings.Contains(string(sessionRaw), `"acp_session_id":"`+fakeSessionID+`"`) {
		t.Fatalf("session file missing ACP session id: %s", sessionRaw)
	}
	firstLog, err := os.ReadFile(methods)
	if err != nil {
		t.Fatalf("read methods log: %v", err)
	}
	if !strings.Contains(string(firstLog), "session/new sessionId=") {
		t.Fatalf("first run methods = %s, want session/new", firstLog)
	}
	if strings.Contains(string(firstLog), "session/resume") {
		t.Fatalf("first run unexpectedly resumed: %s", firstLog)
	}

	if err := os.Remove(methods); err != nil {
		t.Fatal(err)
	}
	code = Run(Options{
		Env: env, Stdout: createOutputFile(t, dir, "out2"), Stderr: createOutputFile(t, dir, "err2"),
		SessionID: sessions[0].ID, Prompt: "again", Headless: true, ExtraEnv: extra,
	})
	if code != exitOK {
		t.Fatalf("resume exit = %d", code)
	}
	resumeLog, err := os.ReadFile(methods)
	if err != nil {
		t.Fatalf("read resume methods log: %v", err)
	}
	if !strings.Contains(string(resumeLog), "session/resume sessionId="+fakeSessionID) {
		t.Fatalf("resume methods = %s, want session/resume with ACP session id", resumeLog)
	}
	sess, err := OpenSession(sessionPath)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if sess.ACPSessionID() != fakeSessionID {
		t.Fatalf("ACPSessionID = %q", sess.ACPSessionID())
	}
	messages := sess.Messages()
	if len(messages) != 4 {
		t.Fatalf("messages = %d, want 4 after resumed turn", len(messages))
	}
}

func TestMCPCommandBlocksPrivateAddressByDefault(t *testing.T) {
	env := testEnv(t)
	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","api_key":"sk-test-0123456789abcdef","mcp_servers":{"local":{"url":"http://127.0.0.1:9/mcp"}}}`, 0o600)
	if _, errOut, code := runCLI(t, env, "mcp", "list"); code != exitError || !strings.Contains(errOut, "mcp_servers.local") {
		t.Fatalf("mcp list private default: code=%d stderr=%q", code, errOut)
	}
	envAllow := append(append([]string{}, env...), "GOCLOUDAGENT_HTTP_ALLOW_PRIVATE=true")
	if out, errOut, code := runCLI(t, envAllow, "mcp", "list"); code != exitOK || !strings.Contains(out, "local") {
		t.Fatalf("mcp list private allowed: code=%d out=%q stderr=%q", code, out, errOut)
	}
	// 私网配置默认在 check 前就被校验拦截。
	if _, errOut, code := runCLI(t, env, "mcp", "check"); code != exitError || !strings.Contains(errOut, "mcp_servers.local") {
		t.Fatalf("mcp check private default: code=%d stderr=%q", code, errOut)
	}
	// 未配置外部 MCP 时 check 直接成功。
	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","api_key":"sk-test-0123456789abcdef"}`, 0o600)
	if out, errOut, code := runCLI(t, env, "mcp", "check"); code != exitOK || !strings.Contains(out, "all MCP servers reachable") {
		t.Fatalf("mcp check empty: code=%d out=%q stderr=%q", code, out, errOut)
	}
	if _, errOut, code := runCLI(t, env, "mcp", "unknown"); code != exitUsage || !strings.Contains(errOut, "unknown mcp subcommand") {
		t.Fatalf("mcp unknown: code=%d stderr=%q", code, errOut)
	}
}
