// 文件说明：run_types.go — gocloudagent/cloudagent 中 Event、EventStep 等符号的实现
//
// 用法
//
//	type Event struct{…}  // Event is a streaming run event for SSE/NDJSON.
//	type EventStep struct{…}  // EventStep is one agent or human step in a collaboration route.
//	type RunRequest struct{…}  // RunRequest starts a single-agent turn. Context is reserved for the configured Ru...
//	type RunResult struct{…}  // RunResult is the completed assistant turn.
//
// 调用架构
//
//	[上游] internal/agentbridge, internal/agentrun, internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cloudagent/run_types.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] runtime.go, confirmation.go, confirmation_test.go, errors.go 等同包文件
//	[关键引用] Event ← confirmation.go, runtime.go；RunRequest ← runtime.go；RunResult ← runtime.go, trace.go
//
// 主要符号
//
//	type Event struct{…}
//	type EventStep struct{…}
//	type RunRequest struct{…}
//	type RunResult struct{…}

package cloudagent

import "encoding/json"

const (
	EventTypeQuestionRequired = "question_required"
	EventTypeQuestionResolved = "question_resolved"
)

// EventOption 是提问事件的选项描述。
type EventOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Event is a streaming run event for SSE/NDJSON.
type Event struct {
	Type             string `json:"type"`
	Content          string `json:"content,omitempty"`
	Name             string `json:"name,omitempty"`
	Arguments        string `json:"arguments,omitempty"`
	CallID           string `json:"call_id,omitempty"`
	RunID            string `json:"run_id,omitempty"`
	Message          string `json:"message,omitempty"`
	Code             string `json:"code,omitempty"`
	Reason           string `json:"reason,omitempty"`
	ElapsedMS        int64  `json:"elapsed_ms,omitempty"`
	DurationMS       int64  `json:"duration_ms,omitempty"`
	PromptTokens     int    `json:"prompt_tokens,omitempty"`
	CompletionTokens int    `json:"completion_tokens,omitempty"`
	ReasoningTokens  int    `json:"reasoning_tokens,omitempty"`
	ToolCalls        int    `json:"tool_calls,omitempty"`
	IsError          bool   `json:"is_error,omitempty"`
	Truncated        bool   `json:"truncated,omitempty"`
	// Retryable / Resumable 只出现在 error 帧：决定 UI 给「重试」还是「继续」。
	Retryable bool        `json:"retryable,omitempty"`
	Resumable bool        `json:"resumable,omitempty"`
	Argv      []string    `json:"argv,omitempty"`
	Approve   *bool       `json:"approve,omitempty"`
	AgentID   string      `json:"agent_id,omitempty"`
	RouteKind string      `json:"route_kind,omitempty"`
	Status    string      `json:"status,omitempty"`
	Steps     []EventStep `json:"steps,omitempty"`
	Index     int         `json:"index,omitempty"`
	Total     int         `json:"total,omitempty"`
	HumanID   string      `json:"human_id,omitempty"`
	HumanName string      `json:"human_name,omitempty"`
	TaskID    string      `json:"task_id,omitempty"`
	// Decision 是 plan 工具记录的结构化计划（v3 `plan` 帧的 decision 字段）：宿主的规划工具
	// 经 Emit 下发，Runtime 不解释其内容。群轮次由 group 的 broker 承载，不走这里。
	Decision json.RawMessage `json:"decision,omitempty"`

	// ParentCallID 非空表示该工具帧来自子代理（SSE v4）。
	ParentCallID string `json:"parent_call_id,omitempty"`
	// Diffs 是文件变更块（SSE v4）。
	Diffs []DiffBlock `json:"diffs,omitempty"`
	// GuardrailKind / GuardrailCount / GuardrailTool 用于 guardrail_warning 帧。
	GuardrailKind  string `json:"guardrail_kind,omitempty"`
	GuardrailCount int    `json:"guardrail_count,omitempty"`
	GuardrailTool  string `json:"guardrail_tool,omitempty"`
	// QuestionID / Title / Options / AllowFreeText / Answer / Resolved 用于提问帧。
	QuestionID    string        `json:"question_id,omitempty"`
	Title         string        `json:"title,omitempty"`
	Options       []EventOption `json:"options,omitempty"`
	AllowFreeText bool          `json:"allow_free_text,omitempty"`
	Answer        string        `json:"answer,omitempty"`
	Resolved      *bool         `json:"resolved,omitempty"`
}

// DiffBlock 是一个文件的变更摘要（SSE v4 的 diffs 元素）。
type DiffBlock struct {
	Path  string `json:"path"`
	Kind  string `json:"kind,omitempty"`
	Patch string `json:"patch,omitempty"`
}

// EventStep is one agent or human step in a collaboration route.
type EventStep struct {
	Kind        string `json:"kind"`
	AgentID     string `json:"agent_id,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	RouteKind   string `json:"route_kind,omitempty"`
	TaskID      string `json:"task_id,omitempty"`
}

// RunRequest starts a single-agent turn. Context is reserved for the configured
// RunProvider and MCP connector; the core runtime treats it as opaque.
type RunRequest struct {
	Agent       Agent
	ThreadID    string
	RunID       string
	UserText    string
	History     []Message
	Stream      bool
	Context     any
	Headless    bool
	Subject     string
	Instruction string
}

// RunResult is the completed assistant turn.
type RunResult struct {
	Content          string
	ToolCallsJSON    string
	DurationMS       int64
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	CachedTokens     int
	ToolCalls        int
	Reason           string
	// Framework 是本轮执行框架（codex-acp）。
	Framework string
	// Model 是本轮实际使用的模型名（宿主解析后的出口模型）。
	Model string
	// Provider 是模型供应商标识（用量记账用，不含凭据）。
	Provider string
	// LLMMode 是模型出口模式：direct（Codex 直连供应商）或 gateway（经宿主翻译）。
	LLMMode string
	// GuardrailKind / GuardrailTool / GuardrailCount 记录本轮最近一次护栏事件，
	// 用于 run 结束日志归因；不含工具入参或对话正文。
	GuardrailKind  string
	GuardrailTool  string
	GuardrailCount int
}
