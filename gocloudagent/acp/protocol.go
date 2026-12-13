// 文件说明：protocol.go — ACP（Agent Client Protocol）的 JSON-RPC 2.0 线格式与方法 / 更新类型常量
//
// 用法
//
//	ProtocolVersionNumber 作为 initialize 的 protocolVersion；
//	Method* / Update* / Status* 提供 stdout 分发的字符串常量。
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent, gocloudagent/cli
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/protocol.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] conn.go, events.go, guardrails.go, linefilter.go, process.go, profile.go, profile_codex.go, runner.go
//
// 主要符号
//
//	const ProtocolVersionNumber
//	const MethodInitialize … MethodSessionRequestPermission
//	const UpdateAgentMessageChunk … UpdateSubagent
//	const StatusPending … StatusFailed
//	type rpcError struct{…}
//	type rpcID
//	func parseRPCID(raw json.RawMessage) rpcID

package acp

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// ProtocolVersionNumber 是 ACP 协议版本号，作为 initialize 的 protocolVersion。
const ProtocolVersionNumber = 1

// 客户端 → Agent 的方法名。
const (
	MethodInitialize             = "initialize"
	MethodSessionNew             = "session/new"
	MethodSessionLoad            = "session/load"
	MethodSessionResume          = "session/resume"
	MethodSessionPrompt          = "session/prompt"
	MethodSessionCancel          = "session/cancel"
	MethodSessionSetConfigOption = "session/set_config_option"
)

// Agent → 客户端的方法名。
const (
	MethodSessionUpdate            = "session/update"
	MethodSessionRequestPermission = "session/request_permission"
)

// session/update 的变体名。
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
	StatusPending    = "pending"
	StatusInProgress = "in_progress"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
)

// session/prompt 响应的 stopReason 取值。
const (
	StopEndTurn   = "end_turn"
	StopMaxTokens = "max_tokens"
	StopCancelled = "cancelled"
	StopRefusal   = "refusal"
)

// JSON-RPC 内部错误码：用于把被行过滤丢弃的请求替换成一条错误响应。
const rpcInternalError = -32603

// rpcError 是 JSON-RPC 错误对象。
type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%d: %s", e.Code, e.Message)
}

// rpcID 是 JSON-RPC 请求标识：数字或字符串。
type rpcID struct {
	raw string
}

// parseRPCID 归一 id，null / 缺失返回零值（表示通知）。
func parseRPCID(raw json.RawMessage) rpcID {
	if len(raw) == 0 || string(raw) == "null" {
		return rpcID{}
	}
	return rpcID{raw: string(raw)}
}

// valid 报告该 id 是否非空。
func (id rpcID) valid() bool { return id.raw != "" }

// next 返回一个递增的数字 id 字面量。
func nextRPCID(n int64) json.RawMessage {
	return json.RawMessage(strconv.FormatInt(n, 10))
}
