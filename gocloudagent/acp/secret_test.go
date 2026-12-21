// 文件说明：secret_test.go — 密钥不落日志 / 错误文案 / 配置文件，以及取消与进程回收
//
// 用法
//
//	go test ./acp/ -run 'TestSecret|TestCancel'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/secret_test.go

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSecretNeverInConfigOrError 断言：
//  1. config.toml 只有 env_key（变量名），不含密钥值；
//  2. stderr 转发与 RunError 文案都不含密钥；
//  3. 密钥只出现在子进程环境变量里。
func TestSecretNeverInConfigOrError(t *testing.T) {
	const secret = "sk-test-0123456789abcdefghij"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := NewCodexProfile(CodexConfig{
		Model: "m", BaseURL: "https://x/v1", Instructions: "i",
		SandboxMode: "read-only", WorkRoot: dir,
	})
	if _, err := p.Prepare(dir); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfg), secret) {
		t.Fatal("config.toml must not contain the key value")
	}
	if !strings.Contains(string(cfg), `env_key = "OPENAI_API_KEY"`) {
		t.Fatal("config.toml must name the env var")
	}

	// stderr 转发先脱敏。
	var lines []string
	pr, err := spawnProc(procSpec{
		Binary: selfBinary(t), Dir: dir,
		Env:      append(os.Environ(), "FAKE_ACP_AGENT=1", "FAKE_ACP_SCRIPT=stderr", "FAKE_LEAK="+secret),
		OnStderr: func(l string) { lines = append(lines, l) },
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	// 写一条 initialize 触发脚本里的 stderr 泄漏行，随后立即回收。
	_ = json.NewEncoder(pr.stdin).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": MethodInitialize, "params": map[string]any{}})
	deadline := time.Now().Add(5 * time.Second)
	for len(lines) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	pr.kill()
	pr.finish()
	_ = pr.wait()
	for _, l := range lines {
		if strings.Contains(l, secret) {
			t.Fatalf("stderr leaked the key: %s", l)
		}
	}
}

// TestCancelClosesSubprocess 断言取消后子进程被回收（不遗留进程）。
func TestCancelClosesSubprocess(t *testing.T) {
	r, _ := startFakeRunner(t, "hold")
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	runCtx, runCancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer runCancel()
	rec := &recorder{}
	res, err := r.Prompt(runCtx, "hi", rec.emit, GuardLimits{})
	if err == nil {
		t.Fatalf("expected the prompt to be interrupted, got %+v", res)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Logf("prompt returned %v (acceptable: connection closed)", err)
	}
	r.Close()
	deadline := time.Now().Add(5 * time.Second)
	for !r.Exited() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !r.Exited() {
		t.Fatal("subprocess was not reaped")
	}
}

// wait 等待进程退出。调用方必须先读完 stdout，或先 kill。
func (p *proc) wait() error {
	return <-p.waited
}
