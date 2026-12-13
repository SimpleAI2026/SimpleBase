// 文件说明：types.go — agentcore 的模型请求/响应类型（纯类型，无执行循环）
//
// 用法
//
//	resp, err := client.Chat(ctx, scope, agentcore.ChatRequest{Messages: msgs, Tools: specs})
//
// 调用架构
//
//	[上游] gocloudagent/plan、gocloudagent/group、internal/agentbridge
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/agentcore/types.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] toolcall.go, redact.go, toolresult.go, process.go
//
// 主要符号
//
//	type ChatMessage struct{…}
//	type ChatToolCall struct{…}
//	type ToolSpec struct{…}
//	type ChatRequest struct{…}
//	type ChatUsage struct{…}
//	type ChatResponse struct{…}
//	type ChatClient interface{…}
//
// 执行内核已换成 ACP：模型流、工具调度与多轮循环都在 codex-acp 子进程里，
// 宿主只剩 Planner / 群栅栏这类「一次非流式补全」的调用面，因此不再有流式类型。

package agentcore

import (
	"context"
	"encoding/json"
)

// ChatMessage is a gateway-shaped chat turn (no secrets).
// ToolCalls / ToolCallID 仅在原生 function calling 协议下使用。
type ChatMessage struct {
	Role       string
	Content    string
	ToolCalls  []ChatToolCall
	ToolCallID string
}

// ChatToolCall 是一次原生工具调用。
type ChatToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// ToolSpec 描述一个原生工具（OpenAI function 形状）。Parameters 为 JSON Schema。
type ToolSpec struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// ChatRequest is sent to the existing LLM gateway.
type ChatRequest struct {
	Model       string
	Messages    []ChatMessage
	MaxTokens   *int
	Temperature *float64
	// Tools 非空表示走原生 function calling。
	Tools []ToolSpec
}

// ChatUsage 是一次调用的 token 用量。
type ChatUsage struct {
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
}

// ChatResponse is a non-stream completion.
type ChatResponse struct {
	Content      string
	Model        string
	Provider     string
	FinishReason string
	ToolCalls    []ChatToolCall
	Usage        ChatUsage
}

// ChatClient 是宿主 LLM 网关的最小调用面（只保留非流式补全）。
type ChatClient interface {
	Chat(ctx context.Context, scope string, req ChatRequest) (ChatResponse, error)
}
