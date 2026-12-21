// 文件说明：protocol.go — ACP 协议常量与扩展定义（基于 github.com/coder/acp-go-sdk，补充自定义扩展与 elicitation 动作）
//
// 用法
//
//	ProtocolVersionNumber 作为 initialize 的 protocolVersion；
//	Method* / Update* / Status* / Stop* 引用 SDK 常量，并补齐自定义子代理更新与行过滤内部方法。
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent, gocloudagent/cli
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/protocol.go
//	         │ 依赖
//	         ▼
//	[下游] github.com/coder/acp-go-sdk
//	[同包] conn.go, events.go, guardrails.go, linefilter.go, process.go, profile.go, profile_codex.go, runner.go

package acp

import (
	acpsdk "github.com/coder/acp-go-sdk"
)

// ProtocolVersionNumber 是 ACP 协议版本号，作为 initialize 的 protocolVersion。
const ProtocolVersionNumber = acpsdk.ProtocolVersionNumber

// 客户端 → Agent 的方法名。
const (
	MethodInitialize             = acpsdk.AgentMethodInitialize
	MethodSessionNew             = acpsdk.AgentMethodSessionNew
	MethodSessionLoad            = acpsdk.AgentMethodSessionLoad
	MethodSessionResume          = acpsdk.AgentMethodSessionResume
	MethodSessionPrompt          = acpsdk.AgentMethodSessionPrompt
	MethodSessionCancel          = acpsdk.AgentMethodSessionCancel
	MethodSessionSetConfigOption = acpsdk.AgentMethodSessionSetConfigOption
)

// Agent → 客户端的方法名与内部改写方法名。
const (
	MethodSessionUpdate            = acpsdk.ClientMethodSessionUpdate
	MethodSessionRequestPermission = acpsdk.ClientMethodSessionRequestPermission
	MethodElicitationCreate        = acpsdk.ClientMethodElicitationCreate
	// MethodSubagent 是行过滤器将 subagent_update 改写后的私有通知方法。
	MethodSubagent = "_acp/subagent"
	// MethodFilterOversized 是行过滤器丢弃超长请求后合成的内部请求方法。
	MethodFilterOversized = "_filter/oversized"
)

// elicitation/create 的应答动作。
const (
	elicitationActionAccept  = "accept"
	elicitationActionDecline = "decline"
	elicitationActionCancel  = "cancel"
)

// session/update 的变体名（SDK 未提供具名常量，保留本地常量）。
const (
	UpdateAgentMessageChunk = "agent_message_chunk"
	UpdateAgentThoughtChunk = "agent_thought_chunk"
	UpdateToolCall          = "tool_call"
	UpdateToolCallUpdate    = "tool_call_update"
	UpdateUsage             = "usage_update"
	UpdatePlan              = "plan"
	// UpdateSubagent 是 codex-acp 派发子代理时的自定义更新，携带子会话标识。
	UpdateSubagent = "subagent_update"
)

// tool_call 的状态取值。
const (
	StatusPending    = string(acpsdk.ToolCallStatusPending)
	StatusInProgress = string(acpsdk.ToolCallStatusInProgress)
	StatusCompleted  = string(acpsdk.ToolCallStatusCompleted)
	StatusFailed     = string(acpsdk.ToolCallStatusFailed)
)

// session/prompt 响应的 stopReason 取值。
const (
	StopEndTurn   = string(acpsdk.StopReasonEndTurn)
	StopMaxTokens = string(acpsdk.StopReasonMaxTokens)
	StopCancelled = string(acpsdk.StopReasonCancelled)
	StopRefusal   = string(acpsdk.StopReasonRefusal)
)

// JSON-RPC 内部错误码：用于把被行过滤丢弃的请求替换成一条错误响应。
const rpcInternalError = -32603

// rpcError 复用 SDK 的 JSON-RPC 错误对象。
type rpcError = acpsdk.RequestError
