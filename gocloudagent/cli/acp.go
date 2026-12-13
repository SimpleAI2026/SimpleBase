// 文件说明：acp.go — CLI 的执行内核封装：把一次本地会话接到 acp.Runner（codex-acp 子进程）
//
// 用法
//
//	s := newACPSession(acpOptions{Config: cfg, WorkDir: dir, ProcessEnv: env})
//	if err := s.Start(ctx); err != nil { … }
//	res, err := s.Prompt(ctx, "你好", emit)   // emit 收 acp.Event
//	_ = s.Close()
//
// 调用架构
//
//	[上游] gocloudagent/cli（command.go / repl.go / group_runner.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/acp.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（唯一执行内核）、gocloudagent/agentcore
//	[同包] config.go, render.go, plan_mcp.go, mcpservers.go
//	[关键引用] acp.Runner ← cloudagent/runtime.go（云端同款接线）
//
// 主要符号
//
//	type acpOptions struct{…}
//	type acpSession struct{…}
//	func newACPSession(opts acpOptions) *acpSession
//	func (s *acpSession) Start(ctx context.Context) error
//	func (s *acpSession) Prompt(ctx context.Context, text string, emit acp.EmitFunc) (acp.PromptResult, error)
//	func (s *acpSession) SessionID() string
//	func (s *acpSession) Close() error
//
// 边界：CLI 不实现任何模型循环、工具调度、压缩或重复调用检测——这些都在
// codex-acp 子进程里；护栏阈值沿用 acp.GuardLimits。

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// errNoWorkDir 表示没有确定会话工作目录。
var errNoWorkDir = errors.New("cli: session workspace is not configured")

// acpOptions 是一次 ACP 会话的构造参数。
type acpOptions struct {
	// Config 是 CLI 配置（模型出口、护栏阈值、codex 档位）。
	Config Config
	// WorkDir 是会话工作目录（codex 的 cwd）。
	WorkDir string
	// ProcessEnv 是宿主进程环境（取 PATH / LANG / TZ 与凭据）。
	ProcessEnv []string
	// Env 是额外注入子进程的环境（测试用脚本化 fake agent）。
	Env []string
	// MCPServers 是注入会话的 MCP Server（本地规划工具组 + 外部 Server）。
	MCPServers []acp.MCPServer
	// Instructions 是附加给 Agent 的指令（覆盖配置里的 instructions）。
	Instructions string
	// Model 覆盖配置里的模型名。
	Model string
	// ResumeID 非空时恢复该 ACP 会话。
	ResumeID string
	// OnStderr 接收脱敏后的子进程 stderr 行。
	OnStderr func(string)
}

// acpSession 封装 acp.Runner：CLI 只负责「发一轮 prompt、收事件」。
type acpSession struct {
	opts   acpOptions
	runner *acp.Runner
}

// newACPSession 构造一个尚未启动的 ACP 会话。
func newACPSession(opts acpOptions) *acpSession { return &acpSession{opts: opts} }

// Start 派发 codex-acp 子进程并完成握手与会话建立。
func (s *acpSession) Start(ctx context.Context) error {
	if err := ensureWorkDir(s.opts.WorkDir); err != nil {
		return err
	}
	model := s.opts.Model
	if model == "" {
		model = s.opts.Config.Model
	}
	instructions := s.opts.Instructions
	if instructions == "" {
		instructions = s.opts.Config.Instructions
	}
	profile := acp.NewCodexProfile(acp.CodexConfig{
		Command:        s.opts.Config.ACPCommand(),
		Model:          model,
		BaseURL:        s.opts.Config.BaseURL,
		EnvKey:         s.opts.Config.EnvKey(),
		Instructions:   instructions,
		SandboxMode:    s.opts.Config.Sandbox(),
		ApprovalPolicy: s.opts.Config.Approval(),
		MCPServers:     s.opts.MCPServers,
		WorkRoot:       s.opts.WorkDir,
	})
	runner := acp.NewRunner(acp.RunnerConfig{
		Profile:         profile,
		WorkDir:         s.opts.WorkDir,
		Env:             s.agentEnv(),
		ResumeSessionID: s.opts.ResumeID,
		OnStderr:        s.opts.OnStderr,
	})
	s.runner = runner
	if err := runner.Start(ctx); err != nil {
		_ = runner.Close()
		return errors.New(describeStartError(err, s.opts.Config.ACPCommand()))
	}
	return nil
}

// describeStartError 把「起不来子进程」翻译成可读提示；其余错误脱敏后原样返回。
func describeStartError(err error, command string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "start agent") || strings.Contains(msg, "executable file not found") {
		return "cannot start the ACP agent binary " + command + " (is codex-acp installed and on PATH?)"
	}
	return agentcore.RedactSecrets(msg)
}

// Prompt 发一轮用户消息；emit 收统一事件。
func (s *acpSession) Prompt(ctx context.Context, text string, emit acp.EmitFunc) (acp.PromptResult, error) {
	if s.runner == nil {
		return acp.PromptResult{}, acp.ErrNotStarted
	}
	if emit == nil {
		emit = func(acp.Event) {}
	}
	return s.runner.Prompt(ctx, text, emit, s.opts.Config.GuardLimits())
}

// SessionID 返回 ACP 会话 id（写进会话文件供 /resume 恢复）。
func (s *acpSession) SessionID() string {
	if s.runner == nil {
		return ""
	}
	return s.runner.SessionID()
}

// Close 关闭会话并回收子进程。
func (s *acpSession) Close() error {
	if s.runner == nil {
		return nil
	}
	return s.runner.Close()
}

// agentEnv 按白名单重建子进程环境：PATH / LANG / TZ / CODEX_PATH + 凭据。
//
// 显式不继承任何 GOCLOUDAGENT_* / SIMPLEBASE_* / *_TOKEN / *_SECRET：子进程
// 只拿到自己需要的凭据变量。凭据值只出现在这里（子进程环境），不写 argv、
// 不落 config.toml、不进日志。
func (s *acpSession) agentEnv() []string {
	var out []string
	for _, key := range []string{"PATH", "LANG", "TZ"} {
		if v, ok := envGet(s.opts.ProcessEnv, key); ok && v != "" {
			out = append(out, key+"="+v)
		}
	}
	out = append(out, "CODEX_PATH="+s.opts.Config.CodexBinary())
	if secret := s.opts.Config.Secret(s.opts.ProcessEnv); secret != "" {
		out = append(out, s.opts.Config.EnvKey()+"="+secret)
	}
	return append(out, s.opts.Env...)
}

// ensureWorkDir 准备会话工作目录。
//
// acp 的 codex Profile 把 CODEX_HOME 与 TMPDIR 都放在工作目录下
// （<dir>/.codex 与 <dir>/tmp），因此这里确保 tmp 存在；其余由 acp 负责，
// CLI 不自己渲染 config.toml。
func ensureWorkDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errNoWorkDir
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(abs, "tmp"), 0o700)
}
