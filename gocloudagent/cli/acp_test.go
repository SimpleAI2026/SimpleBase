// 文件说明：acp_test.go — ACP 接线与 Agent 二进制可用性的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/acp_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/acp
//	[同包] acp.go, command.go
//
// 主要符号
//
//	func TestAgentEnvCarriesCredentialOnly(t *testing.T)
//	func TestDefaultACPCommandIsCodexACP(t *testing.T)
//	func TestMissingAgentBinaryIsReported(t *testing.T)

package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAgentEnvCarriesCredentialOnly 断言子进程环境只带白名单变量与凭据。
func TestAgentEnvCarriesCredentialOnly(t *testing.T) {
	cfg := Config{APIKey: "sk-test-0123456789abcdef", APIKeyEnv: "MY_KEY"}
	sess := newACPSession(acpOptions{
		Config:     cfg,
		ProcessEnv: []string{"PATH=/usr/bin", "LANG=C", "GOCLOUDAGENT_API_KEY=leak", "AWS_SECRET_ACCESS_KEY=leak"},
	})
	env := sess.agentEnv()
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "MY_KEY=sk-test-0123456789abcdef") {
		t.Fatalf("env = %v, want the credential under the configured key name", env)
	}
	if !strings.Contains(joined, "PATH=/usr/bin") || !strings.Contains(joined, "CODEX_PATH=codex") {
		t.Fatalf("env = %v, want PATH and CODEX_PATH", env)
	}
	for _, banned := range []string{"GOCLOUDAGENT_API_KEY", "AWS_SECRET_ACCESS_KEY"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("env = %v, want %s to be stripped", env, banned)
		}
	}
}

// TestDefaultACPCommandIsCodexACP 断言默认命令名与真实二进制的可用性。
func TestDefaultACPCommandIsCodexACP(t *testing.T) {
	if got := (Config{}).ACPCommand(); got != "codex-acp" {
		t.Fatalf("ACPCommand = %q, want codex-acp", got)
	}
	path, err := exec.LookPath("codex-acp")
	if err != nil {
		t.Skip("codex-acp is not installed: the fake ACP agent covers the protocol path")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat codex-acp: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("codex-acp at %s is not executable", path)
	}
}

// TestMissingAgentBinaryIsReported 断言二进制缺失时给出可读提示而不是崩溃。
func TestMissingAgentBinaryIsReported(t *testing.T) {
	env := testEnv(t)
	// 工作目录指向临时目录：codex 的 CODEX_HOME / TMPDIR 会在工作目录下建目录。
	workspace := t.TempDir()
	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","api_key":"sk-test-0123456789abcdef","command":"gocloudagent-missing-binary","workspace":"`+workspace+`"}`, 0o600)
	_, errOut, code := runCLI(t, env, "-p", "hello")
	if code != exitError {
		t.Fatalf("exit = %d, want %d", code, exitError)
	}
	if !strings.Contains(errOut, "cannot start the ACP agent binary") {
		t.Fatalf("stderr = %q, want the agent binary hint", errOut)
	}
}
