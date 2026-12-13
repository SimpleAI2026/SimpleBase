// 文件说明：render.go — 把 acp.Event 渲染到终端（文本模式）或 stdout（JSONL 模式）
//
// 用法
//
//	r := newRenderer(stdout, stderr, false)
//	r.Event(ev)          // 逐条渲染
//	r.Finish()            // 收尾（补换行）
//
// 调用架构
//
//	[上游] gocloudagent/cli（command.go / repl.go / group_runner.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/render.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（事件类型）、gocloudagent/agentcore
//	[同包] acp.go, command.go, repl.go
//
// 主要符号
//
//	type renderer struct{…}
//	type jsonEvent struct{…}
//	func newRenderer(out, errw io.Writer, jsonMode bool) *renderer
//	func (r *renderer) Event(ev acp.Event)
//	func (r *renderer) Finish()
//
// 流式约定：助手正文写 stdout（可直接管道给别的命令），诊断信息
//（思考 / 工具 / 护栏 / 错误）写 stderr；JSON 模式下所有事件写 stdout。

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// renderer 渲染 ACP 事件。
type renderer struct {
	out      io.Writer
	errw     io.Writer
	jsonMode bool
	// streaming 表示上一次输出的是助手正文（决定是否需要先换行）。
	streaming bool
}

// newRenderer 构造渲染器。
func newRenderer(out, errw io.Writer, jsonMode bool) *renderer {
	if out == nil {
		out = io.Discard
	}
	if errw == nil {
		errw = io.Discard
	}
	return &renderer{out: out, errw: errw, jsonMode: jsonMode}
}

// Event 渲染一条事件。
func (r *renderer) Event(ev acp.Event) {
	if r.jsonMode {
		r.jsonEvent(ev)
		return
	}
	switch ev.Type {
	case acp.EventToken:
		fmt.Fprint(r.out, ev.Content)
		r.streaming = true
	case acp.EventThinking:
		r.breakLine()
		fmt.Fprintf(r.errw, "[thinking] %s\n", oneLine(ev.Content))
	case acp.EventToolCall:
		r.breakLine()
		fmt.Fprintf(r.errw, "[tool] %s %s\n", ev.Name, compactArgs(ev.Arguments))
	case acp.EventToolResult:
		r.breakLine()
		note := ""
		if ev.IsError {
			note = " (error)"
		}
		if ev.Truncated {
			note += " (truncated)"
		}
		fmt.Fprintf(r.errw, "[tool-result] %s%s %s\n", ev.Name, note, oneLine(ev.Content))
	case acp.EventToolProgress:
		// 进度帧在终端上是噪声，只在 JSON 模式输出。
	case acp.EventGuardrail:
		r.breakLine()
		fmt.Fprintf(r.errw, "[guardrail] %s tool=%s count=%d %s\n",
			ev.GuardrailKind, ev.GuardrailTool, ev.GuardrailCount, oneLine(ev.Message))
	case acp.EventError:
		r.breakLine()
		fmt.Fprintf(r.errw, "[error] %s: %s\n", ev.Code, agentcore.RedactSecrets(ev.Message))
	case acp.EventEnd:
		r.breakLine()
		if ev.Code != "" {
			fmt.Fprintf(r.errw, "[end] %s (%s)\n", ev.Reason, ev.Code)
		} else {
			fmt.Fprintf(r.errw, "[end] %s\n", ev.Reason)
		}
	}
}

// Finish 收尾：补一个换行，避免助手正文与下一个提示符黏在一起。
func (r *renderer) Finish() {
	if r.jsonMode {
		return
	}
	r.breakLine()
}

// breakLine 在助手正文之后补换行。
func (r *renderer) breakLine() {
	if !r.streaming {
		return
	}
	fmt.Fprintln(r.out)
	r.streaming = false
}

// jsonEvent 是 JSONL 模式的一行。
type jsonEvent struct {
	Type           string `json:"type"`
	Content        string `json:"content,omitempty"`
	CallID         string `json:"call_id,omitempty"`
	Name           string `json:"name,omitempty"`
	Arguments      string `json:"arguments,omitempty"`
	ParentCallID   string `json:"parent_call_id,omitempty"`
	IsError        bool   `json:"is_error,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	ElapsedMS      int64  `json:"elapsed_ms,omitempty"`
	Code           string `json:"code,omitempty"`
	Message        string `json:"message,omitempty"`
	Reason         string `json:"reason,omitempty"`
	GuardrailKind  string `json:"guardrail_kind,omitempty"`
	GuardrailCount int    `json:"guardrail_count,omitempty"`
	GuardrailTool  string `json:"guardrail_tool,omitempty"`
}

// jsonEvent 以 JSONL 输出一条事件。
func (r *renderer) jsonEvent(ev acp.Event) {
	row := jsonEvent{
		Type:           string(ev.Type),
		Content:        ev.Content,
		CallID:         ev.CallID,
		Name:           ev.Name,
		Arguments:      ev.Arguments,
		ParentCallID:   ev.ParentCallID,
		IsError:        ev.IsError,
		Truncated:      ev.Truncated,
		DurationMS:     ev.DurationMS,
		ElapsedMS:      ev.ElapsedMS,
		Code:           ev.Code,
		Message:        agentcore.RedactSecrets(ev.Message),
		Reason:         ev.Reason,
		GuardrailKind:  ev.GuardrailKind,
		GuardrailCount: ev.GuardrailCount,
		GuardrailTool:  ev.GuardrailTool,
	}
	b, err := json.Marshal(row)
	if err != nil {
		return
	}
	fmt.Fprintln(r.out, string(b))
}

// oneLine 把多行文本压成一行（终端诊断用）。
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(agentcore.Truncate(s, 400))
}

// compactArgs 压缩工具入参：单行、限长。
func compactArgs(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return oneLine(s)
}
