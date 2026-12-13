// 文件说明：mcp_builtin_run.go — run 级 MCP 端点（POST /v1/projects/:projectID/agent-runs/:runID/mcp）
//
// 用法
//
//	同包调用：(h *builtinMCPHandler) ServeRun → routes_agent.go
//
// 调用架构
//
//	[上游] codex-acp 子进程（Streamable HTTP，带本 run 的委托令牌）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/mcp_builtin_run.go
//	         │ 依赖
//	         ▼
//	[下游] internal/agentrun（工具装配与运行上下文）、gocloudagent/mcp（协议）
//	[同包] mcp_builtin.go, mcp_builtin_session.go, mcp_dispatch.go, routes_agent.go
//
// 主要符号
//
//	(h *builtinMCPHandler) ServeRun(c echo.Context) error
//	(h *builtinMCPHandler) runSpec(ctx, pc, runID, session) (*mcp.ServerSpec, error)
//
// 语义（openspec agent-collaboration「run 级 MCP」）：
//   - 只接受签发给本 run 的委托令牌（p.Delegated && p.RunID == runID），跨 run / 跨项目一律拒绝；
//   - run 不存在或已进入终态 → 404（令牌随 run 收尾作废）；
//   - 工具集 = 宿主工具（数据 / CLI / 沙盒，按助手 module 与令牌可写性裁剪）+ 规划工具
//   - 内置 simplebase API 工具（子请求沿用委托边界、policyGate 与 writeGate）。
package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
)

// emptyObjectSchema 是无参数工具的兜底 schema（ServerSpec 要求 type=object 且非空）。
var emptyObjectSchema = []byte("{\"type\":\"object\",\"properties\":{}}")

// ServeRun 是 run 级 MCP 端点入口。
func (h *builtinMCPHandler) ServeRun(c echo.Context) error {
	if !h.deps.Config.Agent.MCP.Builtin {
		return c.JSON(http.StatusNotFound, map[string]any{"status": 404, "message": "builtin mcp not enabled"})
	}
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if catalog.IsSystemProject(pc.ID) {
			return c.JSON(http.StatusNotFound, map[string]any{"status": 404, "message": "run mcp not available for system project"})
		}
		runID := strings.TrimSpace(c.Param("runID"))
		p, ok := httpkit.PrincipalFromContext(c.Request().Context())
		if !ok || !p.Delegated || p.RunID == "" || p.RunID != runID {
			return echo.NewHTTPError(http.StatusForbidden, "run token required")
		}
		if h.deps.AgentRun == nil {
			return c.JSON(http.StatusNotFound, map[string]any{"status": 404, "message": "run not found"})
		}
		session, err := h.deps.AgentRun.RunMCPSession(c.Request().Context(), pc.ID, runID, p)
		if errors.Is(err, agentrun.ErrRunNotFound) {
			return c.JSON(http.StatusNotFound, map[string]any{"status": 404, "message": "run not found"})
		}
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		spec := h.runSpec(c.Request().Context(), pc, runID, session)
		req := c.Request()
		caller := mcpCaller{
			Authorization: req.Header.Get(echo.HeaderAuthorization),
			RemoteAddr:    req.RemoteAddr,
			RequestID:     c.Response().Header().Get(echo.HeaderXRequestID),
		}
		httpHandler := mcp.NewHTTPHandler(func(*http.Request) *mcp.ServerSpec { return spec })
		httpHandler.ServeHTTP(c.Response(), req.WithContext(withMCPCaller(req.Context(), caller)))
		return nil
	})
}

// runSpec 组装本 run 的 MCP Server 定义：宿主工具优先，内置 API 工具同名时让位。
func (h *builtinMCPHandler) runSpec(ctx context.Context, pc httpkit.ProjectContext, runID string, session agentrun.RunMCPSession) *mcp.ServerSpec {
	tools := make([]mcp.ServerTool, 0, len(session.Tools)+8)
	names := make(map[string]bool, len(session.Tools))
	for _, t := range session.Tools {
		tool := t
		names[tool.Name] = true
		schema := tool.Schema
		if len(schema) == 0 {
			schema = emptyObjectSchema
		}
		tools = append(tools, mcp.ServerTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
			ReadOnly:    tool.ReadOnly,
			Handler: func(ctx context.Context, arguments []byte) (mcp.CallResult, error) {
				text, err := session.Invoke(ctx, tool.Name, string(arguments))
				if err != nil {
					return mcp.CallResult{}, err
				}
				res := mcp.CallResult{Text: text}
				if len(res.Text) > mcpToolResultLimit {
					res.Text = res.Text[:mcpToolResultLimit]
					res.Truncated = true
				}
				return res, nil
			},
		})
	}
	// 内置 simplebase API 工具：子请求带调用方 Authorization，委托边界 / policyGate / writeGate
	// 与审计全部沿用路由原有逻辑；项目级开关关闭时整组不暴露。
	if base, ok := h.resolveSpec("simplebase", pc); ok {
		if enabled, err := h.checkProjectSetting(ctx, pc.ID, "simplebase"); err == nil && enabled {
			for _, t := range base.Tools {
				if names[t.Name] {
					continue
				}
				tools = append(tools, t)
			}
		}
	}
	return &mcp.ServerSpec{
		Name:         "simplebase-run-" + runID,
		Version:      "1",
		Instructions: "SimpleBase tools for one agent run; write operations follow the run delegation token.",
		Tools:        tools,
	}
}
