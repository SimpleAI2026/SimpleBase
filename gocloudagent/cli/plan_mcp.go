// 文件说明：plan_mcp.go — 本地 in-process MCP Server：把 plan / explore / reflect 暴露给 codex 会话
//
// 用法
//
//	srv, err := startPlanServer(&plan.Tools{Store: store})
//	defer srv.Close()
//	acpServers = append(acpServers, srv.MCPServer())   // 注入 session/new 的 mcpServers
//
// 调用架构
//
//	[上游] gocloudagent/cli（group_runner.go / repl.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/plan_mcp.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/plan（工具实现）、gocloudagent/mcp（ServerSpec / NewHTTPHandler）
//	[同包] acp.go, group_runner.go, repl.go
//
// 主要符号
//
//	type planServer struct{…}
//	func startPlanServer(tools *plan.Tools) (*planServer, error)
//	func (p *planServer) URL() string
//	func (p *planServer) MCPServer() acp.MCPServer
//	func (p *planServer) Close() error
//
// 为什么走 HTTP 而不是进程内直连：codex-acp 是独立子进程，只能通过
// session/new 的 mcpServers 拿到 Server；本地监听 127.0.0.1 即满足，
// 不产生新二进制、不落盘。

package cli

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// planMCPName 是本地规划工具组在 MCP 里的 Server 名。
const planMCPName = "plan"

// planServer 是本地 MCP Server：监听 127.0.0.1 的随机端口，暴露规划工具组。
type planServer struct {
	listener net.Listener
	server   *http.Server
	tools    *plan.Tools
}

// startPlanServer 启动本地 MCP Server。
func startPlanServer(tools *plan.Tools) (*planServer, error) {
	if tools == nil {
		tools = &plan.Tools{}
	}
	spec := &mcp.ServerSpec{
		Name:         planMCPName,
		Version:      "1",
		Instructions: "记录计划、探索结论与反思；这些工具不执行任何副作用操作。",
	}
	for _, t := range tools.All() {
		tool := t
		spec.Tools = append(spec.Tools, mcp.ServerTool{
			Name:        tool.Spec().Name,
			Description: tool.Spec().Description,
			InputSchema: tool.Spec().Parameters,
			ReadOnly:    true,
			Handler: func(ctx context.Context, args []byte) (mcp.CallResult, error) {
				out, err := tool.Invoke(ctx, string(args))
				if err != nil {
					return mcp.CallResult{}, err
				}
				// 工具自身用失败信封表达错误，这里翻译成 MCP 的 isError。
				return mcp.CallResult{Text: out, IsError: agentcore.ToolResultIsError(out)}, nil
			},
		})
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	handler := mcp.NewHTTPHandler(func(*http.Request) *mcp.ServerSpec { return spec })
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	return &planServer{listener: listener, server: srv, tools: tools}, nil
}

// URL 返回本地 Server 地址。
func (p *planServer) URL() string {
	if p == nil || p.listener == nil {
		return ""
	}
	return "http://" + p.listener.Addr().String() + "/mcp"
}

// MCPServer 返回可注入 codex 会话的 MCP Server 描述。
func (p *planServer) MCPServer() acp.MCPServer {
	return acp.MCPServer{Type: "http", Name: planMCPName, URL: p.URL()}
}

// Close 关闭本地 Server。
func (p *planServer) Close() error {
	if p == nil || p.server == nil {
		return nil
	}
	return p.server.Close()
}
