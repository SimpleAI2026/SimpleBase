// 文件说明：toolcall.go — 文本工具协议解析与「模型不支持 tools」判定（纯函数，无执行循环）
//
// 用法
//
//	name, args, ok := agentcore.ExtractToolCall(content)
//	if agentcore.ToolsUnsupported(err) { /* 回退到文本协议 */ }
//
// 调用架构
//
//	[上游] gocloudagent/plan（Planner 文本协议回退）、internal/agentbridge（提示词测试）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/agentcore/toolcall.go
//	         │ 依赖
//	         ▼
//	[下游] 标准库 + github.com/voocel/litellm/providers（仅错误类型判定）
//	[同包] types.go, redact.go, toolresult.go
//
// 主要符号
//
//	func ToolsUnsupported(err error) bool
//	func ExtractToolCall(s string) (name, args string, ok bool)
//	func decodeToolCallObject(s string) (map[string]json.RawMessage, bool)
//	func flattenToolCallArgs(raw map[string]json.RawMessage) string
//
// 执行内核换成 ACP 后，进程内不再有模型流与工具调度；这里只保留 Planner 仍需要的
// 文本协议解析（TOOL_CALL 单行格式）与上游能力判定。

package agentcore

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/voocel/litellm/providers"
)

// ToolsUnsupported 判定一次 Chat 错误是否为「模型不支持 tools / function calling」：
// 400/422 且文案含 tool 或 function。plan.Planner 的文本协议回退与宿主 llmhttp 的
// 稳定错误码共用这一份判定，不各自复制。
func ToolsUnsupported(err error) bool {
	var upstream *providers.LiteLLMError
	if !errors.As(err, &upstream) || upstream.StatusCode != 400 && upstream.StatusCode != 422 {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "tool") || strings.Contains(lower, "function")
}

// ExtractToolCall 从模型文本里解出第一条 TOOL_CALL 调用。
func ExtractToolCall(s string) (name, args string, ok bool) {
	idx := strings.Index(s, "TOOL_CALL")
	if idx < 0 {
		return "", "", false
	}
	rest := strings.TrimSpace(s[idx+len("TOOL_CALL"):])
	raw, ok := decodeToolCallObject(rest)
	if !ok {
		// 前面夹了噪声时，从第一个 { 起解第一个完整对象。
		start := strings.Index(rest, "{")
		if start < 0 {
			return "", "", false
		}
		raw, ok = decodeToolCallObject(rest[start:])
		if !ok {
			return "", "", false
		}
	}
	var name0 string
	if v, has := raw["name"]; has {
		_ = json.Unmarshal(v, &name0)
	}
	if name0 == "" {
		return "", "", false
	}
	if v, has := raw["arguments"]; has && len(v) > 0 && string(v) != "null" {
		return name0, string(v), true
	}
	return name0, flattenToolCallArgs(raw), true
}

// decodeToolCallObject 解出 s 开头的第一个完整 JSON 对象为「键 → 原始值」，其后的内容忽略。
//
// 用 Decoder 而不是整段 Unmarshal：模型常在一条消息里连写多个 TOOL_CALL，或在
// 调用后追加说明文字、空代码块。整段 Unmarshal 会因为"尾部多余内容"整体失败，
// 于是一个本来完整的调用被当成普通文本，整轮在这里提前结束。
// 只取第一个对象，也符合协议"一次回复只发一行调用"的约定。
func decodeToolCallObject(s string) (map[string]json.RawMessage, bool) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(strings.NewReader(s)).Decode(&raw); err != nil || raw == nil {
		return nil, false
	}
	return raw, true
}

// flattenToolCallArgs 在模型漏写 "arguments" 包装时兜底：把 name 以外的顶层字段
// 当作参数，即 {"name":"shell","command":"ls"} 按 {"command":"ls"} 处理。
//
// 这是对模型格式偏差的容错，不是第二种协议：只在 arguments 缺失时才生效，
// 所以格式正确的调用（含 arguments 为空对象）完全不受影响。没有任何多余字段时
// 返回 "{}"，与「无参工具」的既有行为一致。
func flattenToolCallArgs(raw map[string]json.RawMessage) string {
	extra := make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		if k == "name" || k == "arguments" {
			continue
		}
		extra[k] = v
	}
	if len(extra) == 0 {
		return "{}"
	}
	b, err := json.Marshal(extra)
	if err != nil {
		return "{}"
	}
	return string(b)
}
