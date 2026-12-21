// 文件说明：runner.go — ACP 会话生命周期：Start（握手 + 建会话）/ Prompt / Cancel / Close / SessionID / Resume / 提问应答
//
// 用法
//
//	r := NewRunner(RunnerConfig{Profile: profile, WorkDir: dir, Env: env, HandshakeTimeout: 30*time.Second, OnQuestion: qh})
//	defer r.Close()
//	if err := r.Start(ctx); err != nil { … }
//	res, err := r.Prompt(ctx, "…", emit, GuardLimits{})   // emit 收统一事件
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
//	[下游] github.com/coder/acp-go-sdk（经 conn.go）、标准库
//	[同包] conn.go, events.go, guardrails.go, linefilter.go, process.go, profile.go, profile_codex.go, question.go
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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// ErrNotStarted 表示 Prompt 在 Start 之前被调用。
var ErrNotStarted = errors.New("acp: runner not started")

// ErrClosed 表示 Runner 已关闭。
var ErrClosed = errors.New("acp: runner closed")

// 握手与关闭的默认预算。
const (
	defaultHandshakeTimeout = 30 * time.Second
	defaultCloseGrace       = 5 * time.Second
	// stderrTailLines 是握手失败时随错误上报的 stderr 行数上限。
	stderrTailLines = 3
)

// PromptResult 是一轮 prompt 的结果。
type PromptResult struct {
	StopReason string
	Text       string
	Usage      Usage
	// GuardrailStopped 表示本轮因护栏暂停阈值被主动中止（Runner 已发出 session/cancel）。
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
	// OnQuestion 在 Agent 请求用户输入（elicitation/create 或提问型权限请求）时回调；
	// 为 nil 时视为无交互能力，立即返回 decline。
	OnQuestion QuestionHandler
	// OnStderr 接收脱敏后的 stderr 行（可选）。
	OnStderr func(line string)
	// Warn 接收内部告警（可选）。
	Warn func(msg string, err error)
	// Trace 接收握手与进程生命周期的诊断事件（可选）：kv 为成对的 key, value。
	// 只含脱敏后的元数据（环境变量只给名字，不给值）。
	Trace func(msg string, kv ...any)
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
	canceling bool
	canResume bool
	canLoad   bool

	pendingMu   sync.Mutex
	pendingQ    map[string]context.CancelFunc
	questionSeq atomic.Int64

	// stderrMu 保护握手期间暂存的 stderr 尾巴（RunHandshake 失败时并入错误）。
	stderrMu   sync.Mutex
	stderrTail []string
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
	if cfg.Trace == nil {
		cfg.Trace = func(string, ...any) {}
	}
	r := &Runner{
		cfg:      cfg,
		pendingQ: make(map[string]context.CancelFunc),
	}
	if cfg.Profile != nil {
		r.tr = newTranslator(cfg.Profile, func(Event) {}, time.Now)
		r.tr.warn = cfg.Warn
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
	fullEnv := mergeEnv(r.cfg.Env, env)
	startedAt := time.Now()
	r.cfg.Trace("acp: spawn agent",
		"binary", bin, "args", strings.Join(args, " "), "dir", r.cfg.WorkDir,
		"resolved", lookPathOrErr(bin, fullEnv), "path_env", envValue(fullEnv, "PATH"),
		"env_keys", strings.Join(envKeys(fullEnv), ","),
		"handshake_timeout", r.cfg.HandshakeTimeout.String())
	p, err := spawnProc(procSpec{
		Binary:   bin,
		Args:     args,
		Dir:      r.cfg.WorkDir,
		Env:      fullEnv,
		OnStderr: r.captureStderr(),
	})
	if err != nil {
		r.cfg.Trace("acp: spawn failed", "binary", bin, "error", err.Error())
		return err
	}
	r.cfg.Trace("acp: agent started", "pid", p.pid())
	filter := newLineFilter(p.stdoutReader(), r.cfg.Warn)
	conn := newConn(p.stdinWriter(), filter, r.handler, r.cfg.Warn)

	r.mu.Lock()
	r.proc, r.conn = p, conn
	r.mu.Unlock()
	conn.start()
	// stdout 读完后才能回收子进程：os/exec 的 Wait 会关闭三路管道。
	go func() {
		<-conn.Done()
		r.cancelPending()
		p.finish()
	}()

	if err := r.openSession(ctx); err != nil {
		tail := r.stderrTailLines()
		r.Close()
		if he, ok := err.(*HandshakeError); ok {
			he.StderrTail = tail
		}
		// 子进程是否已自行退出、退出码是什么，是区分「二进制/运行时缺失」与「握手超时」的关键。
		exit := "running"
		select {
		case <-p.waitDone:
		case <-time.After(500 * time.Millisecond):
		}
		if p.exited() && p.cmd.ProcessState != nil {
			exit = p.cmd.ProcessState.String()
		}
		r.cfg.Trace("acp: handshake failed",
			"pid", p.pid(), "elapsed_ms", time.Since(startedAt).Milliseconds(),
			"error", err.Error(), "ctx_err", fmt.Sprint(ctx.Err()),
			"process", exit, "stderr_tail", strings.Join(tail, " | "))
		return err
	}
	r.cfg.Trace("acp: session ready", "pid", p.pid(), "session_id", r.SessionID(),
		"elapsed_ms", time.Since(startedAt).Milliseconds())
	r.clearStderrTail()
	r.mu.Lock()
	r.started = true
	r.mu.Unlock()
	return nil
}

// captureStderr 把每一行 stderr 转发给 cfg.OnStderr，同时暂存最近几行，
// 供握手失败时并入 HandshakeError（只保留有界尾巴，避免无界增长）。
func (r *Runner) captureStderr() func(string) {
	return func(line string) {
		r.stderrMu.Lock()
		r.stderrTail = append(r.stderrTail, line)
		if len(r.stderrTail) > stderrTailLines {
			r.stderrTail = r.stderrTail[len(r.stderrTail)-stderrTailLines:]
		}
		r.stderrMu.Unlock()
		if r.cfg.OnStderr != nil {
			r.cfg.OnStderr(line)
		}
	}
}

func (r *Runner) stderrTailLines() []string {
	r.stderrMu.Lock()
	defer r.stderrMu.Unlock()
	return append([]string{}, r.stderrTail...)
}

func (r *Runner) clearStderrTail() {
	r.stderrMu.Lock()
	r.stderrTail = nil
	r.stderrMu.Unlock()
}

// openSession 执行 initialize，再建 / 恢复会话，最后设置模式。
func (r *Runner) openSession(ctx context.Context) error {
	caps := acpsdk.ClientCapabilities{
		Fs:          acpsdk.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
		Terminal:    false,
		Elicitation: &acpsdk.ElicitationCapabilities{Form: &acpsdk.ElicitationFormCapabilities{}},
	}
	if _, ok := r.cfg.Profile.ClientCapabilities()["subagents"]; ok {
		caps.Subagents = &acpsdk.SubagentCapabilities{}
	}
	ictx, cancel := context.WithTimeout(ctx, r.cfg.HandshakeTimeout)
	defer cancel()
	stageStart := time.Now()
	r.cfg.Trace("acp: initialize begin", "timeout", r.cfg.HandshakeTimeout.String())
	initResp, err := sendRequest[acpsdk.InitializeResponse](r.conn, ictx, MethodInitialize, acpsdk.InitializeRequest{
		ProtocolVersion:    acpsdk.ProtocolVersionNumber,
		ClientCapabilities: caps,
		ClientInfo:         &acpsdk.Implementation{Name: "simplebase", Version: "1"},
	})
	if err != nil {
		r.cfg.Trace("acp: initialize failed", "elapsed_ms", time.Since(stageStart).Milliseconds(), "error", err.Error())
		return &HandshakeError{Stage: "initialize", Err: err}
	}
	r.cfg.Trace("acp: initialize ok", "elapsed_ms", time.Since(stageStart).Milliseconds(),
		"can_resume", initResp.AgentCapabilities.SessionCapabilities.Resume != nil,
		"can_load", initResp.AgentCapabilities.LoadSession)
	r.canResume = initResp.AgentCapabilities.SessionCapabilities.Resume != nil
	r.canLoad = initResp.AgentCapabilities.LoadSession

	sp := r.cfg.Profile.SessionParams(r.cfg.WorkDir)
	mcpServers := toSDKMCPServers(sp.MCPServers)
	meta := toSDKMeta(sp.Meta)

	sid := r.cfg.ResumeSessionID
	stageStart = time.Now()
	r.cfg.Trace("acp: open session begin", "resume_session_id", sid, "cwd", sp.CWD, "mcp_servers", len(mcpServers))
	switch {
	case sid == "":
		out, err := sendRequest[acpsdk.NewSessionResponse](r.conn, ctx, MethodSessionNew, acpsdk.NewSessionRequest{
			Cwd:        sp.CWD,
			McpServers: mcpServers,
			Meta:       meta,
		})
		if err != nil {
			r.cfg.Trace("acp: session/new failed", "elapsed_ms", time.Since(stageStart).Milliseconds(), "error", err.Error())
			return &HandshakeError{Stage: "session/new", Err: err}
		}
		if out.SessionId == "" {
			return &HandshakeError{Stage: "session/new", Err: errors.New("returned no session id")}
		}
		sid = string(out.SessionId)
	case r.canResume:
		if _, err := sendRequest[acpsdk.ResumeSessionResponse](r.conn, ctx, MethodSessionResume, acpsdk.ResumeSessionRequest{
			SessionId:  acpsdk.SessionId(sid),
			Cwd:        sp.CWD,
			McpServers: mcpServers,
			Meta:       meta,
		}); err != nil {
			return &HandshakeError{Stage: "session/resume", Err: err}
		}
	case r.canLoad:
		// session/load 会重放历史，重放期间的更新不转发；SDK 在响应返回前已排空先于响应的通知。
		r.tr.setReplaying(true)
		_, err := sendRequest[acpsdk.LoadSessionResponse](r.conn, ctx, MethodSessionLoad, acpsdk.LoadSessionRequest{
			SessionId:  acpsdk.SessionId(sid),
			Cwd:        sp.CWD,
			McpServers: mcpServers,
			Meta:       meta,
		})
		r.tr.setReplaying(false)
		if err != nil {
			return &HandshakeError{Stage: "session/load", Err: err}
		}
	default:
		return &HandshakeError{Stage: "session/restore", Err: errors.New("agent advertises neither session/resume nor loadSession")}
	}

	if sp.Mode != "" {
		if _, err := sendRequest[acpsdk.SetSessionConfigOptionResponse](r.conn, ctx, MethodSessionSetConfigOption, acpsdk.SetSessionConfigOptionRequest{
			ValueId: &acpsdk.SetSessionConfigOptionValueId{
				SessionId: acpsdk.SessionId(sid),
				ConfigId:  "mode",
				Value:     acpsdk.SessionConfigValueId(sp.Mode),
			},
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

func toSDKMCPServers(in []MCPServer) []acpsdk.McpServer {
	out := make([]acpsdk.McpServer, 0, len(in))
	for _, s := range in {
		typ := s.Type
		if typ == "" {
			typ = "http"
		}
		headers := make([]acpsdk.HttpHeader, 0, len(s.Headers))
		for _, h := range s.Headers {
			headers = append(headers, acpsdk.HttpHeader{Name: h.Name, Value: h.Value})
		}
		out = append(out, acpsdk.McpServer{
			Http: &acpsdk.McpServerHttpInline{
				Type:    typ,
				Name:    s.Name,
				Url:     s.URL,
				Headers: headers,
			},
		})
	}
	return out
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
	r.canceling = false
	r.mu.Unlock()

	g := newGuard(limits)
	var guardrailStopped atomic.Bool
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
					guardrailStopped.Store(true)
					_ = r.Cancel(ctx)
				}
			}
		}
		emit(ev)
	}
	r.tr.mu.Lock()
	r.tr.emitFn = emitWrapped
	r.tr.mu.Unlock()

	type promptResponse struct {
		StopReason string `json:"stopReason"`
		Usage      struct {
			InputTokens      int `json:"inputTokens"`
			OutputTokens     int `json:"outputTokens"`
			CachedReadTokens int `json:"cachedReadTokens"`
			ThoughtTokens    int `json:"thoughtTokens"`
			ReasoningTokens  int `json:"reasoningTokens"`
		} `json:"usage"`
	}
	resp, err := sendRequest[promptResponse](conn, ctx, MethodSessionPrompt, acpsdk.PromptRequest{
		SessionId: acpsdk.SessionId(sid),
		Prompt:    []acpsdk.ContentBlock{acpsdk.TextBlock(text)},
	})
	if err != nil {
		var re *rpcError
		if errors.Is(err, ErrConnClosed) {
			// 连接被提前关闭：子进程退出或通知队列溢出。
			r.tr.endTurn("", &rpcError{Code: rpcInternalError, Message: "agent connection closed"})
			if proc != nil {
				proc.kill()
			}
			code := "subprocess_exit"
			if conn.overflowed() {
				code = "queue_overflow"
			}
			return PromptResult{Usage: r.tr.usage(), GuardrailStopped: guardrailStopped.Load()}, &RunError{Code: code, Message: "agent connection closed"}
		}
		if errors.As(err, &re) {
			// JSON-RPC 错误走同一 endTurn 分类路径，产出 error / end 事件；
			// 调用方同时收到协议错误。
			r.tr.endTurn("", re)
			return PromptResult{Usage: r.tr.usage(), GuardrailStopped: guardrailStopped.Load()}, err
		}
		// ctx 取消（客户端断开 / 停机）：把协议取消发给 Agent，本轮按取消收尾，
		// 返回的 error 由调用方决定落 canceled 还是 failed。
		r.tr.endTurn("", nil)
		return PromptResult{Usage: r.tr.usage(), StopReason: StopCancelled, GuardrailStopped: guardrailStopped.Load()}, err
	}

	if resp.Usage.InputTokens > 0 || resp.Usage.OutputTokens > 0 {
		reasoning := resp.Usage.ThoughtTokens
		if reasoning == 0 {
			reasoning = resp.Usage.ReasoningTokens
		}
		r.tr.addUsage(Usage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			CachedTokens:     resp.Usage.CachedReadTokens,
			ReasoningTokens:  reasoning,
		})
	}
	// endTurn 会清空累计正文；本轮结果文本必须在结算前取走。
	r.tr.mu.Lock()
	turnText := r.tr.text.String()
	r.tr.mu.Unlock()
	stopReason := resp.StopReason
	r.tr.endTurn(stopReason, nil)
	res := PromptResult{StopReason: stopReason, Text: turnText, Usage: r.tr.usage(), GuardrailStopped: guardrailStopped.Load()}
	return res, nil
}

// Cancel 发送 session/cancel 并取消所有等待中的提问；宽限期后仍不退出则整组强杀。
func (r *Runner) Cancel(ctx context.Context) error {
	r.mu.Lock()
	r.canceling = true
	conn, proc, sid := r.conn, r.proc, r.sessionID
	r.mu.Unlock()
	r.cancelPending()
	if conn == nil {
		return nil
	}
	err := conn.notify(MethodSessionCancel, acpsdk.CancelNotification{SessionId: acpsdk.SessionId(sid)})
	if proc != nil {
		go killAfterGrace(proc, r.cfg.CloseGrace, proc.kill)
	}
	return err
}

// killAfterGrace 在宽限期后回收仍未退出的进程组。
//
// 进程已退出（waitDone 关闭）时直接返回，不再发信号，避免宽限期间 pid 被复用后
// 误杀无关进程；宽限期内退出也会提前返回，不空等。
func killAfterGrace(proc *proc, grace time.Duration, kill func()) {
	if proc == nil || kill == nil {
		return
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-proc.waitDone:
		return
	case <-timer.C:
	}
	if proc.exited() {
		return
	}
	kill()
}

// Close 关闭会话并立即整组回收子进程（Cancel 的宽限只作用于取消路径）。
func (r *Runner) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.canceling = true
	conn, proc := r.conn, r.proc
	r.mu.Unlock()

	r.cancelPending()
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

// HandshakeError 表示 ACP 握手 / 建会话阶段（initialize、session/new、
// session/resume、session/load）失败。cloudagent 据此映射为 acp_handshake_failed，
// 不依赖错误文案匹配。
type HandshakeError struct {
	Stage string
	Err   error
	// StderrTail 是失败前子进程最近几行 stderr（已脱敏）。
	// codex-acp 握手失败时常常只往 stderr 写原因（如 node 缺失），
	// 协议层只能看到「connection closed」；带上尾巴才能定位。
	StderrTail []string
}

func (e *HandshakeError) Error() string {
	if e == nil {
		return ""
	}
	base := "acp: " + e.Stage
	if e.Err != nil {
		base += ": " + e.Err.Error()
	}
	if len(e.StderrTail) > 0 {
		base += " (stderr: " + strings.Join(e.StderrTail, " | ") + ")"
	}
	return base
}

func (e *HandshakeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// handler 处理 Agent → 客户端的反向请求与通知。
func (r *Runner) handler(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case MethodSessionUpdate, MethodSubagent:
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(params, &p)
		r.tr.handle(params, p.SessionID)
		return nil, nil
	case MethodSessionRequestPermission:
		return r.onPermission(ctx, params)
	case MethodElicitationCreate:
		return r.onElicitation(ctx, params)
	case MethodFilterOversized:
		return nil, acpsdk.NewInternalError("request exceeded the line cap")
	default:
		// 扩展通知（如 codex 的 session_info_update）留给 ClassifyError 使用；
		// 按 ACP 规范未知通知忽略，不报错中断会话。
		if strings.HasPrefix(method, "session/") || strings.Contains(method, "_update") {
			r.tr.addAdapterMessage(method, params)
		}
		return nil, nil
	}
}

// onPermission 应答 session/request_permission。
//
// 提问型请求与普通授权请求都转给用户：宿主 MCP 工具（simplebase / runtime）已由宿主侧
// CommandPolicy 做授权，直接放行；其余请求弹出选项让用户确认。没有交互通道
// （headless / 未配置 OnQuestion）或用户拒绝 / 超时时才拒绝。
func (r *Runner) onPermission(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var req acpsdk.RequestPermissionRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, acpsdk.NewInvalidParams(err.Error())
	}
	if r.cfg.Profile != nil && r.cfg.Profile.IsQuestion(toolCallUpdateFromSDK(req.ToolCall)) {
		return r.answerPermissionQuestion(ctx, req), nil
	}
	if isHostMCPPermission(req) {
		if o, ok := pickPermissionOption(req.Options, true); ok {
			return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeSelected(o.OptionId)}, nil
		}
	}
	if r.cfg.OnQuestion != nil && len(req.Options) > 0 {
		return r.answerPermissionQuestion(ctx, req), nil
	}
	if o, ok := pickPermissionOption(req.Options, false); ok {
		return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeSelected(o.OptionId)}, nil
	}
	return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeCancelled()}, nil
}

// pickPermissionOption 选出放行（allow）或拒绝（reject）选项，优先 once。
func pickPermissionOption(opts []acpsdk.PermissionOption, allow bool) (acpsdk.PermissionOption, bool) {
	once, always := acpsdk.PermissionOptionKindRejectOnce, acpsdk.PermissionOptionKindRejectAlways
	if allow {
		once, always = acpsdk.PermissionOptionKindAllowOnce, acpsdk.PermissionOptionKindAllowAlways
	}
	for _, o := range opts {
		if o.Kind == once {
			return o, true
		}
	}
	for _, o := range opts {
		if o.Kind == always {
			return o, true
		}
	}
	return acpsdk.PermissionOption{}, false
}

// isHostMCPPermission 判断权限请求是否来自宿主自己的 MCP 服务（simplebase / runtime）。
func isHostMCPPermission(req acpsdk.RequestPermissionRequest) bool {
	title, _ := req.ToolCall.Title.Value()
	raw, _ := req.ToolCall.RawInput.Value()
	text := strings.ToLower(title + " " + string(raw))
	for _, name := range []string{"simplebase", "runtime"} {
		if strings.Contains(text, `"server":"`+name+`"`) || strings.Contains(text, "mcp__"+name+"__") ||
			strings.Contains(text, "server: "+name) || strings.Contains(text, name+" mcp") ||
			strings.Contains(text, `"server": "`+name+`"`) {
			return true
		}
	}
	return false
}

func (r *Runner) answerPermissionQuestion(ctx context.Context, req acpsdk.RequestPermissionRequest) any {
	cancelled := acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeCancelled()}
	callID := string(req.ToolCall.ToolCallId)
	if callID == "" {
		callID = fmt.Sprintf("perm-q-%d", r.questionSeq.Add(1))
	}
	title, _ := req.ToolCall.Title.Value()
	rawIn, _ := req.ToolCall.RawInput.Value()
	body := extractQuestionBody(rawIn, title)
	opts := make([]QuestionOption, 0, len(req.Options))
	for _, o := range req.Options {
		opts = append(opts, QuestionOption{ID: string(o.OptionId), Label: o.Name})
	}
	ans, err := r.awaitQuestion(ctx, callID, Question{
		CallID:        callID,
		Title:         title,
		Body:          body,
		Options:       opts,
		AllowFreeText: false,
	})
	if err != nil || ans.Declined || ans.TimedOut {
		return cancelled
	}
	choice := strings.TrimSpace(ans.OptionID)
	if choice == "" {
		choice = strings.TrimSpace(ans.Text)
	}
	for _, o := range req.Options {
		if string(o.OptionId) == choice || strings.EqualFold(o.Name, choice) {
			return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeSelected(o.OptionId)}
		}
	}
	return cancelled
}

// onElicitation 应答 elicitation/create（mode=form）。
func (r *Runner) onElicitation(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var rawProps struct {
		RequestedSchema struct {
			Properties json.RawMessage `json:"properties"`
		} `json:"requestedSchema"`
	}
	_ = json.Unmarshal(params, &rawProps)

	var req acpsdk.CreateElicitationRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, acpsdk.NewInvalidParams(err.Error())
	}
	key := firstJSONKey(rawProps.RequestedSchema.Properties)
	if req.Form == nil || key == "" {
		r.cfg.Warn("acp: elicitation declined (unsupported mode or empty schema)", nil)
		return map[string]any{"action": elicitationActionDecline}, nil
	}
	callID := ""
	if req.Form.Session != nil && req.Form.Session.ToolCallId != nil {
		callID = string(*req.Form.Session.ToolCallId)
	}
	if callID == "" {
		callID = fmt.Sprintf("elicit-%d", r.questionSeq.Add(1))
	}
	q := buildElicitationQuestion(callID, key, req.Form)
	ans, err := r.awaitQuestion(ctx, callID, q)
	switch {
	case errors.Is(err, context.Canceled):
		return map[string]any{"action": elicitationActionCancel}, nil
	case errors.Is(err, ErrQuestionTimeout) || ans.TimedOut:
		return map[string]any{
			"action": elicitationActionDecline,
			"_meta":  map[string]any{"reason": "question_timeout"},
		}, nil
	case err != nil || ans.Declined:
		return map[string]any{"action": elicitationActionDecline}, nil
	}

	var obj map[string]any
	if ans.Text != "" && json.Unmarshal([]byte(ans.Text), &obj) == nil && obj != nil {
		return map[string]any{"action": elicitationActionAccept, "content": obj}, nil
	}
	val := ans.OptionID
	if val == "" {
		val = ans.Text
	}
	return map[string]any{
		"action":  elicitationActionAccept,
		"content": map[string]any{key: val},
	}, nil
}

func buildElicitationQuestion(callID, firstKey string, form *acpsdk.CreateElicitationForm) Question {
	q := Question{
		CallID:        callID,
		Body:          strings.TrimSpace(form.Message),
		AllowFreeText: true,
	}
	if form.RequestedSchema.Title != nil {
		q.Title = *form.RequestedSchema.Title
	}
	if q.Body == "" && form.RequestedSchema.Description != nil {
		q.Body = *form.RequestedSchema.Description
	}
	if prop, ok := form.RequestedSchema.Properties[firstKey]; ok && prop.String != nil {
		if q.Title == "" && prop.String.Title != nil {
			q.Title = *prop.String.Title
		}
		if q.Body == "" && prop.String.Description != nil {
			q.Body = *prop.String.Description
		}
		for _, opt := range prop.String.OneOf {
			q.Options = append(q.Options, QuestionOption{ID: opt.Const, Label: opt.Title})
		}
		if len(q.Options) == 0 {
			for _, v := range prop.String.Enum {
				q.Options = append(q.Options, QuestionOption{ID: v, Label: v})
			}
		}
		if len(q.Options) > 0 {
			q.AllowFreeText = false
		}
	}
	return q
}

func (r *Runner) awaitQuestion(ctx context.Context, callID string, q Question) (Answer, error) {
	if r.cfg.OnQuestion == nil {
		return Answer{Declined: true}, ErrQuestionUnavailable
	}
	qCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	r.mu.Lock()
	inactive := r.closed || r.canceling
	r.mu.Unlock()
	if inactive {
		return Answer{}, context.Canceled
	}

	r.pendingMu.Lock()
	r.pendingQ[callID] = cancel
	r.pendingMu.Unlock()
	defer func() {
		r.pendingMu.Lock()
		delete(r.pendingQ, callID)
		r.pendingMu.Unlock()
	}()

	return r.cfg.OnQuestion(qCtx, q)
}

func (r *Runner) cancelPending() {
	r.pendingMu.Lock()
	pend := r.pendingQ
	r.pendingQ = make(map[string]context.CancelFunc)
	r.pendingMu.Unlock()
	for _, cancel := range pend {
		cancel()
	}
}

func toolCallUpdateFromSDK(u acpsdk.ToolCallUpdate) ToolCallUpdate {
	out := ToolCallUpdate{ToolCallID: string(u.ToolCallId)}
	if v, ok := u.Title.Value(); ok {
		out.Title = v
	}
	if v, ok := u.Kind.Value(); ok {
		out.Kind = string(v)
	}
	if v, ok := u.Status.Value(); ok {
		out.Status = string(v)
	}
	if v, ok := u.RawInput.Value(); ok {
		out.RawInput = v
	}
	if v, ok := u.RawOutput.Value(); ok {
		out.RawOutput = v
	}
	if v, ok := u.Meta.Value(); ok && len(v) > 0 {
		out.Meta = make(map[string]any, len(v))
		for k, raw := range v {
			var decoded any
			if json.Unmarshal(raw, &decoded) == nil {
				out.Meta[k] = decoded
			}
		}
	}
	return out
}

func toSDKMeta(in map[string]any) acpsdk.Meta {
	if len(in) == 0 {
		return nil
	}
	out := make(acpsdk.Meta, len(in))
	for k, v := range in {
		if b, err := json.Marshal(v); err == nil {
			out[k] = b
		}
	}
	return out
}

func extractQuestionBody(raw json.RawMessage, fallback string) string {
	if len(raw) == 0 {
		return fallback
	}
	var obj struct {
		Question string `json:"question"`
		Prompt   string `json:"prompt"`
		Message  string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		for _, s := range []string{obj.Question, obj.Prompt, obj.Message} {
			if strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return fallback
}

// firstJSONKey 按文档顺序读取 JSON 对象的第一个属性键。
func firstJSONKey(raw json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	tok, _ := dec.Token()
	key, _ := tok.(string)
	return key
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

// lookPathOrErr 按子进程自己的 PATH 解析可执行文件，供诊断「找不到二进制」。
func lookPathOrErr(bin string, env []string) string {
	if strings.ContainsRune(bin, '/') {
		return bin
	}
	for _, dir := range strings.Split(envValue(env, "PATH"), ":") {
		if dir == "" {
			continue
		}
		cand := dir + "/" + bin
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return cand
		}
	}
	return "NOT_FOUND_IN_CHILD_PATH"
}

func envValue(env []string, key string) string {
	v, _ := agentcore.EnvValue(env, key)
	return v
}

// envKeys 只返回环境变量名（值可能是密钥，绝不进日志）。
func envKeys(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if i := strings.IndexByte(kv, '='); i > 0 {
			out = append(out, kv[:i])
		}
	}
	sort.Strings(out)
	return out
}
