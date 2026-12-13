// 文件说明：runner.go — ACP 会话生命周期：Start（握手 + 建会话）/ Prompt / Cancel / Close / SessionID / Resume
//
// 用法
//
//	r := NewRunner(RunnerConfig{Profile: profile, WorkDir: dir, Env: env, HandshakeTimeout: 30*time.Second})
//	defer r.Close()
//	if err := r.Start(ctx); err != nil { … }
//	res, err := r.Prompt(ctx, "…", emit, connGuard)   // emit 收统一事件
//	_ = res
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent（门面）、gocloudagent/cli
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/runner.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] conn.go, events.go, guardrails.go, linefilter.go, process.go, profile.go, profile_codex.go
//
// 主要符号
//
//	type RunnerConfig struct{…}
//	type Runner struct{…}
//	func NewRunner(cfg RunnerConfig) *Runner
//	func (r *Runner) Start(ctx context.Context) error
//	func (r *Runner) Prompt(ctx context.Context, text string, emit EmitFunc, limits GuardLimits) (PromptResult, error)
//	func (r *Runner) Cancel(ctx context.Context) error
//	func (r *Runner) Close() error
//	func (r *Runner) SessionID() string
//	type PromptResult struct{…}
//
// 进程模型：一次 Runner 对应一个 Agent 子进程 + 一个会话。run 结束由调用方 Close，
// 因此工作区可以整目录删除，不存在跨 run 共享状态。

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrNotStarted 表示 Prompt 在 Start 之前被调用。
var ErrNotStarted = errors.New("acp: runner not started")

// ErrClosed 表示 Runner 已关闭。
var ErrClosed = errors.New("acp: runner closed")

// 握手与关闭的默认预算。
const (
	defaultHandshakeTimeout = 30 * time.Second
	defaultCloseGrace       = 5 * time.Second
)

// PromptResult 是一轮 prompt 的结果。
type PromptResult struct {
	StopReason string
	Text       string
	Usage      Usage
	// GuardrailStopped 表示本轮因护栏阈值被主动中止。
	GuardrailStopped bool
}

// RunnerConfig 是一个 Runner 的构造参数。
type RunnerConfig struct {
	// Profile 是编码 Agent 的差异点（必填）。
	Profile Profile
	// WorkDir 是本轮工作目录（codex 的 cwd，也是 HOME / TMPDIR 的根）。
	WorkDir string
	// Env 是完整的子进程环境（由调用方按白名单重建，含密钥）。
	Env []string
	// Wrapper 是可选的执行包裹命令（如沙盒 host 包装器）：非空时以其为 binary，原命令作为参数。
	Wrapper []string
	// HandshakeTimeout 是 initialize 超时，零值取 30s。
	HandshakeTimeout time.Duration
	// CloseGrace 是取消后强杀前的宽限，零值取 5s。
	CloseGrace time.Duration
	// ResumeSessionID 非空时用 session/resume 或 session/load 恢复。
	ResumeSessionID string
	// OnStderr 接收脱敏后的 stderr 行（可选）。
	OnStderr func(line string)
	// Warn 接收内部告警（可选）。
	Warn func(msg string, err error)
}

// Runner 是一次 ACP 会话。
type Runner struct {
	cfg RunnerConfig

	mu        sync.Mutex
	proc      *proc
	conn      *Conn
	tr        *translator
	sessionID string
	started   bool
	closed    bool
	canResume bool
	canLoad   bool

	// prompt 期间的工具调用序号（用于给没有 id 的调用补 id）。
	seq int
}

// NewRunner 构造 Runner。
func NewRunner(cfg RunnerConfig) *Runner {
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = defaultHandshakeTimeout
	}
	if cfg.CloseGrace <= 0 {
		cfg.CloseGrace = defaultCloseGrace
	}
	if cfg.Warn == nil {
		cfg.Warn = func(string, error) {}
	}
	r := &Runner{cfg: cfg}
	if cfg.Profile != nil {
		r.tr = newTranslator(cfg.Profile, func(Event) {}, time.Now)
	}
	return r
}

// SessionID 返回当前会话 id。
func (r *Runner) SessionID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessionID
}

// Framework 返回 Profile 的框架标识。
func (r *Runner) Framework() string {
	if r.cfg.Profile == nil {
		return ""
	}
	return r.cfg.Profile.Name()
}

// Start 派发子进程、握手并打开会话。
func (r *Runner) Start(ctx context.Context) error {
	if r.cfg.Profile == nil {
		return errors.New("acp: nil profile")
	}
	env, err := r.cfg.Profile.Prepare(r.cfg.WorkDir)
	if err != nil {
		return fmt.Errorf("acp: prepare: %w", err)
	}
	bin, args := r.cfg.Profile.Command(r.cfg.WorkDir)
	if len(r.cfg.Wrapper) > 0 {
		args = append(append([]string{}, r.cfg.Wrapper[1:]...), append([]string{bin}, args...)...)
		bin = r.cfg.Wrapper[0]
	}
	p, err := spawnProc(procSpec{
		Binary:   bin,
		Args:     args,
		Dir:      r.cfg.WorkDir,
		Env:      mergeEnv(r.cfg.Env, env),
		OnStderr: r.cfg.OnStderr,
	})
	if err != nil {
		return err
	}
	filter := newLineFilter(p.stdoutReader(), r.cfg.Warn)
	conn := newConn(p.stdinWriter(), filter, r.handler, r.cfg.Warn, 0)

	r.mu.Lock()
	r.proc, r.conn = p, conn
	r.mu.Unlock()
	conn.start()
	// stdout 读完后才能回收子进程：os/exec 的 Wait 会关闭三路管道。
	go func() {
		<-conn.Done()
		p.finish()
	}()

	if err := r.openSession(ctx); err != nil {
		r.Close()
		return err
	}
	r.mu.Lock()
	r.started = true
	r.mu.Unlock()
	return nil
}

// openSession 执行 initialize，再建 / 恢复会话，最后设置模式。
func (r *Runner) openSession(ctx context.Context) error {
	caps := map[string]any{
		"fs":          map[string]bool{"readTextFile": false, "writeTextFile": false},
		"terminal":    false,
		"elicitation": map[string]any{"form": map[string]any{}},
	}
	for k, v := range r.cfg.Profile.ClientCapabilities() {
		caps[k] = v
	}
	ictx, cancel := context.WithTimeout(ctx, r.cfg.HandshakeTimeout)
	defer cancel()
	res, err := r.conn.call(ictx, MethodInitialize, map[string]any{
		"protocolVersion":    ProtocolVersionNumber,
		"clientCapabilities": caps,
		"clientInfo":         map[string]string{"name": "simplebase", "version": "1"},
	})
	if err != nil {
		return fmt.Errorf("acp: initialize: %w", err)
	}
	var init struct {
		AgentCapabilities struct {
			LoadSession         bool `json:"loadSession"`
			SessionCapabilities struct {
				Resume json.RawMessage `json:"resume"`
			} `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
	}
	_ = json.Unmarshal(res, &init)
	r.canResume = len(init.AgentCapabilities.SessionCapabilities.Resume) > 0
	r.canLoad = init.AgentCapabilities.LoadSession

	sp := r.cfg.Profile.SessionParams(r.cfg.WorkDir)
	if sp.MCPServers == nil {
		sp.MCPServers = []MCPServer{}
	}
	params := map[string]any{"cwd": sp.CWD, "mcpServers": sp.MCPServers}
	if len(sp.Meta) > 0 {
		params["_meta"] = sp.Meta
	}

	sid := r.cfg.ResumeSessionID
	switch {
	case sid == "":
		newParams := map[string]any{"cwd": sp.CWD, "mcpServers": sp.MCPServers}
		if len(sp.Meta) > 0 {
			newParams["_meta"] = sp.Meta
		}
		out, err := r.conn.call(ctx, MethodSessionNew, newParams)
		if err != nil {
			return fmt.Errorf("acp: session/new: %w", err)
		}
		var ns struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(out, &ns); err != nil || ns.SessionID == "" {
			return errors.New("acp: session/new returned no session id")
		}
		sid = ns.SessionID
	case r.canResume:
		params["sessionId"] = sid
		if _, err := r.conn.call(ctx, MethodSessionResume, params); err != nil {
			return fmt.Errorf("acp: session/resume: %w", err)
		}
	case r.canLoad:
		params["sessionId"] = sid
		// session/load 会重放历史，重放期间的更新不转发。
		r.tr.setReplaying(true)
		_, err := r.conn.call(ctx, MethodSessionLoad, params)
		r.tr.setReplaying(false)
		if err != nil {
			return fmt.Errorf("acp: session/load: %w", err)
		}
	default:
		return errors.New("acp: agent advertises neither session/resume nor loadSession")
	}

	if sp.Mode != "" {
		if _, err := r.conn.call(ctx, MethodSessionSetConfigOption, map[string]any{
			"sessionId": sid, "configId": "mode", "value": sp.Mode,
		}); err != nil {
			r.cfg.Warn("acp: set mode failed", err)
		}
	}
	r.tr.setRoot(sid)
	r.mu.Lock()
	r.sessionID = sid
	r.mu.Unlock()
	return nil
}

// Prompt 发送一轮用户消息并等待结束。
//
// 返回的 error 只表示协议 / 进程层失败；模型或工具失败已译成 EventError 帧，
// 由调用方按事件决定 run 终态（与 v3 的语义一致）。
func (r *Runner) Prompt(ctx context.Context, text string, emit EmitFunc, limits GuardLimits) (PromptResult, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return PromptResult{}, ErrClosed
	}
	if !r.started {
		r.mu.Unlock()
		return PromptResult{}, ErrNotStarted
	}
	sid := r.sessionID
	conn := r.conn
	proc := r.proc
	r.mu.Unlock()

	g := newGuard(limits)
	// 在 tool_call 发出前做护栏判定：超过暂停阈值即取消会话并结束本轮。
	emitWrapped := func(ev Event) {
		if ev.Type == EventToolCall && ev.CallID != "" {
			if ge, stop := g.observe(ev.Name, ev.Arguments); ge.Kind != "" {
				emit(Event{
					Type: EventGuardrail, GuardrailKind: ge.Kind, GuardrailCount: ge.Count,
					GuardrailTool: ge.Tool, CallID: ev.CallID, Name: ev.Name,
					Message: fmt.Sprintf("连续相同调用 %d 次", ge.Count),
				})
				if stop {
					_ = r.Cancel(ctx)
				}
			}
		}
		emit(ev)
	}
	r.tr.mu.Lock()
	r.tr.emitFn = emitWrapped
	r.tr.mu.Unlock()

	out, err := conn.call(ctx, MethodSessionPrompt, map[string]any{
		"sessionId": sid,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	})
	var rpcErr *rpcError
	if err != nil {
		var re *rpcError
		if errors.As(err, &re) {
			rpcErr = re
		} else if errors.Is(err, ErrConnClosed) {
			// 连接被提前关闭：子进程退出或通知队列溢出。
			r.tr.endTurn("", &rpcError{Code: rpcInternalError, Message: "agent connection closed"})
			if proc != nil {
				proc.kill()
			}
			code := "subprocess_exit"
			if conn.overflowed() {
				code = "queue_overflow"
			}
			return PromptResult{Usage: r.tr.usage()}, &RunError{Code: code, Message: "agent connection closed"}
		}
		// ctx 取消（客户端断开 / 停机）：把协议取消发给 Agent，本轮按取消收尾，
		// 返回的 error 由调用方决定落 canceled 还是 failed。
		r.tr.endTurn("", nil)
		return PromptResult{Usage: r.tr.usage(), StopReason: StopCancelled}, err
	}
	var resp struct {
		StopReason string `json:"stopReason"`
		Usage      struct {
			InputTokens      int `json:"inputTokens"`
			OutputTokens     int `json:"outputTokens"`
			CachedReadTokens int `json:"cachedReadTokens"`
			ReasoningTokens  int `json:"reasoningTokens"`
		} `json:"usage"`
	}
	// 响应可能先于通知被读到：先排空通知队列，再结算本轮。
	if ferr := conn.flush(ctx); ferr != nil && !errors.Is(ferr, ErrConnClosed) {
		r.cfg.Warn("acp: flush notifications failed", ferr)
	}
	if len(out) > 0 {
		_ = json.Unmarshal(out, &resp)
	}
	if resp.Usage.InputTokens > 0 || resp.Usage.OutputTokens > 0 {
		r.tr.addUsage(Usage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			CachedTokens:     resp.Usage.CachedReadTokens,
			ReasoningTokens:  resp.Usage.ReasoningTokens,
		})
	}
	r.tr.endTurn(resp.StopReason, rpcErr)
	res := PromptResult{StopReason: resp.StopReason, Usage: r.tr.usage()}
	r.tr.mu.Lock()
	res.Text = r.tr.text.String()
	r.tr.mu.Unlock()
	return res, nil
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

// Cancel 发送 session/cancel；宽限期后仍不退出则整组强杀。
func (r *Runner) Cancel(ctx context.Context) error {
	r.mu.Lock()
	conn, proc, sid := r.conn, r.proc, r.sessionID
	r.mu.Unlock()
	if conn == nil {
		return nil
	}
	err := conn.notify(MethodSessionCancel, map[string]any{"sessionId": sid})
	if proc != nil {
		grace := r.cfg.CloseGrace
		go func() {
			time.Sleep(grace)
			if proc.cmd != nil && proc.cmd.Process != nil {
				proc.kill()
			}
		}()
	}
	return err
}

// Close 关闭会话并回收子进程。
func (r *Runner) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	conn, proc := r.conn, r.proc
	r.mu.Unlock()

	if conn != nil {
		conn.close()
	}
	if proc != nil {
		proc.kill()
	}
	return nil
}

// RunError 是 ACP 层的运行错误（错误码进 sys_agent_runs.error_code）。
type RunError struct {
	Code    string
	Message string
}

func (e *RunError) Error() string { return e.Code + ": " + e.Message }

// handler 处理 Agent → 客户端的反向请求与通知。
func (r *Runner) handler(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case MethodSessionUpdate:
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(params, &p)
		r.tr.handle(params, p.SessionID)
		return nil, nil
	case MethodSessionRequestPermission:
		return r.onPermission(ctx, params)
	default:
		// 扩展通知（如 codex 的 session_info_update）留给 ClassifyError 使用。
		if strings.HasPrefix(method, "session/") || strings.Contains(method, "_update") {
			r.tr.addAdapterMessage(method, params)
		}
		return nil, nil
	}
}

// onPermission 应答 session/request_permission。
//
// 首期策略：一律拒绝（cancelled），由宿主 MCP 执行端按 writable / CommandPolicy
// 做真正的拦截。这样即使 Agent 侧把审批关掉，写权限也不在 ACP 层放开。
func (r *Runner) onPermission(_ context.Context, params json.RawMessage) (any, *rpcError) {
	var req struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &req)
	// 找到 reject 类选项；找不到就返回空选项（视为取消）。
	for _, o := range req.Options {
		if o.Kind == "reject_once" || o.Kind == "reject_always" {
			return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.OptionID}}, nil
		}
	}
	return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
}

// mergeEnv 把 base 与 extra 合并（extra 覆盖同名键）。
func mergeEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	overridden := make(map[string]bool, len(extra))
	for _, kv := range extra {
		if i := strings.IndexByte(kv, '='); i > 0 {
			overridden[kv[:i]] = true
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i > 0 && overridden[kv[:i]] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}
