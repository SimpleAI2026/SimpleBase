// 文件说明：process_test.go — ProcessRunner 的 argv/环境/输出限幅/超时/退出码、ValidateExecutable 与输出截断
//
// 用法
//
//	GOWORK=off go test ./agentcore -run 'TestProcessRunner|TestValidateExecutable|TestProcessStartFailure|TestLimitProcessOutput'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/agentcore/process_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 process.go

package agentcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessRunnerCaptureStdoutStderrAndExitCode(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	runner := ProcessRunner{Path: sh}
	out, errOut, code, err := runner.Run(context.Background(),
		[]string{"-c", "printf out; printf err >&2"}, []string{"PATH=/usr/bin:/bin"}, "")
	if err != nil || code != 0 {
		t.Fatalf("Run = code=%d err=%v", code, err)
	}
	if out != "out" || errOut != "err" {
		t.Fatalf("stdout=%q stderr=%q", out, errOut)
	}
	// 非零退出码不是错误。
	_, _, code, err = runner.Run(context.Background(), []string{"-c", "exit 7"}, []string{"PATH=/usr/bin:/bin"}, "")
	if err != nil || code != 7 {
		t.Fatalf("exit 7 = code=%d err=%v", code, err)
	}
}

func TestProcessRunnerStdinAndEnvReplacement(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	runner := ProcessRunner{Path: sh}
	out, _, _, err := runner.Run(context.Background(), []string{"-c", "cat"}, []string{"PATH=/usr/bin:/bin"}, "hello stdin")
	if err != nil || out != "hello stdin" {
		t.Fatalf("stdin run = %q, %v", out, err)
	}
	out, _, _, err = runner.Run(context.Background(),
		[]string{"-c", `printf %s "$MY_VAR"`}, []string{"MY_VAR=from-env", "PATH=/usr/bin:/bin"}, "")
	if err != nil || out != "from-env" {
		t.Fatalf("env run = %q, %v", out, err)
	}
}

func TestProcessRunnerOutputLimit(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	runner := ProcessRunner{Path: sh, OutputLimit: 8}
	out, errOut, code, err := runner.Run(context.Background(),
		[]string{"-c", "printf 0123456789abcdef; printf ABCDEFGHIJKLMNOP >&2"},
		[]string{"PATH=/usr/bin:/bin"}, "")
	if err != nil || code != 0 {
		t.Fatalf("Run = code=%d err=%v", code, err)
	}
	if out != "01234567" || errOut != "ABCDEFGH" {
		t.Fatalf("limited stdout=%q stderr=%q", out, errOut)
	}
}

func TestProcessRunnerTimeout(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	runner := ProcessRunner{Path: sh}
	start := time.Now()
	_, _, code, _ := runner.Run(ctx, []string{"-c", "kill -STOP $$"}, []string{"PATH=/usr/bin:/bin"}, "")
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timed out process took %s", elapsed)
	}
	if code == 0 {
		t.Fatal("signaled process reported exit code 0")
	}
}

func TestProcessRunnerRejectsEmptyPath(t *testing.T) {
	if _, _, _, err := (ProcessRunner{}).Run(context.Background(), []string{"x"}, nil, ""); err == nil || !strings.Contains(err.Error(), "not set") {
		t.Fatalf("Run(empty path) = %v", err)
	}
}

func TestValidateExecutable(t *testing.T) {
	if got := ValidateExecutable("   "); got != "not_configured" {
		t.Fatalf("empty = %q", got)
	}
	dir := t.TempDir()
	if got := ValidateExecutable(filepath.Join(dir, "missing")); got != "not_found" {
		t.Fatalf("missing = %q", got)
	}
	if got := ValidateExecutable(dir); got != "not_executable" {
		t.Fatalf("directory = %q", got)
	}
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ValidateExecutable(plain); got != "not_executable" {
		t.Fatalf("plain file = %q", got)
	}
	executable := filepath.Join(dir, "executable")
	if err := os.WriteFile(executable, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ValidateExecutable(executable); got != "" {
		t.Fatalf("executable = %q", got)
	}
}

func TestProcessStartFailureClassifies(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("stat: %w", os.ErrNotExist), "not_found"},
		{fmt.Errorf("open: %w", os.ErrPermission), "not_executable"},
		{errors.New("exec format error"), "invalid_binary"},
		{errors.New("boom"), "start_failed"},
		{nil, "start_failed"},
	} {
		if got := ProcessStartFailure(tc.err); got != tc.want {
			t.Fatalf("ProcessStartFailure(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestLimitProcessOutput(t *testing.T) {
	for _, tc := range []struct {
		in   string
		max  int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 3, "hel"},
		{"hello", 0, ""},
		{"é", 1, ""},
		{"aé", 2, "a"},
		{"aé", 3, "aé"},
		{"字字", 5, "字"},
	} {
		if got := LimitProcessOutput(tc.in, tc.max); got != tc.want {
			t.Fatalf("LimitProcessOutput(%q, %d) = %q, want %q", tc.in, tc.max, got, tc.want)
		}
	}
}
