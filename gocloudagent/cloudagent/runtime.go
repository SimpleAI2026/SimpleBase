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
	// QuestionTimeout 是单次提问等待上限；零值用 DefaultQuestionTimeout（30m）。
	QuestionTimeout time.Duration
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
	OnQuestion  acp.QuestionHandler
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
	Executor  Executor
	Questions QuestionWaiter
	Logger    Logger
	TraceLog  bool
	// Options 是 ACP 运行时参数。
	Options RunOptions
	// RunTimeout 是空闲超时：连续这么久没有模型输出或工具事件才中断。
	RunTimeout time.Duration
	// RunTimeoutMax 是 run 的硬上限：无论有无进展，总时长到点即中断。
	RunTimeoutMax time.Duration

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	clocks  map[string]*idleClock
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

	var runClock *idleClock
	emitWithClock := func(ev Event) {
		if runClock != nil {
			switch ev.Type {
			case EventTypeQuestionRequired:
				runClock.enterWait()
			case EventTypeQuestionResolved:
				runClock.exitWait()
			}
		}
		emit(ev)
	}
	rc := RunContext{RunID: req.RunID, ThreadID: req.ThreadID, Value: req.Context, Emit: emitWithClock}
	runCtx, stopOnce, clock := r.startRunTimeout(ctx, req, rc)
	runClock = clock
	stopRegistered := false
	defer func() {
		if !stopRegistered { // 提前返回（Prepare 失败等）时，清理 defer 尚未注册完整
			stopOnce()
		}
	}()

	clock.touch()
	prep, err := r.prepare(runCtx, req, emitWithClock)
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
		// 生产执行器的 stderr / 内部告警接到本 run 的 tracer：握手失败时
		// codex-acp 只往 stderr 写原因，不接线就完全看不到失败细节。
		executor = acpExecutor{options: r.Options, onStderr: r.stderrSink(req.RunID), warn: r.warnSink(req.RunID), trace: r.traceSink(req.RunID)}
	}
	collector := newCollector(req.RunID, emitWithClock, prep.OnToolCall, clock)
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
		OnQuestion:  r.questionHandler(req, prep, emitWithClock),
	}
	res, promptErr := executor.Run(runCtx, in, collector.emit)
	clock.touch()
	runErr := resolveRunError(promptErr, collector.eventError())
	toolCards, toolCalls, guardrailHit, guardrail := collector.snapshot()
	return finishRun(req, tr, started, runOutcome{
		assistant:    res.Content,
		toolCards:    toolCards,
		calls:        toolCalls,
		usage:        ChatUsage{PromptTokens: res.Usage.PromptTokens, CompletionTokens: res.Usage.CompletionTokens, ReasoningTokens: res.Usage.ReasoningTokens},
		cachedTokens: res.Usage.CachedTokens,
		guardrailHit: guardrailHit,
		guardrail:    guardrail,
		runErr:       runErr,
		runCtx:       runCtx,
		framework:    res.Framework,
		model:        firstNonEmpty(res.Model, prep.Model),
		provider:     prep.Endpoint.Provider,
		llmMode:      prep.Endpoint.Mode,
	})
}

func (r *Runtime) questionHandler(req RunRequest, prep RunPreparation, emit func(Event)) acp.QuestionHandler {
	waiter := prep.Questions
	if waiter == nil {
		waiter = r.Questions
	}
	if req.Headless || prep.Headless || waiter == nil {
		return nil
	}
	qTimeout := prep.QuestionTimeout
	if qTimeout <= 0 {
		qTimeout = r.Options.QuestionTimeout
	}
	return func(qCtx context.Context, q acp.Question) (acp.Answer, error) {
		return AwaitQuestion(qCtx, AskQuestionRequest{
			RunID: req.RunID, CallID: q.CallID, Subject: req.Subject,
			Question: q, Headless: false, Timeout: qTimeout,
			Waiter: waiter, Emit: emit,
		})
	}
}

func resolveRunError(promptErr, evErr error) error {
	if promptErr != nil {
		promptErr = wrapACPError(promptErr)
	}
	// 事件层（EventError / 带错误的 EventEnd）在 Prompt 返回 nil 或非首选错误时接管。
	if evErr != nil && (promptErr == nil || !preferPromptErr(promptErr)) {
		return evErr
	}
	return promptErr
}

// acpExecutor 是 Executor 的生产实现：每次 run 一个 ACP 会话。
type acpExecutor struct {
	options RunOptions
	// onStderr 接收脱敏后的 codex-acp stderr 行；nil 时丢弃。
	onStderr func(line string)
	// warn 接收 ACP 层内部告警（协议错误、超限等）；nil 时丢弃。
	warn func(msg string, err error)
	// trace 接收握手与进程生命周期诊断事件；nil 时丢弃。
	trace func(msg string, kv ...any)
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
		OnQuestion:       in.OnQuestion,
		OnStderr:         e.onStderr,
		Warn:             e.warn,
		Trace:            e.trace,
	})
	defer runner.Close()
	if err := runner.Start(ctx); err != nil {
		if e.warn != nil {
			// 原始错误（含阶段与 stderr 尾巴）只进服务端日志；返回给用户的是映射后的文案。
			e.warn("gocloudagent: acp start failed", err)
		}
		return ExecutorResult{}, wrapACPError(err)
	}
	res, err := runner.Prompt(ctx, in.UserText, emit, in.Guardrails)
	result := ExecutorResult{Content: res.Text, Usage: res.Usage, Framework: runner.Framework(), Model: in.Endpoint.Model}
	if err != nil {
		return result, wrapACPError(err)
	}
	return result, nil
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
	r.storeClock(req.RunID, clock)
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
		r.clearClock(req.RunID)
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
	if parent != "" {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return "", nil, fmt.Errorf("create run workspace root: %w", err)
		}
	}
	root, err := os.MkdirTemp(parent, "simplebase-run-")
	if err != nil {
		return "", nil, fmt.Errorf("create run workspace: %w", err)
	}
	// 一律用绝对路径：MkdirTemp 会原样返回相对的 parent（data_dir 默认 ./data），
	// 而子进程的 cwd 是 work/ 且 HOME/CODEX_HOME/TMPDIR 都从这里派生 —— 相对路径
	// 会让 codex-acp 解析到 work/ 下面不存在的目录并以「配置加载失败」退出。
	abs, absErr := filepath.Abs(root)
	if absErr != nil {
		if err := os.RemoveAll(root); err != nil {
			r.warnSink(runID)("gocloudagent: remove run workspace failed", err)
		}
		return "", nil, fmt.Errorf("resolve run workspace path: %w", absErr)
	}
	root = abs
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

// traceSink 把 ACP 握手 / 进程诊断事件写成 Info 日志（kv 成对，值已脱敏并截断）。
func (r *Runtime) traceSink(runID string) func(string, ...any) {
	return func(msg string, kv ...any) {
		f := []zap.Field{zap.String("run_id", runID)}
		for i := 0; i+1 < len(kv); i += 2 {
			k, _ := kv[i].(string)
			if k == "" {
				continue
			}
			switch v := kv[i+1].(type) {
			case string:
				f = append(f, zap.String(k, agentcore.Truncate(agentcore.RedactSecrets(v), 2000)))
			case int:
				f = append(f, zap.Int(k, v))
			case int64:
				f = append(f, zap.Int64(k, v))
			case bool:
				f = append(f, zap.Bool(k, v))
			default:
				f = append(f, zap.String(k, agentcore.Truncate(agentcore.RedactSecrets(fmt.Sprint(v)), 2000)))
			}
		}
		r.trace().Meta(msg, f...)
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
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrQuestionTimeout) || errors.Is(err, ErrQuestionUnavailable) {
		return nil
	}
	// 已经映射过的错误（acpExecutor.Run 内部先映射一次）原样返回，
	// 否则下面的字符串兜底会把「握手失败 (阶段): 原因」覆盖成笼统文案。
	var mapped *RunError
	if errors.As(err, &mapped) {
		return err
	}
	// 握手 / 建会话阶段的失败（含超时）：走类型而不是字符串匹配，
	// 且必须早于 DeadlineExceeded 判断（握手超时不是模型 llm_timeout）。
	var he *acp.HandshakeError
	if errors.As(err, &he) {
		// 带上阶段与脱敏后的原因：否则用户只看到「握手失败」，
		// 无法判断是二进制缺失、配置被拒还是模型出口连不上。
		return &RunError{Code: "acp_handshake_failed", Message: handshakeMessage(he), Retryable: true}
	}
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
	msg := err.Error()
	if strings.Contains(msg, "initialize") || strings.Contains(msg, "session/new") ||
		strings.Contains(msg, "session/resume") || strings.Contains(msg, "session/load") {
		return &RunError{Code: "acp_handshake_failed", Message: "Agent 握手失败，请检查 codex-acp 是否可用", Retryable: true}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if strings.Contains(msg, "start agent") {
		return &RunError{Code: "acp_unavailable", Message: "Agent 运行时不可用"}
	}
	return err
}

// handshakeMessage 把握手错误翻译成可读文案：阶段 + 脱敏原因（有界）。
// 原因里可能出现 base_url 与上游状态码，密钥由 RedactSecrets 剔除。
func handshakeMessage(e *acp.HandshakeError) string {
	const head = "Agent 握手失败"
	if e == nil {
		return head
	}
	reason := ""
	if e.Err != nil {
		reason = agentcore.RedactSecrets(e.Err.Error())
	}
	reason = agentcore.Truncate(reason, 300)
	if e.Stage == "" {
		return head + ": " + reason
	}
	if reason == "" {
		return head + " (" + e.Stage + ")"
	}
	return head + " (" + e.Stage + "): " + reason
}

// preferPromptErr 报告 Prompt 返回的错误是否已足够具体、应优先于事件层错误：
// 取消 / 超时与已映射的 *RunError 保留；未识别的协议错误让更具体的事件分类胜出。
func preferPromptErr(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var re *RunError
	return errors.As(err, &re)
}

// acpEventError 把 ACP 事件层的终止错误归一化成产品已登记的错误码。
// 适配器自定义码（如 agent_error）不直接透出，统一落 llm_upstream_error 并保留脱敏原因。
func acpEventError(code, message string) error {
	switch strings.TrimSpace(code) {
	case "llm_unauthorized", "llm_auth_failed":
		return wrapACPError(&acp.RunError{Code: "llm_unauthorized", Message: message})
	case "llm_provider_incompatible":
		return wrapACPError(&acp.RunError{Code: "llm_provider_incompatible", Message: message})
	case "subprocess_exit":
		return wrapACPError(&acp.RunError{Code: "subprocess_exit", Message: message})
	case "queue_overflow":
		return wrapACPError(&acp.RunError{Code: "queue_overflow", Message: message})
	case "acp_handshake_failed":
		return &RunError{Code: "acp_handshake_failed", Message: "Agent 握手失败，请检查 codex-acp 是否可用", Retryable: true}
	default:
		msg := strings.TrimSpace(agentcore.RedactSecrets(message))
		if msg == "" {
			msg = "模型服务暂时不可用"
		}
		return &RunError{Code: "llm_upstream_error", Message: msg, Retryable: true, Resumable: true}
	}
}

// collector 累积一次 run 的工具卡片并转发事件。
type collector struct {
	runID        string
	emitFn       func(Event)
	onTool       func(string)
	clock        *idleClock
	mu           sync.Mutex
	cards        []map[string]any
	byID         map[string]map[string]any
	guardrailHit bool
	guardrail    guardrailState
	eventErr     error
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
		c.mu.Lock()
		c.cards = append(c.cards, card)
		c.byID[ev.CallID] = card
		c.mu.Unlock()
		c.emitFn(Event{
			Type: "tool_call", CallID: ev.CallID, Name: ev.Name, Arguments: ev.Arguments,
			ParentCallID: ev.ParentCallID, RunID: c.runID,
		})
	case acp.EventToolResult:
		c.mu.Lock()
		if card, ok := c.byID[ev.CallID]; ok {
			card["content"] = ev.Content
			card["is_error"] = ev.IsError
		}
		c.mu.Unlock()
		c.emitFn(Event{
			Type: "tool_result", CallID: ev.CallID, Name: ev.Name, Content: ev.Content,
			ParentCallID: ev.ParentCallID, IsError: ev.IsError, Truncated: ev.Truncated,
			DurationMS: ev.DurationMS, Diffs: diffBlocks(ev.Diffs), RunID: c.runID,
		})
	case acp.EventToolProgress:
		c.emitFn(Event{Type: "tool_progress", CallID: ev.CallID, Name: ev.Name,
			ParentCallID: ev.ParentCallID, ElapsedMS: ev.ElapsedMS, RunID: c.runID})
	case acp.EventGuardrail:
		c.mu.Lock()
		if ev.GuardrailKind == "pause" {
			c.guardrailHit = true
		}
		c.guardrail = guardrailState{kind: ev.GuardrailKind, tool: ev.GuardrailTool, count: ev.GuardrailCount}
		c.mu.Unlock()
		c.emitFn(Event{
			Type: "guardrail_warning", GuardrailKind: ev.GuardrailKind, GuardrailCount: ev.GuardrailCount,
			GuardrailTool: ev.GuardrailTool, CallID: ev.CallID, Name: ev.Name, Message: ev.Message,
			RunID: c.runID,
		})
	case acp.EventError:
		c.recordEventError(ev.Code, ev.Message)
		c.emitFn(Event{Type: "error", Code: ev.Code, Message: agentcore.RedactSecrets(ev.Message), RunID: c.runID})
	case acp.EventEnd:
		if ev.Reason == "error" {
			c.recordEventError(ev.Code, "")
		}
		c.emitFn(Event{Type: "end", Reason: ev.Reason, Code: ev.Code, RunID: c.runID})
	}
}

// recordEventError 记录第一条终止性事件错误（EventError 优先于后续 EventEnd）。
func (c *collector) recordEventError(code, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.eventErr != nil {
		return
	}
	c.eventErr = acpEventError(code, message)
}

// eventError 返回事件层记录的终止错误（没有则为 nil）。
func (c *collector) eventError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.eventErr
}

// guardrailState 是本轮护栏事件的可归因元数据（不含工具入参）。
type guardrailState struct {
	kind  string
	tool  string
	count int
}

// snapshot 返回当前工具卡片、工具调用数、护栏暂停标记与最近一次护栏元数据（并发安全）。
func (c *collector) snapshot() ([]map[string]any, int, bool, guardrailState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cards := append([]map[string]any(nil), c.cards...)
	return cards, len(c.byID), c.guardrailHit, c.guardrail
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
	calls        int
	usage        ChatUsage
	cachedTokens int
	guardrailHit bool
	guardrail    guardrailState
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
		ToolCalls:        out.calls,
		Reason:           "stop",
		Framework:        out.framework,
		Model:            out.model,
		Provider:         out.provider,
		LLMMode:          out.llmMode,
		GuardrailKind:    out.guardrail.kind,
		GuardrailTool:    out.guardrail.tool,
		GuardrailCount:   out.guardrail.count,
	}
	var err error
	switch {
	case out.guardrailHit:
		result.Reason = "guardrail"
		err = &RunError{Code: "guardrail_paused", Message: guardrailPausedMessage(out.guardrail)}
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

// guardrailPausedMessage 拼出带工具名与次数的结构化诊断；缺字段时保留固定前缀。
func guardrailPausedMessage(g guardrailState) string {
	const base = "连续重复调用触发护栏，本轮已中止"
	if g.tool == "" || g.count <= 0 {
		return base
	}
	return fmt.Sprintf("%s：重复调用 `%s` %d 次", base, g.tool, g.count)
}
