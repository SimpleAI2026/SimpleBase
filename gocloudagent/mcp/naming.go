// 文件说明：naming.go — gocloudagent/mcp 中 MCP 工具引用（tool_ids 条目）的解析
//
// 用法
//
//	ParseToolID(id string) (serverID, tool string, ok bool)  // 拆解 mcp:<server>[/<tool>]
//
// 调用架构
//
//	[上游] gocloudagent/cli, gocloudagent/cloudagent, internal/agentbridge 等 5 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/mcp/naming.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] adapter.go, adapter_test.go, client.go, http_transport.go, http_transport_test.go 等 10 个
//
// 主要符号
//
//	ParseToolID(id string) (serverID, tool string, ok bool)

package mcp

import "strings"

// ParseToolID 拆解 mcp:<server>[/<tool>]。
// tool 为空表示启用整个 Server。
func ParseToolID(id string) (serverID, tool string, ok bool) {
	v := strings.TrimSpace(id)
	if !strings.HasPrefix(v, "mcp:") {
		return "", "", false
	}
	rest := strings.TrimPrefix(v, "mcp:")
	if rest == "" {
		return "", "", false
	}
	if idx := strings.Index(rest, "/"); idx >= 0 {
		serverID, tool = rest[:idx], rest[idx+1:]
	} else {
		serverID = rest
	}
	if strings.TrimSpace(serverID) == "" {
		return "", "", false
	}
	return serverID, tool, true
}
