// 文件说明：naming_test.go — gocloudagent/mcp 的单元测试（TestParseToolID）
//
// 用法
//
//	go test ./gocloudagent/mcp -run 'TestParseToolID'
//
// 调用架构
//
//	[上游] gocloudagent/cli, gocloudagent/cloudagent, internal/agentbridge 等 5 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/mcp/naming_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] adapter.go, adapter_test.go, client.go, http_transport.go, http_transport_test.go 等 10 个
//
// 主要符号
//
//	TestParseToolID(t *testing.T)

package mcp

import "testing"

func TestParseToolID(t *testing.T) {
	cases := []struct {
		id     string
		server string
		tool   string
		ok     bool
	}{
		{"mcp:github", "github", "", true},
		{"mcp:github/create_issue", "github", "create_issue", true},
		{" mcp:fs/read ", "fs", "read", true},
		{"mcp:", "", "", false},
		{"mcp:/tool", "", "", false},
		{"custom", "", "", false},
	}
	for _, c := range cases {
		server, tool, ok := ParseToolID(c.id)
		if ok != c.ok || server != c.server || tool != c.tool {
			t.Fatalf("ParseToolID(%q) = (%q,%q,%v), want (%q,%q,%v)", c.id, server, tool, ok, c.server, c.tool, c.ok)
		}
	}
}
