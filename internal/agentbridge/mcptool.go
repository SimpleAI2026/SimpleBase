// 文件说明：mcptool.go — 宿主工具的统一形态（MCPTool）与工具集
//
// 用法
//
//	tool := newMCPTool("readonly_sql", "…", true, func(ctx context.Context, in readonlySQLInput) (string, error) { … })
//	set := NewMCPToolSet(tools)
//	out, err := set.Find("readonly_sql")
//
// 调用架构
//
//	[上游] internal/api（run 级 MCP 端点）、internal/agentbridge（工具构建）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/mcptool.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/plan（规划工具适配）
//	[同包] schema.go, tools.go, tools_sandbox.go, skilltool.go, run_tools.go
//
// 主要符号
//
//	type MCPTool struct{…}
//	type MCPToolSet struct{…}
//	func newMCPTool[T any](name, description string, readOnly bool, fn func(context.Context, T) (string, error)) MCPTool
//	func NewMCPToolSet(tools []MCPTool) MCPToolSet
//	func (s MCPToolSet) Find(name string) (MCPTool, bool)
//	func PlanMCPTool(t plan.Tool) MCPTool
//	func WithToolCallID(ctx context.Context, id string) context.Context
//	func ToolCallIDFrom(ctx context.Context) string
//
// 背景：执行内核换成 codex-acp 后，宿主不再把工具装进进程内 Agent，
// 而是经 run 级 MCP 端点（Streamable HTTP）暴露给子进程。工具实现本身不变，
// 只统一收敛到 MCPTool 这一层描述（名字 / 说明 / JSON Schema / 调用函数）。

package agentbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// HasMCPTools 报告工具 ID 列表里是否含 mcp: 引用。
func HasMCPTools(ids []string) bool {
	for _, id := range ids {
		if strings.HasPrefix(id, "mcp:") {
			return true
		}
	}
	return false
}

// MCPTool 是一个可经 MCP 暴露的宿主工具。
type MCPTool struct {
	Name        string
	Description string
	// Schema 是参数的 JSON Schema 原文。
	Schema json.RawMessage
	// ReadOnly 只影响展示与策略提示；真正的拦截在各执行端。
	ReadOnly bool
	// Invoke 执行工具，返回结果文本；出错时返回 error，由 MCP 端点翻成 is_error。
	Invoke func(ctx context.Context, args string) (string, error)
}

// MCPToolSet 是一组工具，按名字查找。
type MCPToolSet struct {
	tools []MCPTool
}

// NewMCPToolSet 构造工具集（保持传入顺序）。
func NewMCPToolSet(tools []MCPTool) MCPToolSet {
	return MCPToolSet{tools: tools}
}

// All 返回全部工具。
func (s MCPToolSet) All() []MCPTool { return s.tools }

// Len 返回工具数量。
func (s MCPToolSet) Len() int { return len(s.tools) }

// Names 返回排序后的工具名（稳定的展示与测试顺序）。
func (s MCPToolSet) Names() []string {
	out := make([]string, 0, len(s.tools))
	for _, t := range s.tools {
		out = append(out, t.Name)
	}
	sort.Strings(out)
	return out
}

// Find 按名字查找工具。
func (s MCPToolSet) Find(name string) (MCPTool, bool) {
	for _, t := range s.tools {
		if t.Name == name {
			return t, true
		}
	}
	return MCPTool{}, false
}

// Remove 返回去掉指定名字后的工具集（用于去重：宿主工具优先）。
func (s MCPToolSet) Remove(names map[string]bool) MCPToolSet {
	if len(names) == 0 {
		return s
	}
	out := make([]MCPTool, 0, len(s.tools))
	for _, t := range s.tools {
		if names[t.Name] {
			continue
		}
		out = append(out, t)
	}
	return MCPToolSet{tools: out}
}

// newMCPTool 由「入参结构体 + 处理函数」构造工具：Schema 由结构体反射生成，
// Invoke 负责把 MCP 传来的 arguments JSON 解成结构体。空参数与 null 视为零值。
func newMCPTool[T any](name, description string, readOnly bool, fn func(ctx context.Context, in T) (string, error)) MCPTool {
	var zero T
	return MCPTool{
		Name:        name,
		Description: description,
		Schema:      schemaFor(zero),
		ReadOnly:    readOnly,
		Invoke: func(ctx context.Context, args string) (string, error) {
			in := zero
			if trimmed := strings.TrimSpace(args); trimmed != "" && trimmed != "null" {
				if err := json.Unmarshal([]byte(trimmed), &in); err != nil {
					return "", fmt.Errorf("invalid arguments for %s: %w", name, err)
				}
			}
			return fn(ctx, in)
		},
	}
}

// PlanMCPTool 把框架无关的规划工具（plan / explore / reflect）适配成 MCPTool。
func PlanMCPTool(t plan.Tool) MCPTool {
	spec := t.Spec()
	return MCPTool{
		Name:        spec.Name,
		Description: spec.Description,
		Schema:      spec.Parameters,
		ReadOnly:    true,
		Invoke:      t.Invoke,
	}
}

// toolCallIDKey 是工具调用 ID 在 context 里的键。
type toolCallIDKey struct{}

// WithToolCallID 把 MCP 侧的调用 ID 放进 context（执行端据此对齐 tool_call 事件与确认）。
func WithToolCallID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, toolCallIDKey{}, id)
}

// ToolCallIDFrom 读出 context 里的工具调用 ID；没有时返回空串。
func ToolCallIDFrom(ctx context.Context) string {
	if id, ok := ctx.Value(toolCallIDKey{}).(string); ok {
		return id
	}
	return ""
}
