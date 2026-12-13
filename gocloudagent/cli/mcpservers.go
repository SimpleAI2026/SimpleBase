// 文件说明：mcpservers.go — 外部 MCP Server 配置到 acp.MCPServer 的转换与出站校验
//
// 用法
//
//	servers, err := externalMCPServers(cfg, env)   // 静态校验（SSRF 守卫）
//	warnings := probeMCPServers(ctx, servers)      // 连通性探测（失败只告警）
//
// 调用架构
//
//	[上游] gocloudagent/cli（repl.go / group_runner.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/mcpservers.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/mcp（NetPolicy / ConnectHTTP）、gocloudagent/acp
//	[同包] config.go, acp.go, plan_mcp.go
//
// 主要符号
//
//	func externalMCPServers(cfg Config, env []string) ([]acp.MCPServer, error)
//	func probeMCPServers(ctx context.Context, servers []acp.MCPServer) []string
//	func expandEnvVars(s string, env []string) string
//
// 安全口径：SSRF 防护只用 mcp.NetPolicy（不复制实现）；地址不合规直接报错，
// 不静默跳过。连通性探测失败只告警并跳过该 Server（外部服务临时不可用不应
// 让整个 CLI 不可用）。

package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
)

// externalMCPServers 把配置里的外部 MCP Server 转成 acp.MCPServer（按名称排序，保证结果稳定）。
func externalMCPServers(cfg Config, env []string) ([]acp.MCPServer, error) {
	policy := mcp.NetPolicy{AllowPrivate: cfg.HTTPAllowPrivate}
	names := make([]string, 0, len(cfg.MCPServers))
	for name := range cfg.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []acp.MCPServer
	for _, name := range names {
		srv := cfg.MCPServers[name]
		if srv.Disabled {
			continue
		}
		if err := srv.Validate(); err != nil {
			return nil, fmt.Errorf("mcp_servers.%s: %w", name, err)
		}
		url := expandEnvVars(srv.URL, env)
		// 出站守卫：私网 / 回环默认拒绝，http_allow_private=true 才放行。
		if _, err := policy.CheckURL(url); err != nil {
			return nil, fmt.Errorf("mcp_servers.%s: %w", name, err)
		}
		server := acp.MCPServer{Type: "http", Name: name, URL: url}
		headerNames := make([]string, 0, len(srv.Headers))
		for h := range srv.Headers {
			headerNames = append(headerNames, h)
		}
		sort.Strings(headerNames)
		for _, h := range headerNames {
			server.Headers = append(server.Headers, acp.HTTPHeader{
				Name:  h,
				Value: expandEnvVars(srv.Headers[h], env),
			})
		}
		out = append(out, server)
	}
	return out, nil
}

// probeMCPServers 连通性探测：返回不可达的 Server 名称（告警用）。
//
// policy 与配置校验用同一套出站策略：私网地址在 http_allow_private=false 时
// 本来就不可达，探测会同样被拒。
func probeMCPServers(ctx context.Context, servers []acp.MCPServer, policy mcp.NetPolicy) []string {
	var bad []string
	for _, s := range servers {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		session, err := mcp.ConnectHTTP(probeCtx, s.Name, mcp.HTTPOptions{
			Endpoint:   s.URL,
			HTTPClient: policy.NewGuardedClient(),
		})
		if err != nil {
			cancel()
			bad = append(bad, fmt.Sprintf("%s: %v", s.Name, err))
			continue
		}
		_, listErr := session.ListTools(probeCtx)
		cancel()
		_ = session.Close()
		if listErr != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", s.Name, listErr))
		}
	}
	return bad
}

// expandEnvVars 展开 ${VAR} 占位符（配置里保留占位符，值在运行时从环境取）。
func expandEnvVars(s string, env []string) string {
	out := s
	for i := 0; i < 8; i++ {
		start := strings.Index(out, "${")
		if start < 0 {
			return out
		}
		end := strings.Index(out[start:], "}")
		if end < 0 {
			return out
		}
		name := out[start+2 : start+end]
		value, _ := envGet(env, name)
		out = out[:start] + value + out[start+end+1:]
	}
	return out
}
