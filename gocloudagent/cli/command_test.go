// 文件说明：command_test.go — 命令分派与配置解析的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/command_test.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] config.go, command.go
//
// 主要符号
//
//	func TestRunCommandDispatchesSubcommands(t *testing.T)
//	func TestRunCommandRejectsMissingModelConfig(t *testing.T)
//	func runCLI(t *testing.T, env []string, args ...string) (string, string, int)
//	func testEnv(t *testing.T) []string

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testEnv 返回一个隔离的 HOME（测试不碰用户真实目录）。
func testEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	return []string{
		"HOME=" + home,
		"GOCLOUDAGENT_HOME=" + filepath.Join(home, ".gocloudagent"),
		"PATH=" + os.Getenv("PATH"),
	}
}

// runCLI 执行一次命令并返回 stdout / stderr / 退出码。
func runCLI(t *testing.T, env []string, args ...string) (string, string, int) {
	t.Helper()
	dir := t.TempDir()
	outPath := filepath.Join(dir, "stdout")
	errPath := filepath.Join(dir, "stderr")
	outFile, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create stdout: %v", err)
	}
	defer outFile.Close()
	errFile, err := os.Create(errPath)
	if err != nil {
		t.Fatalf("create stderr: %v", err)
	}
	defer errFile.Close()
	code := RunCommand(env, args, outFile, errFile)
	outBytes, _ := os.ReadFile(outPath)
	errBytes, _ := os.ReadFile(errPath)
	return string(outBytes), string(errBytes), code
}

// TestRunCommandDispatchesSubcommands 覆盖各子命令的入口分派。
func TestRunCommandDispatchesSubcommands(t *testing.T) {
	env := testEnv(t)

	out, _, code := runCLI(t, env, "version")
	if code != exitOK || !strings.Contains(out, version) {
		t.Fatalf("version = %q (code %d), want %q", out, code, version)
	}

	out, _, code = runCLI(t, env, "--help")
	if code != exitOK || !strings.Contains(out, "codex-acp") {
		t.Fatalf("help = %q (code %d), want codex-acp mention", out, code)
	}

	out, _, code = runCLI(t, env, "config", "path")
	if code != exitOK || !strings.HasSuffix(strings.TrimSpace(out), "config.json") {
		t.Fatalf("config path = %q (code %d)", out, code)
	}

	if _, _, code = runCLI(t, env, "config", "set", "base_url", "https://example.invalid/v1"); code != exitOK {
		t.Fatalf("config set exit = %d, want 0", code)
	}
	out, _, code = runCLI(t, env, "config", "get", "base_url")
	if code != exitOK || strings.TrimSpace(out) != "https://example.invalid/v1" {
		t.Fatalf("config get = %q (code %d)", out, code)
	}

	out, _, code = runCLI(t, env, "sessions")
	if code != exitOK || !strings.Contains(out, "no sessions yet") {
		t.Fatalf("sessions = %q (code %d)", out, code)
	}

	out, _, code = runCLI(t, env, "mcp", "list")
	if code != exitOK || !strings.Contains(out, "no external MCP servers") {
		t.Fatalf("mcp list = %q (code %d)", out, code)
	}

	out, _, code = runCLI(t, env, "group", "list")
	if code != exitOK || !strings.Contains(out, "no groups yet") {
		t.Fatalf("group list = %q (code %d)", out, code)
	}
}

// TestGroupSubcommandRoundTrip 覆盖 group new / show / list 的落盘与读取。
func TestGroupSubcommandRoundTrip(t *testing.T) {
	env := testEnv(t)
	out, _, code := runCLI(t, env, "group", "new", "demo")
	if code != exitOK {
		t.Fatalf("group new exit = %d, want 0", code)
	}
	if !strings.Contains(out, "created") {
		t.Fatalf("group new output = %q, want the created path", out)
	}
	g, err := LoadGroup(env, "demo")
	if err != nil {
		t.Fatalf("LoadGroup: %v", err)
	}
	if len(g.Members) != 1 || g.Members[0].ID != "assistant" {
		t.Fatalf("group = %+v, want one assistant member", g)
	}

	out, _, code = runCLI(t, env, "group", "show", "demo")
	if code != exitOK || !strings.Contains(out, "assistant") {
		t.Fatalf("group show = %q (code %d)", out, code)
	}
	out, _, code = runCLI(t, env, "group", "list")
	if code != exitOK || !strings.Contains(out, "demo") {
		t.Fatalf("group list = %q (code %d)", out, code)
	}

	// 重复创建不覆盖已有文件。
	if _, _, code = runCLI(t, env, "group", "new", "demo"); code != exitError {
		t.Fatalf("group new (existing) exit = %d, want %d", code, exitError)
	}
}

// TestRunCommandRejectsMissingModelConfig 断言缺少模型出口时立即失败（不起子进程）。
func TestRunCommandRejectsMissingModelConfig(t *testing.T) {
	env := testEnv(t)
	_, errOut, code := runCLI(t, env, "-p", "hello")
	if code != exitError {
		t.Fatalf("exit = %d, want %d", code, exitError)
	}
	if !strings.Contains(errOut, "base_url is not configured") {
		t.Fatalf("stderr = %q, want base_url hint", errOut)
	}
}
