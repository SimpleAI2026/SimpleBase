// 文件说明：cli_entry_test.go — 模块根包命令行门面的回归用例
//
// 用法
//
//	go test .
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli_entry_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/cli
//	[关键引用] cli.RunCommand ← cli/command.go
//
// 主要符号
//
//	func TestRunCLIDelegatesToCLIPackage(t *testing.T)
//	func TestSetCLIVersionUpdatesOutput(t *testing.T)

package gocloudagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runCLI 执行一次门面命令并返回 stdout / stderr / 退出码。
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
	code := RunCLI(env, args, outFile, errFile)
	outBytes, _ := os.ReadFile(outPath)
	errBytes, _ := os.ReadFile(errPath)
	return string(outBytes), string(errBytes), code
}

// TestRunCLIDelegatesToCLIPackage 断言门面把命令转给 cli 包。
func TestRunCLIDelegatesToCLIPackage(t *testing.T) {
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"GOCLOUDAGENT_HOME=" + filepath.Join(home, ".gocloudagent"),
		"PATH=" + os.Getenv("PATH"),
	}
	out, _, code := runCLI(t, env, "--help")
	if code != 0 {
		t.Fatalf("RunCLI exit = %d, want 0", code)
	}
	if !strings.Contains(out, "codex-acp") {
		t.Fatalf("stdout = %q, want the CLI usage text", out)
	}
}

// TestSetCLIVersionUpdatesOutput 断言版本注入生效。
func TestSetCLIVersionUpdatesOutput(t *testing.T) {
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"GOCLOUDAGENT_HOME=" + filepath.Join(home, ".gocloudagent"),
		"PATH=" + os.Getenv("PATH"),
	}
	SetCLIVersion("v9.9.9-test")
	out, _, code := runCLI(t, env, "version")
	if code != 0 {
		t.Fatalf("RunCLI exit = %d, want 0", code)
	}
	if strings.TrimSpace(out) != "v9.9.9-test" {
		t.Fatalf("version = %q, want v9.9.9-test", strings.TrimSpace(out))
	}
}
