// 文件说明：emit_token_test.go — gocloudagent/agentcore 的单元测试（TestEmitTokenAccumulatesThenEmits、TestEmitTokenSkipsEmptyAndToolCallMessages 等）
//
// 用法
//
//	go test ./gocloudagent/agentcore -run 'TestEmitTokenAccumulatesThenEmits|TestEmitTokenSkipsEmptyAndToolCallMessages|TestEmitTokenNilAccAndNilEmit'
//
// 调用架构
//
//	[上游] gocloudagent/cli, gocloudagent/cloudagent, gocloudagent/group, gocloudagent/plan 等 6 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/agentcore/emit_token_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] messages.go, model.go, model_internal_test.go, model_length_test.go, model_stream.go 等 13 个
//
// 主要符号
//
//	TestEmitTokenAccumulatesThenEmits(t *testing.T)
//	TestEmitTokenToolCallMessages(t *testing.T)
//	TestEmitTokenNilAccAndNilEmit(t *testing.T)

package agentcore

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestEmitTokenAccumulatesThenEmits(t *testing.T) {
	var acc strings.Builder
	var seen []string
	emit := func(e ConsumeEvent) {
		// emit 看到的 acc 必须已包含本次内容（先累积、后发事件）。
		seen = append(seen, e.Type+":"+e.Content+"|"+acc.String())
	}
	emitToken(schema.AssistantMessage("hi", nil), emit, &acc)
	if len(seen) != 1 || seen[0] != "token:hi|hi" {
		t.Fatalf("seen=%v", seen)
	}
}

// 原生分片里「正文 + 工具调用」同帧仍不产生 token（避免供应商在末帧重复正文时翻倍）；
// 文本工具协议的「说明 + TOOL_CALL 行」则去掉调用行后作为正文发出并累积（D2）。
func TestEmitTokenToolCallMessages(t *testing.T) {
	var acc strings.Builder
	calls := 0
	emit := func(e ConsumeEvent) { calls++; _ = e }
	emitToken(schema.AssistantMessage("", nil), emit, &acc)
	emitToken(schema.AssistantMessage("text", []schema.ToolCall{{ID: "c"}}), emit, &acc)
	if calls != 0 || acc.Len() != 0 {
		t.Fatalf("native content+calls: calls=%d acc=%q", calls, acc.String())
	}
	var seen string
	emitToken(schema.AssistantMessage("我先看一下。\nTOOL_CALL {\"name\":\"shell\"}\n", []schema.ToolCall{{ID: "c"}}), func(e ConsumeEvent) { seen = e.Content }, &acc)
	if seen != "我先看一下。" || acc.String() != "我先看一下。" {
		t.Fatalf("text protocol prose: seen=%q acc=%q", seen, acc.String())
	}
	emitToken(schema.AssistantMessage("TOOL_CALL {\"name\":\"shell\"}", []schema.ToolCall{{ID: "c"}}), func(ConsumeEvent) { calls++ }, &acc)
	if calls != 0 || acc.String() != "我先看一下。" {
		t.Fatal("call-only message must not emit")
	}
}

func TestEmitTokenNilAccAndNilEmit(t *testing.T) {
	emitToken(schema.AssistantMessage("x", nil), nil, nil) // 不得 panic
	var acc strings.Builder
	emitToken(schema.AssistantMessage("x", nil), nil, &acc)
	if acc.String() != "x" {
		t.Fatalf("acc=%q", acc.String())
	}
	n := 0
	emitToken(schema.AssistantMessage("x", nil), func(ConsumeEvent) { n++ }, nil)
	if n != 1 {
		t.Fatalf("emit calls=%d", n)
	}
}
