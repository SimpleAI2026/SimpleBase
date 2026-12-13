// 文件说明：runtime.go — cloudagent 门面：一次 run 的准备、ACP 会话驱动、事件映射与收尾
//
// 用法
//
//	r := &cloudagent.Runtime{Provider: p, Options: RunOptions{Command: "codex-acp"}, Logger: logger}
//	res, err := r.StartRun(ctx, req, emit)   // req 描述助手、会话、用户输入
//
// 调用架构
//
//	[上游] internal/agentbridge, internal/agentrun
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cloudagent/runtime.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（唯一执行内核）、gocloudagent/agentcore
//	[同包] ports.go, run_types.go, runclock.go, runthread.go, trace.go
//
// 主要符号
//
//	type Runtime struct{…}
//	type RunOptions struct{…}
//	(r *Runtime) StartRun(ctx, req, emit) (RunResult, error)
//	(r *Runtime) Capabilities() (bool, string)
//	(r *Runtime) ActiveAgents() int
//	(r *Runtime) ActiveAgentPIDs() []int
//	(r *Runtime) prepare(ctx, req, emit) (RunPreparation, error)
//	(r *Runtime) workRoot(runID, override) (string, func(), error)
//	(r *Runtime) buildEnv(prep) []string
//	type collector struct{…}
//
// 与旧实现的差异（一次性替换，无兼容分支）：
//   - 执行循环不再由本包实现，全部交给 acp.Runner（codex-acp 内部完成多轮工具调用）；
//   - 密钥只进子进程环境：本包不读、不记、不落盘；
//   - 每 run 一个隔离工作区，结束整目录删除。

package cloudagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// ErrACPDisabled 表示本实例未启用 ACP 运行时（agent.acp.enabled=false）。
var ErrACPDisabled = errors.New("cloud agent: acp runtime disabled")

// RunOptions 是 Runtime 的静态配置（由宿主装配时提供）。
type RunOptions struct {
	// Command 是 ACP Agent 可执行文件（默认 codex-acp）。
	Command string
	// CodexPath 是注入子进程的 CODEX_PATH。
	CodexPath string
	// HandshakeTimeout 是 initialize 超时。
	HandshakeTimeout time.Duration
	// CloseGrace 是取消后强杀前的宽限。
	CloseGrace time.Duration
	// SandboxMode 是 Codex 沙盒档位。
	SandboxMode string
	// WorkspaceRoot 是每 run 工作区的父目录；空则用系统临时目录。
	WorkspaceRoot string
	// Wrapper 是可选的可执行包裹器（如沙盒 host）。
	Wrapper []string
}

// Executor 是一次 run 的执行器（真实实现是 acp.Runner 的封装）。
//
// 抽出该端口只为可测性：关停 / 取消语义的回归用例注入阻塞桩，
// 无需外部二进制；生产装配永远使用 ACP 实现。
type Executor interface {
	// Run 执行一轮，emit 收统一事件；返回正文、用量与错误。
	Run(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error)
}

// ExecutorInput 是执行器入参。
type ExecutorInput struct {
	RunID       string
	UserText    string
	Instruction string
	WorkDir     string
	// CodexHome / TmpDir 是本轮工作区的配置与临时目录（与 WorkDir 同级）。
	CodexHome   string
	TmpDir      string
	Env         []string
	Wrapper     []string
	Endpoint    ModelEndpoint
	MCPServers  []MCPServer
	SandboxMode string
	Headless    bool
	Guardrails  GuardrailLimits
}

// ExecutorResult 是执行器结果。
type ExecutorResult struct {
	Content   string
	Usage     acp.Usage
	Framework string
	// Model 是本轮实际使用的模型名。
	Model string
}

// Runtime 是云助手的执行门面。
type Runtime struct {
	Provider RunProvider
	// Executor 为空时用 ACP 实现（acpExecutor）。
	Executor Executor
	Logger   Logger
	TraceLog bool
	// Options 是 ACP 运行时参数。
	Options RunOptions
	// RunTimeout 是空闲超时：连续这么久没有模型输出或工具事件才中断。
	RunTimeout time.Duration
	// RunTimeoutMax 是 run 的硬上限：无论有无进展，总时长到点即中断。
	RunTimeoutMax time.Duration

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	threads map[string]string
}

// StartRun 执行一次 run。
func (r *Runtime) StartRun(ctx context.Context, req RunRequest, emit func(Event)) (RunResult, error) {
	if emit == nil {
		emit = func(Event) {}
	}
	if err := r.claimThread(req.ThreadID, req.RunID); err != nil {
		return RunResult{}, err
	}
	defer r.releaseThread(req.ThreadID, req.RunID)
	started := time.Now()

	rc := RunContext{RunID: req.RunID, ThreadID: req.ThreadID, Value: req.Context, Emit: emit}
	runCtx, stopOnce, clock := r.startRunTimeout(ctx, req, rc)
	stopRegistered := false
	defer func() {
		if !stopRegistered { // 提前返回（Prepare 失败等）时，清理 defer 尚未注册完整
			stopOnce()
		}
	}()

	clock.touch()
	prep, err := r.prepare(runCtx, req, emit)
	if prep.Cleanup != nil {
		defer prep.Cleanup()
	}
	if err != nil {
		return RunResult{}, normalizeRunErr(runCtx, err)
	}
	stopRegistered = true
	defer stopOnce()

	if len(prep.Notes) > 0 {
		prep.Instruction += "\n\nTool status:\n- " + strings.Join(prep.Notes, "\n- ")
	}

	tr := r.trace()
	tr.Meta("gocloudagent: run start",
		zap.String("run_id", req.RunID),
		zap.String("thread", req.ThreadID),
		zap.String("agent", req.Agent.ID),
		zap.String("module", req.Agent.Module),
		zap.String("model", prep.Model),
		zap.String("mode", prep.Endpoint.Mode),
		zap.Bool("stream", req.Stream),
		zap.Bool("headless", req.Headless),
		zap.Int("history", len(req.History)),
		zap.String("user", HashSummary(req.UserText)),
		zap.String("instruction", HashSummary(prep.Instruction)),
	)
	tr.Payload("gocloudagent: instruction", "instruction", prep.Instruction)
	tr.Payload("gocloudagent: user text", "text", req.UserText)

	work, cleanup, err := r.workRoot(req.RunID, prep.WorkRoot)
	if err != nil {
		return RunResult{}, normalizeRunErr(runCtx, err)
	}
	defer cleanup()

	executor := r.Executor
	if executor == nil {
		executor = acpExecutor{options: r.Options}
	}
	collector := newCollector(req.RunID, emit, prep.OnToolCall, clock)
	in := ExecutorInput{
		RunID:       req.RunID,
		UserText:    agentcore.Truncate(req.UserText, maxUserChars),
		Instruction: prep.Instruction,
		WorkDir:     work,
		CodexHome:   workspaceLayout(work).codexHome,
		TmpDir:      workspaceLayout(work).tmpDir,
		Env:         r.buildEnv(prep),
		Wrapper:     r.Options.Wrapper,
		Endpoint:    prep.Endpoint,
		MCPServers:  prep.MCPServers,
		SandboxMode: firstNonEmpty(prep.SandboxMode, r.Options.SandboxMode, "workspace-write"),
		Headless:    req.Headless,
		Guardrails:  prep.Guardrails,
	}
	res, promptErr := executor.Run(runCtx, in, collector.emit)
	clock.touch()

	out := runOutcome{
		assistant: res.Content,
		toolCards: collector.cards,
		calls:     collector.byID,
		usage: ChatUsage{
			PromptTokens:     res.Usage.PromptTokens,
			CompletionTokens: res.Usage.CompletionTokens,
			ReasoningTokens:  res.Usage.ReasoningTokens,
		},
		cachedTokens: res.Usage.CachedTokens,
		guardrailHit: collector.guardrailHit,
		runErr:       promptErr,
		runCtx:       runCtx,
		framework:    res.Framework,
		model:        firstNonEmpty(res.Model, prep.Model),
		provider:     prep.Endpoint.Provider,
		llmMode:      prep.Endpoint.Mode,
	}
	return finishRun(req, tr, started, out)
}

// acpExecutor 是 Executor 的生产实现：每次 run 一个 ACP 会话。
type acpExecutor struct {
	options RunOptions
}

// Run 拉起 codex-acp，驱动一轮 prompt 并回收子进程。
func (e acpExecutor) Run(ctx context.Context, in ExecutorInput, emit acp.EmitFunc) (ExecutorResult, error) {
	profile := acp.NewCodexProfile(acp.CodexConfig{
		Command:        e.options.Command,
		Model:          in.Endpoint.Model,
		BaseURL:        in.Endpoint.BaseURL,
		EnvKey:         in.Endpoint.EnvKey,
		Instructions:   in.Instruction,
		SandboxMode:    in.SandboxMode,
		ApprovalPolicy: approvalPolicyFor(in.Headless),
		MCPServers:     in.MCPServers,
		WorkRoot:       in.WorkDir,
		CodexHome:      in.CodexHome,
		TmpDir:         in.TmpDir,
	})
	runner := acp.NewRunner(acp.RunnerConfig{
		Profile:          profile,
		WorkDir:          in.WorkDir,
		Env:              in.Env,
		Wrapper:          in.Wrapper,
		HandshakeTimeout: e.options.HandshakeTimeout,
		CloseGrace:       e.options.CloseGrace,
	})
	defer runner.Close()
	if err := runner.Start(ctx); err != nil {
		return ExecutorResult{}, wrapACPError(err)
	}
	res, err := runner.Prompt(ctx, in.UserText, emit, in.Guardrails)
	return ExecutorResult{Content: res.Text, Usage: res.Usage, Framework: runner.Framework(), Model: in.Endpoint.Model}, err
}

// startRunTimeout 建立 run 的空闲 + 硬上限计时，并登记取消入口。
func (r *Runtime) startRunTimeout(ctx context.Context, req RunRequest, rc RunContext) (context.Context, func(), *idleClock) {
	idle := r.RunTimeout
	if idle <= 0 {
		idle = defaultRunIdleTimeout
	}
	hard := r.RunTimeoutMax
	if hard < idle {
		hard = idle
	}
	// 硬上限用真正的 deadline：到期时 ctx.Err() 是 DeadlineExceeded，工具与技能里的
	// 「被 run 时限打断」判定保持原样。空闲超时走 cancel cause，靠 context.Cause 区分。
	hardCtx, hardCancel := context.WithTimeout(ctx, hard)
	runCtx, idleCancel := context.WithCancelCause(hardCtx)
	clock := newIdleClock(idle, hard, func() { idleCancel(errRunIdle) })
	r.storeCancel(req.RunID, func() {
		clock.stop()
		idleCancel(nil)
		hardCancel()
	})
	runCtx = withRunContext(runCtx, rc)
	return runCtx, func() {
		clock.stop()
		idleCancel(nil)
		hardCancel()
		r.clearCancel(req.RunID)
	}, clock
}

// ActiveAgents 返回尚未回收的 ACP 子进程数（停机残留告警用）。
func (r *Runtime) ActiveAgents() int { return acp.LiveAgents() }

// ActiveAgentPIDs 返回尚未回收的 ACP 子进程 pid（升序）。
func (r *Runtime) ActiveAgentPIDs() []int { return acp.LiveAgentPIDs() }

// Capabilities 报告 ACP 运行时是否可用（二进制存在）。
func (r *Runtime) Capabilities() (bool, string) {
	if r == nil {
		return false, "runtime not configured"
	}
	cmd := firstNonEmpty(r.Options.Command, "codex-acp")
	if _, err := exec.LookPath(cmd); err != nil {
		return false, "acp agent binary not found: " + cmd
	}
	return true, ""
}

func (r *Runtime) prepare(ctx context.Context, req RunRequest, emit func(Event)) (RunPreparation, error) {
	prep := RunPreparation{
		Model:       req.Agent.ModelOverride,
		ModelScope:  req.Agent.ID,
		Instruction: req.Agent.SystemPrompt,
	}
	var err error
	if r.Provider != nil {
		prep, err = r.Provider.Prepare(ctx, req, emit)
	}
	prep.Instruction = AssembleInstruction(req.Instruction, prep.Instruction)
	if prep.Model == "" {
		prep.Model = prep.Endpoint.Model
	}
	if prep.ModelScope == "" {
		prep.ModelScope = req.Agent.ID
	}
	if err != nil {
		return prep, err
	}
	// 模型出口由宿主解析；缺失时在建子进程之前就失败，不留半截 run。
	if prep.Endpoint.BaseURL == "" {
		return prep, &RunError{Code: "llm_not_configured", Message: "项目模型未配置"}
	}
	if prep.Endpoint.EnvKey == "" {
		prep.Endpoint.EnvKey = "OPENAI_API_KEY"
	}
	return prep, nil
}

// runWorkspace 是本轮工作区的目录布局（design D6）：
// <root>/work（Codex cwd，唯一可写）、<root>/codex_home（CODEX_HOME）、<root>/tmp。
type runWorkspace struct {
	work      string
	codexHome string
	tmpDir    string
}

// workspaceLayout 由 work 目录反推同级的 codex_home 与 tmp（workRoot 恒定创建 <root>/work）。
func workspaceLayout(work string) runWorkspace {
	root := filepath.Dir(work)
	return runWorkspace{work: work, codexHome: filepath.Join(root, "codex_home"), tmpDir: filepath.Join(root, "tmp")}
}

// workRoot 创建本轮隔离工作区：work/（Codex cwd，唯一可写）+ codex_home/ + tmp/。
// 三者同级，配置与临时文件不落进工作区；整目录在 run 结束时删除。
func (r *Runtime) workRoot(runID, override string) (string, func(), error) {
	parent := firstNonEmpty(override, r.Options.WorkspaceRoot)
	root, err := os.MkdirTemp(parent, "simplebase-run-")
	if err != nil {
		return "", nil, fmt.Errorf("create run workspace: %w", err)
	}
	cleanup := func() {
		if err := os.RemoveAll(root); err != nil {
			r.warnSink(runID)("gocloudagent: remove run workspace failed", err)
		}
	}
	work := filepath.Join(root, "work")
	layout := workspaceLayout(work)
	for _, dir := range []string{layout.work, layout.codexHome, layout.tmpDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("create run workspace: %w", err)
		}
	}
	return work, cleanup, nil
}

// buildEnv 按白名单重建子进程环境：只留 PATH / LANG / TZ，加模型出口与密钥。
//
// 显式不继承任何 SIMPLEBASE_*、AWS/S3、*_TOKEN / *_SECRET：即使宿主被注入这类
// 变量，Agent 子进程也读不到。
func (r *Runtime) buildEnv(prep RunPreparation) []string {
	env := []string{"PATH=" + os.Getenv("PATH")}
	if lang := os.Getenv("LANG"); lang != "" {
		env = append(env, "LANG="+lang)
	}
	if tz := os.Getenv("TZ"); tz != "" {
		env = append(env, "TZ="+tz)
	}
	env = append(env, "CODEX_PATH="+firstNonEmpty(r.Options.CodexPath, "codex"))
	env = append(env, prep.ModelEnv...)
	env = append(env, prep.SecretEnv...)
	return env
}

// stderrSink 返回 stderr 行接收器：只记 warn，内容已由 acp 层脱敏。
func (r *Runtime) stderrSink(runID string) func(string) {
	return func(line string) {
		r.trace().Warn("gocloudagent: agent stderr",
			zap.String("run_id", runID), zap.String("line", agentcore.Truncate(line, 2000)))
	}
}

func (r *Runtime) warnSink(runID string) func(string, error) {
	return func(msg string, err error) {
		f := []zap.Field{zap.String("run_id", runID)}
		if err != nil {
			f = append(f, zap.String("error", agentcore.RedactSecrets(err.Error())))
		}
		r.trace().Warn(msg, f...)
	}
}

// approvalPolicyFor 决定 Codex 的审批策略：headless 无人可答，一律 never。
func approvalPolicyFor(headless bool) string {
	if headless {
		return "never"
	}
	return "on-request"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// wrapACPError 把 acp 的错误映射成 cloudagent 的稳定错误码。
func wrapACPError(err error) error {
	var ae *acp.RunError
	if errors.As(err, &ae) {
		switch ae.Code {
		case "subprocess_exit":
			return &RunError{Code: "subprocess_exit", Message: "Agent 进程异常退出", Retryable: true, Resumable: true}
		case "queue_overflow":
			return &RunError{Code: "queue_overflow", Message: "Agent 输出过载，本轮已中断", Retryable: true, Resumable: true}
		case "llm_unauthorized":
			return &RunError{Code: "llm_auth_failed", Message: "模型凭据无效或已过期"}
		case "llm_provider_incompatible":
			return &RunError{Code: "llm_provider_incompatible", Message: "供应商不支持 Responses API，请把 agent.acp.llm_mode 设为 gateway"}
		}
		return &RunError{Code: ae.Code, Message: agentcore.RedactSecrets(ae.Message), Retryable: true, Resumable: true}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if strings.Contains(err.Error(), "initialize") {
		return &RunError{Code: "acp_handshake_failed", Message: "Agent 握手失败，请检查 codex-acp 是否可用", Retryable: true}
	}
	if strings.Contains(err.Error(), "start agent") {
		return &RunError{Code: "acp_unavailable", Message: "Agent 运行时不可用"}
	}
	return err
}

// collector 累积一次 run 的工具卡片并转发事件。
type collector struct {
	runID        string
	emitFn       func(Event)
	onTool       func(string)
	clock        *idleClock
	cards        []map[string]any
	byID         map[string]map[string]any
	guardrailHit bool
}

func newCollector(runID string, emit func(Event), onTool func(string), clock *idleClock) *collector {
	return &collector{runID: runID, emitFn: emit, onTool: onTool, clock: clock, byID: map[string]map[string]any{}}
}

// emit 把 ACP 事件映射成 cloudagent.Event 并下发。
func (c *collector) emit(ev acp.Event) {
	if c.clock != nil {
		c.clock.touch()
	}
	switch ev.Type {
	case acp.EventToken:
		c.emitFn(Event{Type: "token", Content: ev.Content, RunID: c.runID})
	case acp.EventThinking:
		c.emitFn(Event{Type: "thinking", Content: ev.Content, RunID: c.runID})
	case acp.EventToolCall:
		if c.onTool != nil {
			c.onTool(ev.CallID)
		}
		card := map[string]any{"call_id": ev.CallID, "name": ev.Name, "arguments": ev.Arguments}
		if ev.ParentCallID != "" {
			card["parent_call_id"] = ev.ParentCallID
		}
		c.cards = append(c.cards, card)
		c.byID[ev.CallID] = card
		c.emitFn(Event{
			Type: "tool_call", CallID: ev.CallID, Name: ev.Name, Arguments: ev.Arguments,
			ParentCallID: ev.ParentCallID, RunID: c.runID,
		})
	case acp.EventToolResult:
		if card, ok := c.byID[ev.CallID]; ok {
			card["content"] = ev.Content
			card["is_error"] = ev.IsError
		}
		c.emitFn(Event{
			Type: "tool_result", CallID: ev.CallID, Name: ev.Name, Content: ev.Content,
			ParentCallID: ev.ParentCallID, IsError: ev.IsError, Truncated: ev.Truncated,
			DurationMS: ev.DurationMS, Diffs: diffBlocks(ev.Diffs), RunID: c.runID,
		})
	case acp.EventToolProgress:
		c.emitFn(Event{Type: "tool_progress", CallID: ev.CallID, Name: ev.Name,
			ParentCallID: ev.ParentCallID, ElapsedMS: ev.ElapsedMS, RunID: c.runID})
	case acp.EventGuardrail:
		if ev.GuardrailKind == "pause" {
			c.guardrailHit = true
		}
		c.emitFn(Event{
			Type: "guardrail_warning", GuardrailKind: ev.GuardrailKind, GuardrailCount: ev.GuardrailCount,
			GuardrailTool: ev.GuardrailTool, CallID: ev.CallID, Name: ev.Name, Message: ev.Message,
			RunID: c.runID,
		})
	case acp.EventError:
		c.emitFn(Event{Type: "error", Code: ev.Code, Message: agentcore.RedactSecrets(ev.Message), RunID: c.runID})
	case acp.EventEnd:
		c.emitFn(Event{Type: "end", Reason: ev.Reason, Code: ev.Code, RunID: c.runID})
	}
}

func diffBlocks(in []acp.Diff) []DiffBlock {
	if len(in) == 0 {
		return nil
	}
	out := make([]DiffBlock, 0, len(in))
	for _, d := range in {
		out = append(out, DiffBlock{Path: d.Path, Kind: d.Kind, Patch: d.Patch})
	}
	return out
}

type runOutcome struct {
	assistant    string
	toolCards    []map[string]any
	calls        map[string]map[string]any
	usage        ChatUsage
	cachedTokens int
	guardrailHit bool
	runErr       error
	runCtx       context.Context
	framework    string
	model        string
	provider     string
	llmMode      string
}

// finishRun 汇总结果与错误分类（顺序：护栏 → 超时 → 取消 → 其他）。
func finishRun(req RunRequest, tr Tracer, started time.Time, out runOutcome) (RunResult, error) {
	toolJSON := "[]"
	if len(out.toolCards) > 0 {
		body, _ := json.Marshal(out.toolCards)
		toolJSON = string(body)
	}
	result := RunResult{
		Content:          out.assistant,
		ToolCallsJSON:    toolJSON,
		DurationMS:       time.Since(started).Milliseconds(),
		PromptTokens:     out.usage.PromptTokens,
		CompletionTokens: out.usage.CompletionTokens,
		ReasoningTokens:  out.usage.ReasoningTokens,
		CachedTokens:     out.cachedTokens,
		ToolCalls:        len(out.calls),
		Reason:           "stop",
		Framework:        out.framework,
		Model:            out.model,
		Provider:         out.provider,
		LLMMode:          out.llmMode,
	}
	var err error
	switch {
	case out.guardrailHit:
		result.Reason = "guardrail"
		err = &RunError{Code: "guardrail_paused", Message: "连续重复调用触发护栏，本轮已中止"}
	case runTimedOut(out.runCtx):
		result.Reason = "timeout"
		err = &RunError{Code: RunErrorCodeRunTimeout, Message: "任务运行超时", Retryable: true, Resumable: true}
	case errors.Is(out.runErr, context.DeadlineExceeded):
		result.Reason, err = "timeout", out.runErr
	case errors.Is(out.runErr, context.Canceled) || errors.Is(out.runCtx.Err(), context.Canceled):
		result.Reason, err = "canceled", context.Canceled
	case out.runErr != nil:
		result.Reason, err = "error", out.runErr
	}
	tr.finish(req, result)
	return result, err
}
