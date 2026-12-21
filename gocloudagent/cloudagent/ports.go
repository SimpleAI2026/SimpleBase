// 文件说明：ports.go — cloudagent 的对外端口：RunProvider / RunPreparation / 确认等待器 / MCP 与护栏描述
//
// 用法
//
//	type RunProvider interface{ Prepare(ctx, req, emit) (RunPreparation, error) }
//	宿主（internal/agentbridge）实现 RunProvider，产出本轮模型、指令、密钥环境与 MCP 描述。
//
// 调用架构
//
//	[上游] internal/agentbridge（实现）、internal/agentrun（调用）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cloudagent/ports.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（MCP / 护栏描述）、gocloudagent/agentcore
//	[同包] runtime.go, run_types.go, confirmation.go
//
// 主要符号
//
//	type Logger interface{…}
//	type ToolDecision struct{…}
//	type ConfirmationWaiter interface{…}
//	type ConfirmationPreparer interface{…}
//	type ModelEndpoint struct{…}
//	type RunPreparation struct{…}
//	type RunProvider interface{…}
//	type MCPServer = acp.MCPServer
//	type GuardrailLimits = acp.GuardLimits

package cloudagent

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// ChatMessage 等别名保留给宿主与 plan 复用（执行循环已由 ACP 接管）。
type (
	ChatMessage  = agentcore.ChatMessage
	ChatToolCall = agentcore.ChatToolCall
	ChatRequest  = agentcore.ChatRequest
	ChatUsage    = agentcore.ChatUsage
	ChatResponse = agentcore.ChatResponse
	ChatClient   = agentcore.ChatClient
)

// MCPServer 是注入 ACP 会话的 MCP Server 描述（Streamable HTTP）。
type MCPServer = acp.MCPServer

// HTTPHeader 是 MCP Server 的请求头。
type HTTPHeader = acp.HTTPHeader

// GuardrailLimits 是运行护栏阈值。
type GuardrailLimits = acp.GuardLimits

// Question / QuestionOption / Answer 复用 acp 层提问模型。
type (
	Question       = acp.Question
	QuestionOption = acp.QuestionOption
	Answer         = acp.Answer
)

// ErrQuestionTimeout / ErrQuestionUnavailable 复用 acp 层提问哨兵错误。
var (
	ErrQuestionTimeout     = acp.ErrQuestionTimeout
	ErrQuestionUnavailable = acp.ErrQuestionUnavailable
)

// Logger is the structured logging surface used by the runtime.
type Logger interface {
	Debug(msg string, fields ...zap.Field)
	Info(msg string, fields ...zap.Field)
	Warn(msg string, fields ...zap.Field)
	Error(msg string, fields ...zap.Field)
}

// ToolDecision describes the safety classification of a tool invocation.
type ToolDecision struct {
	ReadOnly    bool
	Destructive bool
}

// ConfirmationWaiter waits for a decision about a destructive tool call.
type ConfirmationWaiter interface {
	Wait(ctx context.Context, runID, callID, initiator string, timeout time.Duration) (approved bool, err error)
}

// ConfirmationPreparer can reserve a confirmation before its event is emitted.
type ConfirmationPreparer interface {
	Prepare(runID, callID, initiator string)
}

// QuestionWaiter waits for a user's answer when the agent asks a question.
type QuestionWaiter interface {
	Ask(ctx context.Context, runID, callID, initiator string, q Question, timeout time.Duration) (Answer, error)
}

// QuestionPreparer can reserve a question entry before its event is emitted.
type QuestionPreparer interface {
	Prepare(runID, callID, initiator string)
}

// ModelEndpoint 是本轮模型出口（由宿主从项目模型设置解析）。
type ModelEndpoint struct {
	// Mode 是 direct 或 gateway（auto 已由宿主解析完毕）。
	Mode string
	// BaseURL 是 provider 的 base_url（含版本段）。
	BaseURL string
	// Model 是本轮模型名。
	Model string
	// EnvKey 是持有密钥的环境变量名。
	EnvKey string
	// Provider 是供应商标识（用量记账用）。
	Provider string
	// Framework 是执行框架标识（codex-acp）。
	Framework string
}

// RunPreparation contains everything needed to execute one agent turn.
//
// 安全契约：SecretEnv 只允许原样注入子进程环境，绝不记录、绝不写盘、
// 绝不进入 argv 或错误文案。
type RunPreparation struct {
	Model       string
	ModelScope  string
	Instruction string
	Notes       []string
	Cleanup     func()
	OnToolCall  func(callID string)

	// Endpoint 是模型出口（direct / gateway）。
	Endpoint ModelEndpoint
	// SecretEnv 是只注入子进程环境的密钥条目（KEY=VALUE）。
	SecretEnv []string
	// ModelEnv 是公开的模型相关环境变量。
	ModelEnv []string
	// MCPServers 是本轮注入的 MCP Server（内置 + run 级 + 外部）。
	MCPServers []MCPServer
	// SandboxMode 是本轮 Codex 沙盒档位。
	SandboxMode string
	// Guardrails 是本轮护栏阈值。
	Guardrails GuardrailLimits
	// Headless 为真时审批策略为 never（无人可答）。
	Headless bool
	// WorkRoot 覆盖隔离工作区的父目录；Runtime 只清理自己创建的子目录。
	WorkRoot string
	// QuestionTimeout 是单次提问的等待上限；零值用 Runtime.Options.QuestionTimeout 或 DefaultQuestionTimeout。
	QuestionTimeout time.Duration
	// Questions 可按 run 覆盖 Runtime.Questions（可选）。
	Questions QuestionWaiter
}

// RunProvider resolves model, instruction and host-specific MCP servers for a run.
// RunRequest.Context is an opaque, provider-owned value.
type RunProvider interface {
	Prepare(ctx context.Context, req RunRequest, emit func(Event)) (RunPreparation, error)
}

// RunProviderFunc adapts a function to RunProvider.
type RunProviderFunc func(context.Context, RunRequest, func(Event)) (RunPreparation, error)

func (f RunProviderFunc) Prepare(ctx context.Context, req RunRequest, emit func(Event)) (RunPreparation, error) {
	return f(ctx, req, emit)
}
