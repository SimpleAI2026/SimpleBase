// 文件说明：secret_test.go — 凭据不外泄的回归用例（输出 / 会话文件 / codex 配置）
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/secret_test.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] command.go, repl.go, fake_agent_test.go
//
// 主要符号
//
//	func TestCredentialOnlyReachesChildProcess(t *testing.T)

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCredentialOnlyReachesChildProcess 断言凭据只进子进程环境：
// 既不落 stdout / stderr，也不落会话文件与 codex 的 config.toml。
func TestCredentialOnlyReachesChildProcess(t *testing.T) {
	const secret = "sk-test-0123456789abcdef"
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"GOCLOUDAGENT_HOME=" + filepath.Join(home, ".gocloudagent"),
		"PATH=" + os.Getenv("PATH"),
	}
	workspace := t.TempDir()
	dump := filepath.Join(home, "child-env.txt")
	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","model":"m1","api_key":"`+secret+`","command":"`+fakeAgentCommand(t)+`","workspace":"`+workspace+`"}`, 0o600)

	dir := t.TempDir()
	outFile, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatalf("create stdout: %v", err)
	}
	defer outFile.Close()
	errFile, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatalf("create stderr: %v", err)
	}
	defer errFile.Close()

	code := Run(Options{
		Env:      env,
		Stdout:   outFile,
		Stderr:   errFile,
		Prompt:   "hello",
		Headless: true,
		ExtraEnv: []string{fakeAgentEnv + "=1", fakeScriptEnv + "=stderr", fakeDumpEnv + "=" + dump},
	})
	if code != exitOK {
		t.Fatalf("Run exit = %d, want 0", code)
	}

	// 子进程确实拿到了凭据（注入生效）。
	dumped, err := os.ReadFile(dump)
	if err != nil {
		t.Fatalf("child did not receive the credential: %v", err)
	}
	if string(dumped) != secret {
		t.Fatalf("child env = %q, want the credential", string(dumped))
	}

	// 但凭据没有出现在任何可见输出里。
	outBytes, _ := os.ReadFile(filepath.Join(dir, "stdout"))
	errBytes, _ := os.ReadFile(filepath.Join(dir, "stderr"))
	if strings.Contains(string(outBytes), secret) {
		t.Fatalf("stdout leaked the credential: %q", string(outBytes))
	}
	if strings.Contains(string(errBytes), secret) {
		t.Fatalf("stderr leaked the credential: %q", string(errBytes))
	}
	if !strings.Contains(string(errBytes), "REDACTED") {
		t.Fatalf("stderr = %q, want a redacted marker", string(errBytes))
	}

	// 会话文件里也没有凭据。
	sessions, err := ListSessions(env)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(sessions))
	}
	sessionBytes, err := os.ReadFile(filepath.Join(env[1][len("GOCLOUDAGENT_HOME="):], "sessions", sessions[0].ID+".jsonl"))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if strings.Contains(string(sessionBytes), secret) {
		t.Fatalf("session log leaked the credential: %q", string(sessionBytes))
	}

	// codex 的 config.toml 只带 env_key 名，不带凭据值。
	tomlBytes, err := os.ReadFile(filepath.Join(workspace, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read codex config: %v", err)
	}
	if strings.Contains(string(tomlBytes), secret) {
		t.Fatalf("codex config.toml leaked the credential: %q", string(tomlBytes))
	}
	if !strings.Contains(string(tomlBytes), "env_key") {
		t.Fatalf("codex config.toml = %q, want an env_key entry", string(tomlBytes))
	}
}
