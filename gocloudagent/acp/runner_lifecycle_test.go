// 文件说明：runner_lifecycle_test.go — Runner 生命周期：Start 失败面、Prompt 前置条件、恢复、权限、取消、错误事件与进程组回收
//
// 用法
//
//	GOWORK=off go test ./acp -run 'TestRunnerLifecycle|TestRunnerStart|TestRunnerPrompt|TestRunnerResume|TestRunnerPermission|TestRunnerCancelGrace|TestRunnerError|TestRunnerRPC|TestRunnerGuardrail|TestRunnerClose|TestKillAfterGrace'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/runner_lifecycle_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 fake_agent_test.go, runner_test.go

package acp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// lifecycleRunner 起一个连到脚本化假 Agent 的 Runner，并返回 dump 文件路径。
func lifecycleRunner(t *testing.T, script string, tweak func(*RunnerConfig)) (*Runner, string) {
	t.Helper()
	dir := t.TempDir()
	dump := filepath.Join(dir, "dump.txt")
	profile := NewCodexProfile(CodexConfig{
		Model: "gpt-test", BaseURL: "http://127.0.0.1:1/v1", Instructions: "test",
		SandboxMode: "read-only", WorkRoot: dir,
	})
	rc := RunnerConfig{
		Profile:          &scriptProfile{Profile: profile, script: script, t: t},
		WorkDir:          dir,
		Env:              append(os.Environ(), "FAKE_ACP_DUMP="+dump),
		HandshakeTimeout: 5 * time.Second,
		CloseGrace:       150 * time.Millisecond,
	}
	if tweak != nil {
		tweak(&rc)
	}
	return NewRunner(rc), dump
}

func readFileString(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

// commandProfile 覆盖 Command，用于缺二进制/自定义命令测试。
type commandProfile struct {
	Profile
	binary string
}

func (p *commandProfile) Command(string) (string, []string) { return p.binary, nil }

// prepareFailProfile 覆盖 Prepare，用于启动前失败测试。
type prepareFailProfile struct{ Profile }

func (p *prepareFailProfile) Prepare(string) ([]string, error) {
	return nil, errors.New("prepare boom")
}

// slowToolViewProfile 拖慢通知处理，用于确定性地打满通知队列。
type slowToolViewProfile struct {
	Profile
	delay time.Duration
}

func (p *slowToolViewProfile) ToolView(c *ToolCall, u ToolCallUpdate) ToolView {
	time.Sleep(p.delay)
	return p.Profile.ToolView(c, u)
}

func TestRunnerQueueOverflowMapsToRunError(t *testing.T) {
	r, _ := lifecycleRunner(t, "overflow", func(rc *RunnerConfig) {
		rc.Profile = &slowToolViewProfile{Profile: rc.Profile, delay: 3 * time.Millisecond}
	})
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	_, err := r.Prompt(ctx, "flood", func(Event) {}, GuardLimits{})
	if err == nil {
		t.Fatal("Prompt succeeded, want queue overflow error")
	}
	var re *RunError
	if !errors.As(err, &re) || re.Code != "queue_overflow" {
		t.Fatalf("Prompt error = %v, want queue_overflow RunError", err)
	}
}

func TestRunnerStartRejectsNilProfile(t *testing.T) {
	r := NewRunner(RunnerConfig{WorkDir: t.TempDir()})
	if err := r.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "nil profile") {
		t.Fatalf("Start(nil profile) = %v, want nil profile error", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestRunnerStartMissingBinary(t *testing.T) {
	dir := t.TempDir()
	profile := NewCodexProfile(CodexConfig{BaseURL: "http://x/v1", WorkRoot: dir})
	r := NewRunner(RunnerConfig{
		Profile: &commandProfile{Profile: profile, binary: filepath.Join(dir, "does-not-exist-acp")},
		WorkDir: dir,
	})
	before := LiveAgents()
	err := r.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "start agent") {
		t.Fatalf("Start(missing binary) = %v, want start agent error", err)
	}
	if got := LiveAgents(); got != before {
		t.Fatalf("LiveAgents = %d, want %d", got, before)
	}
}

func TestRunnerStartPrepareFailure(t *testing.T) {
	dir := t.TempDir()
	profile := &prepareFailProfile{Profile: NewCodexProfile(CodexConfig{BaseURL: "http://x/v1", WorkRoot: dir})}
	r := NewRunner(RunnerConfig{Profile: profile, WorkDir: dir})
	err := r.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "prepare: prepare boom") {
		t.Fatalf("Start(prepare failure) = %v, want prepare error", err)
	}
	var he *HandshakeError
	if errors.As(err, &he) {
		t.Fatalf("prepare failure must not be classified as handshake: %+v", he)
	}
}

func TestRunnerStartHandshakeTimeoutIsTyped(t *testing.T) {
	dir := t.TempDir()
	profile := NewCodexProfile(CodexConfig{BaseURL: "http://x/v1", WorkRoot: dir})
	r := NewRunner(RunnerConfig{
		Profile:          &scriptProfile{Profile: profile, script: "noinit", t: t},
		WorkDir:          dir,
		HandshakeTimeout: 120 * time.Millisecond,
	})
	before := LiveAgents()
	err := r.Start(context.Background())
	if err == nil {
		t.Fatal("Start(noinit) succeeded, want handshake timeout")
	}
	var he *HandshakeError
	if !errors.As(err, &he) || he.Stage != "initialize" {
		t.Fatalf("Start(noinit) = %v, want initialize HandshakeError", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("handshake timeout error = %v, want DeadlineExceeded wrapped", err)
	}
	waitUntil(t, 5*time.Second, "handshake failure process reaped", func() bool {
		return LiveAgents() == before
	})
}

func TestRunnerStartSessionNewFailure(t *testing.T) {
	for _, tc := range []struct {
		script  string
		stage   string
		message string
	}{
		{"newfail", "session/new", "session/new failed"},
		{"noid", "session/new", "returned no session id"},
	} {
		t.Run(tc.script, func(t *testing.T) {
			r, _ := lifecycleRunner(t, tc.script, nil)
			before := LiveAgents()
			err := r.Start(context.Background())
			if err == nil {
				t.Fatal("Start succeeded, want session/new failure")
			}
			var he *HandshakeError
			if !errors.As(err, &he) || he.Stage != tc.stage {
				t.Fatalf("err = %v, want %s HandshakeError", err, tc.stage)
			}
			if !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("err = %v, want message %q", err, tc.message)
			}
			waitUntil(t, 5*time.Second, "failed Start cleanup", func() bool {
				return LiveAgents() == before
			})
		})
	}
}

// TestRunnerStartHandshakeStderrTail 锁定握手失败时附带 stderr 尾巴：
// 真实场景（如 node 不在 PATH）里 codex-acp 只往 stderr 写原因，
// 协议层只能看到「connection closed」，不带上尾巴就无法定位。
func TestRunnerStartHandshakeStderrTail(t *testing.T) {
	r, _ := lifecycleRunner(t, "hangstderr", func(rc *RunnerConfig) {
		rc.HandshakeTimeout = 400 * time.Millisecond
	})
	err := r.Start(context.Background())
	if err == nil {
		t.Fatal("Start(hangstderr) succeeded, want handshake failure")
	}
	var he *HandshakeError
	if !errors.As(err, &he) {
		t.Fatalf("err = %v, want HandshakeError", err)
	}
	if he.Stage != "initialize" {
		t.Fatalf("stage = %q, want initialize", he.Stage)
	}
	if len(he.StderrTail) == 0 || !strings.Contains(strings.Join(he.StderrTail, " "), "cannot start codex") {
		t.Fatalf("stderr tail = %v, want the agent's failure line", he.StderrTail)
	}
	if !strings.Contains(err.Error(), "cannot start codex") {
		t.Fatalf("Error() = %q, want it to carry the stderr tail", err.Error())
	}
}

func TestRunnerPromptRequiresStartAndOpenState(t *testing.T) {
	r := NewRunner(RunnerConfig{Profile: NewCodexProfile(CodexConfig{})})
	if _, err := r.Prompt(context.Background(), "hi", nil, GuardLimits{}); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("Prompt before Start = %v, want ErrNotStarted", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close before Start: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close idempotent: %v", err)
	}
	if _, err := r.Prompt(context.Background(), "hi", nil, GuardLimits{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Prompt after Close = %v, want ErrClosed", err)
	}
}

func TestRunnerStartWrapperAndClose(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	r, _ := lifecycleRunner(t, "basic", func(rc *RunnerConfig) {
		rc.Wrapper = []string{sh, "-c", `exec "$@"`, "sh"}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start with wrapper: %v", err)
	}
	rec := &recorder{}
	res, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if !strings.Contains(res.Text, "hello world") {
		t.Fatalf("text = %q", res.Text)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	waitUntil(t, 5*time.Second, "close reaped process", r.Exited)
	if _, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Prompt after Close = %v, want ErrClosed", err)
	}
}

func TestRunnerResumePrefersSessionResume(t *testing.T) {
	r, dump := lifecycleRunner(t, "resume", func(rc *RunnerConfig) { rc.ResumeSessionID = "sess-old" })
	defer r.Close()
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := r.SessionID(); got != "sess-old" {
		t.Fatalf("SessionID = %q, want sess-old", got)
	}
	d := readFileString(dump)
	if !strings.Contains(d, "method=session/resume") {
		t.Fatalf("dump = %q, want session/resume", d)
	}
	if strings.Contains(d, "method=session/load") {
		t.Fatalf("dump = %q, must prefer session/resume over session/load", d)
	}
}

func TestRunnerLoadFallsBackAndSuppressesReplay(t *testing.T) {
	r, dump := lifecycleRunner(t, "load", func(rc *RunnerConfig) { rc.ResumeSessionID = "sess-old" })
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := r.SessionID(); got != "sess-old" {
		t.Fatalf("SessionID = %q, want sess-old", got)
	}
	d := readFileString(dump)
	if !strings.Contains(d, "method=session/load") || strings.Contains(d, "method=session/resume") {
		t.Fatalf("dump = %q, want session/load fallback", d)
	}
	rec := &recorder{}
	res, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if strings.Contains(res.Text, "replayed-history") {
		t.Fatalf("replayed history leaked into result: %q", res.Text)
	}
	if !strings.Contains(res.Text, "hello world") {
		t.Fatalf("text = %q, want live turn text", res.Text)
	}
	for _, ev := range rec.events {
		if strings.Contains(ev.Content, "replayed-history") {
			t.Fatalf("replay event leaked: %+v", ev)
		}
	}
}

func TestRunnerResumeWithoutCapabilityFails(t *testing.T) {
	r, _ := lifecycleRunner(t, "none", func(rc *RunnerConfig) { rc.ResumeSessionID = "sess-old" })
	defer r.Close()
	err := r.Start(context.Background())
	var he *HandshakeError
	if !errors.As(err, &he) || he.Stage != "session/restore" {
		t.Fatalf("Start(none) = %v, want session/restore HandshakeError", err)
	}
}

func TestRunnerPermissionRequestDeniedByPolicy(t *testing.T) {
	r, _ := lifecycleRunner(t, "permission", nil)
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	res, err := r.Prompt(ctx, "write", rec.emit, GuardLimits{})
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if !strings.Contains(res.Text, "reject-1") || !strings.Contains(res.Text, "selected") {
		t.Fatalf("permission result = %q, want reject option selected by policy", res.Text)
	}
}

func TestRunnerCancelSendsSessionCancel(t *testing.T) {
	r, dump := lifecycleRunner(t, "cancel", nil)
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	type promptOut struct {
		res PromptResult
		err error
	}
	done := make(chan promptOut, 1)
	go func() {
		rec := &recorder{}
		res, err := r.Prompt(ctx, "wait", rec.emit, GuardLimits{})
		done <- promptOut{res, err}
	}()
	waitUntil(t, 3*time.Second, "prompt arrived at fake agent", func() bool {
		return strings.Contains(readFileString(dump), "method=session/prompt")
	})
	if err := r.Cancel(ctx); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	select {
	case out := <-done:
		if out.err != nil {
			t.Fatalf("Prompt after cancel: %v", out.err)
		}
		if out.res.StopReason != StopCancelled {
			t.Fatalf("StopReason = %q, want cancelled", out.res.StopReason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Prompt did not return after Cancel")
	}
	waitUntil(t, 3*time.Second, "session/cancel written", func() bool {
		return strings.Contains(readFileString(dump), "cancel sessionId=sess-1")
	})
}

func TestRunnerCancelGraceReclaimsProcessTree(t *testing.T) {
	r, dump := lifecycleRunner(t, "tree", func(rc *RunnerConfig) {
		rc.CloseGrace = 120 * time.Millisecond
	})
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := r.Prompt(ctx, "hang", func(Event) {}, GuardLimits{})
		done <- err
	}()
	var pids []int
	waitUntil(t, 5*time.Second, "tree processes spawned", func() bool {
		text := readFileString(dump)
		pids = parseTreePIDs(text)
		return len(pids) == 3
	})
	// 失败时也要回收整个进程组，避免泄漏。
	defer func() {
		if len(pids) > 0 {
			_ = syscall.Kill(-pids[0], syscall.SIGKILL)
		}
	}()
	if err := r.Cancel(ctx); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Prompt returned nil after the agent was killed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Prompt did not return after grace kill")
	}
	waitUntil(t, 5*time.Second, "process tree reaped", func() bool {
		for _, pid := range pids {
			if processAlive(pid) {
				return false
			}
		}
		return true
	})
	if !strings.Contains(readFileString(dump), "cancel sessionId=sess-1") {
		t.Fatal("session/cancel notification was not written")
	}
}

func parseTreePIDs(dump string) []int {
	var pids []int
	for _, line := range strings.Split(dump, "\n") {
		if !strings.HasPrefix(line, "tree pid=") {
			continue
		}
		rest := strings.TrimPrefix(line, "tree pid=")
		if i := strings.IndexByte(rest, ' '); i >= 0 {
			rest = rest[:i]
		}
		if pid, err := strconv.Atoi(rest); err == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func TestKillAfterGraceSkipsExitedProcess(t *testing.T) {
	var mu sync.Mutex
	kills := 0
	kill := func() {
		mu.Lock()
		kills++
		mu.Unlock()
	}
	// 已退出：立即返回且不发信号。
	closed := make(chan struct{})
	close(closed)
	start := time.Now()
	killAfterGrace(&proc{waitDone: closed}, time.Second, kill)
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("exited process waited for grace: %s", elapsed)
	}
	// 宽限期内退出：同样不发信号。
	exiting := make(chan struct{})
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(exiting)
	}()
	killAfterGrace(&proc{waitDone: exiting}, 300*time.Millisecond, kill)
	// 仍存活：超过宽限后回收。
	alive := make(chan struct{})
	killAfterGrace(&proc{waitDone: alive}, 40*time.Millisecond, kill)
	mu.Lock()
	defer mu.Unlock()
	if kills != 1 {
		t.Fatalf("kill calls = %d, want exactly 1 (only for alive process)", kills)
	}
}

func TestRunnerErrorEvents(t *testing.T) {
	for _, tc := range []struct {
		script   string
		code     string
		endCode  string
		message  string
		stop     string
		textPart string
	}{
		{"error401", "llm_unauthorized", "llm_unauthorized", "凭据", StopEndTurn, ""},
		{"error404", "llm_provider_incompatible", "llm_provider_incompatible", "gateway", StopEndTurn, ""},
		{"maxtokens", "agent_error", "agent_error", "模型输出达到长度上限", StopMaxTokens, "partial"},
	} {
		t.Run(tc.script, func(t *testing.T) {
			r, _ := lifecycleRunner(t, tc.script, nil)
			defer r.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := r.Start(ctx); err != nil {
				t.Fatalf("Start: %v", err)
			}
			rec := &recorder{}
			res, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
			if err != nil {
				t.Fatalf("Prompt: %v", err)
			}
			if res.StopReason != tc.stop {
				t.Fatalf("StopReason = %q, want %q", res.StopReason, tc.stop)
			}
			if tc.textPart != "" && !strings.Contains(res.Text, tc.textPart) {
				t.Fatalf("Text = %q, want %q", res.Text, tc.textPart)
			}
			errEv, ok := rec.first(EventError)
			if !ok {
				t.Fatalf("no error event: %v", rec.types())
			}
			if errEv.Code != tc.code || !strings.Contains(errEv.Message, tc.message) {
				t.Fatalf("error event = %+v", errEv)
			}
			endEv, ok := rec.first(EventEnd)
			if !ok || endEv.Reason != "error" || endEv.Code != tc.endCode {
				t.Fatalf("end event = %+v ok=%v", endEv, ok)
			}
		})
	}
}

func TestRunnerRPCErrorRoutesThroughEndTurn(t *testing.T) {
	r, _ := lifecycleRunner(t, "rpcerror", nil)
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := &recorder{}
	_, err := r.Prompt(ctx, "hi", rec.emit, GuardLimits{})
	if err == nil {
		t.Fatal("Prompt returned nil on JSON-RPC error")
	}
	var re *rpcError
	if !errors.As(err, &re) || re.Code != -32000 {
		t.Fatalf("err = %v, want rpcError -32000", err)
	}
	errEv, ok := rec.first(EventError)
	if !ok || errEv.Code != "agent_error" || !strings.Contains(errEv.Message, "rpc boom") {
		t.Fatalf("error event = %+v ok=%v", errEv, ok)
	}
	endEv, ok := rec.first(EventEnd)
	if !ok || endEv.Reason != "error" || endEv.Code != "agent_error" {
		t.Fatalf("end event = %+v ok=%v", endEv, ok)
	}
}

func TestRunnerGuardrailDefaultsAndPause(t *testing.T) {
	t.Run("zero values use defaults 4/8", func(t *testing.T) {
		r, _ := lifecycleRunner(t, "repeat", nil)
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		rec := &recorder{}
		res, err := r.Prompt(ctx, "loop", rec.emit, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if res.GuardrailStopped {
			t.Fatal("five repeated calls must not pause with defaults 4/8")
		}
		var warns, pauses int
		for _, ev := range rec.events {
			if ev.Type != EventGuardrail {
				continue
			}
			switch ev.GuardrailKind {
			case "warn":
				warns++
				if ev.GuardrailCount != 4 {
					t.Fatalf("warn count = %d, want 4", ev.GuardrailCount)
				}
			case "pause":
				pauses++
			}
		}
		if warns != 1 || pauses != 0 {
			t.Fatalf("guardrail events warn=%d pause=%d, want 1/0", warns, pauses)
		}
	})
	t.Run("pause stops turn and cancels session", func(t *testing.T) {
		r, dump := lifecycleRunner(t, "repeat", nil)
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		rec := &recorder{}
		res, err := r.Prompt(ctx, "loop", rec.emit, GuardLimits{Warn: 2, Pause: 3})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if !res.GuardrailStopped {
			t.Fatal("GuardrailStopped = false, want true when pause threshold hit")
		}
		var warn, pause bool
		for _, ev := range rec.events {
			if ev.Type != EventGuardrail {
				continue
			}
			if ev.GuardrailKind == "warn" && ev.GuardrailCount == 2 {
				warn = true
			}
			if ev.GuardrailKind == "pause" && ev.GuardrailCount == 3 {
				pause = true
			}
		}
		if !warn || !pause {
			t.Fatalf("guardrail events warn=%v pause=%v", warn, pause)
		}
		waitUntil(t, 3*time.Second, "session/cancel after guardrail pause", func() bool {
			return strings.Contains(readFileString(dump), "cancel sessionId=sess-1")
		})
	})
}

func TestRunnerElicitationAndPermissionQuestion(t *testing.T) {
	t.Run("form accept", func(t *testing.T) {
		var gotQ Question
		r, _ := lifecycleRunner(t, "elicit-form", func(rc *RunnerConfig) {
			rc.OnQuestion = func(_ context.Context, q Question) (Answer, error) {
				gotQ = q
				return Answer{Text: "staging"}, nil
			}
		})
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		res, err := r.Prompt(ctx, "deploy", func(Event) {}, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if gotQ.CallID != "el-1" || gotQ.Body != "请选择环境" || gotQ.Title != "目标环境" {
			t.Fatalf("question = %+v", gotQ)
		}
		if !strings.Contains(res.Text, `"action":"accept"`) || !strings.Contains(res.Text, `"env":"staging"`) {
			t.Fatalf("res.Text = %q", res.Text)
		}
	})

	t.Run("form json object", func(t *testing.T) {
		r, _ := lifecycleRunner(t, "elicit-form", func(rc *RunnerConfig) {
			rc.OnQuestion = func(_ context.Context, q Question) (Answer, error) {
				return Answer{Text: `{"env":"prod","region":"cn"}`}, nil
			}
		})
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		res, err := r.Prompt(ctx, "deploy", func(Event) {}, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if !strings.Contains(res.Text, `"region":"cn"`) {
			t.Fatalf("res.Text = %q", res.Text)
		}
	})

	t.Run("decline when headless or user declines", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			fn   QuestionHandler
		}{
			{"nil handler", nil},
			{"user decline", func(context.Context, Question) (Answer, error) { return Answer{Declined: true}, nil }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r, _ := lifecycleRunner(t, "elicit-form", func(rc *RunnerConfig) { rc.OnQuestion = tc.fn })
				defer r.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := r.Start(ctx); err != nil {
					t.Fatalf("Start: %v", err)
				}
				res, err := r.Prompt(ctx, "deploy", func(Event) {}, GuardLimits{})
				if err != nil {
					t.Fatalf("Prompt: %v", err)
				}
				if !strings.Contains(res.Text, `"action":"decline"`) {
					t.Fatalf("res.Text = %q, want decline", res.Text)
				}
			})
		}
	})

	t.Run("timeout returns decline with reason", func(t *testing.T) {
		r, _ := lifecycleRunner(t, "elicit-form", func(rc *RunnerConfig) {
			rc.OnQuestion = func(context.Context, Question) (Answer, error) {
				return Answer{TimedOut: true}, ErrQuestionTimeout
			}
		})
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		res, err := r.Prompt(ctx, "deploy", func(Event) {}, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if !strings.Contains(res.Text, `"action":"decline"`) || !strings.Contains(res.Text, `"question_timeout"`) {
			t.Fatalf("res.Text = %q, want decline with question_timeout", res.Text)
		}
	})

	t.Run("non-form mode declined immediately", func(t *testing.T) {
		called := false
		r, _ := lifecycleRunner(t, "elicit-url", func(rc *RunnerConfig) {
			rc.OnQuestion = func(context.Context, Question) (Answer, error) {
				called = true
				return Answer{Text: "x"}, nil
			}
		})
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		res, err := r.Prompt(ctx, "login", func(Event) {}, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if called || !strings.Contains(res.Text, `"action":"decline"`) {
			t.Fatalf("called=%v res.Text=%q", called, res.Text)
		}
	})

	t.Run("permission question routed to OnQuestion", func(t *testing.T) {
		r, _ := lifecycleRunner(t, "perm-question", func(rc *RunnerConfig) {
			rc.OnQuestion = func(_ context.Context, q Question) (Answer, error) {
				if q.Body != "选哪个框架？" || len(q.Options) != 2 {
					t.Fatalf("unexpected question: %+v", q)
				}
				return Answer{OptionID: "vue"}, nil
			}
		})
		defer r.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		res, err := r.Prompt(ctx, "choose", func(Event) {}, GuardLimits{})
		if err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		if !strings.Contains(res.Text, `"optionId":"vue"`) {
			t.Fatalf("res.Text = %q, want optionId vue", res.Text)
		}
	})

	t.Run("close cancels pending question handler", func(t *testing.T) {
		started := make(chan struct{})
		unblocked := make(chan error, 1)
		r, _ := lifecycleRunner(t, "elicit-form", func(rc *RunnerConfig) {
			rc.OnQuestion = func(ctx context.Context, _ Question) (Answer, error) {
				close(started)
				<-ctx.Done()
				unblocked <- ctx.Err()
				return Answer{}, ctx.Err()
			}
		})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		go func() {
			_, _ = r.Prompt(ctx, "wait", func(Event) {}, GuardLimits{})
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("OnQuestion did not start")
		}
		_ = r.Close()
		select {
		case err := <-unblocked:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("pending question err = %v, want Canceled", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("pending question did not unblock on Close")
		}
	})
}

// Exited 报告子进程是否已被回收（进程已退出）。测试与运维观测使用。
func (r *Runner) Exited() bool {
	r.mu.Lock()
	p := r.proc
	r.mu.Unlock()
	if p == nil {
		return true
	}
	return p.exited()
}
