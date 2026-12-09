// 文件说明：repl_output.go — REPL 帮助、终端事件渲染与 headless JSON 输出。
//
// 用法
//
//	replEmitter / emitFunc 根据 Options 选择终端或 JSON 输出。
//
// 调用架构
//
//	Run / runREPL → CLIEvent → Stdout / Stderr。
//
// 主要符号
//
//	replHelp / replEmitter / emitFunc / writeJSONEvent / fail / firstLine
package cli

import (
	"encoding/json"
	"fmt"
	"strings"
)

// replHelp 渲染 REPL 内建命令与模板列表。
func replHelp(templates map[string]PromptTemplate) string {
	var b strings.Builder
	b.WriteString("内建命令:\n")
	b.WriteString("  /help            显示本帮助\n")
	b.WriteString("  /session         显示当前会话信息\n")
	b.WriteString("  /compact         压缩上下文（早期对话摘要化，原文仍保留）\n")
	b.WriteString("  /mcp             显示已连接的 MCP 工具\n")
	b.WriteString("  /group [name]    列出群 / 进入群模式（Plan 栅栏分工）；/group status|resume|off\n")
	b.WriteString("  /reply <说明>    回复群轮次里等你处理的任务并继续；/unable [说明] 标记无法处理\n")
	b.WriteString("  /exit, /quit     退出\n")
	if h := promptTemplateHelp(templates); h != "" {
		b.WriteString("\n提示词模板（~/.gocloudagent/prompts/*.md）:\n")
		b.WriteString("  ")
		b.WriteString(strings.ReplaceAll(strings.TrimRight(h, "\n"), "\n", "\n  "))
		b.WriteString("\n")
	}
	b.WriteString("\n其它: @<skill> 是能力授权，与本地的 /<template> 文本展开互不影响。\n")
	return b.String()
}

// replEmitter 在 TTY 上流式渲染：token 直接写，工具调用加前缀。
func replEmitter(opts Options) func(CLIEvent) {
	return func(e CLIEvent) {
		switch e.Type {
		case "token":
			fmt.Fprint(opts.Stdout, e.Content)
		case "tool_call":
			fmt.Fprintf(opts.Stdout, "\n  ▶ %s(%s)\n", e.Name, firstLine(e.Arguments, 160))
		case "tool_result":
			mark := "✓"
			if e.IsError {
				mark = "✗"
			}
			fmt.Fprintf(opts.Stdout, "  %s %s\n", mark, firstLine(e.Content, 200))
		}
	}
}

// emitFunc 在 headless 下的输出：json 模式逐事件一行 JSON，text 模式只写 token。
func emitFunc(opts Options) func(CLIEvent) {
	if opts.JSON {
		return func(e CLIEvent) { writeJSONEvent(opts, e) }
	}
	return func(e CLIEvent) {
		if e.Type == "token" {
			fmt.Fprint(opts.Stdout, e.Content)
		}
	}
}

func writeJSONEvent(opts Options, e CLIEvent) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	fmt.Fprintln(opts.Stdout, string(b))
}

func fail(opts Options, code int, errCode, message string) int {
	if opts.JSON {
		b, _ := json.Marshal(map[string]any{
			"ok":   false,
			"type": "error",
			"error": map[string]any{
				"code": errCode, "message": message,
			},
		})
		fmt.Fprintln(opts.Stderr, string(b))
		return code
	}
	fmt.Fprintf(opts.Stderr, "error: %s: %s\n", errCode, message)
	return code
}

func firstLine(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}
