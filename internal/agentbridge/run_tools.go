// 文件说明：run_tools.go — 本轮 run 级 MCP 端点要暴露的宿主工具集
//
// 用法
//
//	set, err := provider.MCPTools(req)   // req 是本轮 cloudagent.RunRequest
//
// 调用架构
//
//	[上游] internal/api（run 级 MCP 端点）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/run_tools.go
//	         │ 依赖
//	         ▼
//	[下游] tools.go, tools_sandbox.go, skilltool.go
//	[同包] mcptool.go, runtime_provider.go
//
// 主要符号
//
//	func (r *RuntimeProvider) MCPTools(req cloudagent.RunRequest) (MCPToolSet, error)
//
// 语义与旧执行内核一致：启用技能 CLI 时暴露 simplebase 命令（外加助手勾选的沙盒工具），
// 否则按助手 ToolIDs 暴露内置数据工具。规划工具（plan / explore / reflect）由宿主
// 按会话状态装配后另行追加，不在这里。

package agentbridge

import (
	"errors"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

// MCPTools 返回本轮 run 级 MCP 端点要暴露的宿主工具集。
func (r *RuntimeProvider) MCPTools(req cloudagent.RunRequest) (MCPToolSet, error) {
	if r == nil {
		return MCPToolSet{}, errors.New("agentbridge: runtime provider is not configured")
	}
	var (
		tools []MCPTool
		err   error
	)
	if r.SkillsCLI {
		tools, err = r.buildSkillTools(req)
	} else {
		tools, err = buildTools(req.Agent.ToolIDs, toolDeps{DB: r.DB, Obj: r.Obj, Logs: r.Logs, Sandbox: r.Sandbox})
	}
	if err != nil {
		return MCPToolSet{}, err
	}
	tools = append(tools, askUserTool(r, req))
	return NewMCPToolSet(tools), nil
}
