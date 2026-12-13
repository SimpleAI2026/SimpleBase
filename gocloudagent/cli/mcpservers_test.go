// 文件说明：mcpservers_test.go — 外部 MCP 转换与出站守卫（SSRF）的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/mcpservers_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/mcp（NetPolicy）
//	[同包] mcpservers.go, config.go
//
// 主要符号
//
//	func TestExternalMCPServersValidateURLs(t *testing.T)
//	func TestExternalMCPServersExpandHeaders(t *testing.T)

package cli

import (
	"strings"
	"testing"
)

// TestExternalMCPServersValidateURLs 断言私网地址默认被拒绝（SSRF 守卫）。
func TestExternalMCPServersValidateURLs(t *testing.T) {
	cfg := Config{MCPServers: map[string]MCPServerConfig{
		"local": {URL: "http://127.0.0.1:8080/mcp"},
	}}
	if _, err := externalMCPServers(cfg, nil); err == nil {
		t.Fatalf("externalMCPServers = nil error, want the private address to be blocked")
	} else if !strings.Contains(err.Error(), "mcp_servers.local") {
		t.Fatalf("error = %v, want the server name in the message", err)
	}

	cfg.HTTPAllowPrivate = true
	servers, err := externalMCPServers(cfg, nil)
	if err != nil {
		t.Fatalf("externalMCPServers (allow private) = %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "local" || servers[0].Type != "http" {
		t.Fatalf("servers = %+v, want one http server", servers)
	}

	// 禁用的 Server 不注入。
	cfg.MCPServers["local"] = MCPServerConfig{URL: "https://example.invalid/mcp", Disabled: true}
	servers, err = externalMCPServers(cfg, nil)
	if err != nil {
		t.Fatalf("externalMCPServers = %v", err)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %+v, want none (disabled)", servers)
	}
}

// TestExternalMCPServersExpandHeaders 断言请求头支持 ${VAR} 展开。
func TestExternalMCPServersExpandHeaders(t *testing.T) {
	cfg := Config{MCPServers: map[string]MCPServerConfig{
		"remote": {
			URL:     "https://example.invalid/mcp",
			Headers: map[string]string{"Authorization": "Bearer ${MY_TOKEN}"},
		},
	}}
	servers, err := externalMCPServers(cfg, []string{"MY_TOKEN=abc123"})
	if err != nil {
		t.Fatalf("externalMCPServers = %v", err)
	}
	if len(servers) != 1 || len(servers[0].Headers) != 1 {
		t.Fatalf("servers = %+v, want one server with one header", servers)
	}
	if servers[0].Headers[0].Value != "Bearer abc123" {
		t.Fatalf("header = %q, want the expanded value", servers[0].Headers[0].Value)
	}
}
