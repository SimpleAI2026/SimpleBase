// 文件说明：render_test.go — 事件渲染（文本模式与 JSONL 模式）的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/render_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/acp（事件类型）
//	[同包] render.go
//
// 主要符号
//
//	func TestRendererTextMode(t *testing.T)
//	func TestRendererJSONMode(t *testing.T)

package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
)

// TestRendererTextMode 覆盖文本模式的落点约定：正文进 stdout，诊断进 stderr。
func TestRendererTextMode(t *testing.T) {
	var out, errBuf bytes.Buffer
	r := newRenderer(&out, &errBuf, false)
	r.Event(acp.Event{Type: acp.EventToken, Content: "hello"})
	r.Event(acp.Event{Type: acp.EventThinking, Content: "pondering"})
	r.Event(acp.Event{Type: acp.EventToolCall, Name: "shell", Arguments: `{"command":"ls"}`})
	r.Event(acp.Event{Type: acp.EventToolResult, Name: "shell", Content: "a\nb"})
	r.Event(acp.Event{Type: acp.EventGuardrail, GuardrailKind: "warn", GuardrailCount: 4, GuardrailTool: "shell"})
	r.Event(acp.Event{Type: acp.EventError, Code: "boom", Message: "went wrong"})
	r.Event(acp.Event{Type: acp.EventEnd, Reason: "stop"})
	r.Finish()

	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("stdout = %q, want the assistant text", out.String())
	}
	for _, want := range []string{"[thinking]", "[tool] shell", "[tool-result] shell", "[guardrail] warn", "[error] boom", "[end] stop"} {
		if !strings.Contains(errBuf.String(), want) {
			t.Fatalf("stderr = %q, want %q", errBuf.String(), want)
		}
	}
}

// TestRendererJSONMode 覆盖 JSONL 模式：每行一个事件对象。
func TestRendererJSONMode(t *testing.T) {
	var out, errBuf bytes.Buffer
	r := newRenderer(&out, &errBuf, true)
	r.Event(acp.Event{Type: acp.EventToken, Content: "hi"})
	r.Event(acp.Event{Type: acp.EventToolCall, CallID: "c1", Name: "shell", Arguments: "{}"})
	r.Event(acp.Event{Type: acp.EventEnd, Reason: "stop"})

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("json lines = %d, want 3 (%q)", len(lines), out.String())
	}
	wantTypes := []string{"token", "tool_call", "end"}
	for i, line := range lines {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("line %d is not JSON: %v", i, err)
		}
		if row["type"] != wantTypes[i] {
			t.Fatalf("line %d type = %v, want %v", i, row["type"], wantTypes[i])
		}
	}
	if errBuf.Len() != 0 {
		t.Fatalf("stderr = %q, want empty in json mode", errBuf.String())
	}
}
