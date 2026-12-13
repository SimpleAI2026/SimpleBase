// 文件说明：agent_e2e_stream_test.go — internal/api 的单元测试（TestAgentE2EPlainStreamIsRealStream、TestAgentE2ETextProtocolToolRoundtrip 等）
//
// 用法
//
//	go test ./internal/api -run 'TestAgentE2EPlainStreamIsRealStream|TestAgentE2ETextProtocolToolRoundtrip|TestAgentE2ENativeToolRoundtrip|TestAgentE2EAutoFallbackOnToolsUnsupported'
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agent_e2e_stream_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//
// 主要符号
//
//	plainChatScript(blocks int, delay time.Duration) fakellm.Script
//	TestAgentE2EPlainStreamIsRealStream(t *testing.T)
//	TestAgentE2ETextProtocolToolRoundtrip(t *testing.T)
//	TestAgentE2ENativeToolRoundtrip(t *testing.T)
//	TestAgentE2EAutoFallbackOnToolsUnsupported(t *testing.T)
//	TestAgentE2ETwoTurnMemoryCarriesHistory(t *testing.T)

package agenthttp

// agent_e2e_stream_test.go：全链路流式回归（真 SSE + usage 落库）。
//
// 工具往返 / 文本协议降级 / 多轮记忆已随执行内核换成 codex-acp 而移出宿主：
// 那些能力由 gocloudagent/acp 的 fake agent 用例覆盖，这里只保留宿主的 SSE 契约。

import (
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/testutil/fakellm"
)

// plainChatScript 构造逐块输出的纯对话剧本。
func plainChatScript(blocks int, delay time.Duration) fakellm.Script {
	steps := make([]fakellm.Step, 0, blocks+2)
	for i := 0; i < blocks; i++ {
		steps = append(steps, fakellm.Step{Content: "hello块", Delay: delay})
	}
	steps = append(steps, fakellm.Step{FinishReason: "stop"}, fakellm.Step{PromptTokens: 11, CompletionTokens: 7, ReasoningTokens: 2})
	return fakellm.Script{Steps: steps}
}

// E01：纯对话流式——真流式回归（V1）。fake 每块 50ms 输出 5 块，
// 断言 token 帧数 ≥5（而非聚合后 1 帧）。
func TestAgentE2EPlainStreamIsRealStream(t *testing.T) {
	hs := newAgentHarness(t, nil, plainChatScript(5, 50*time.Millisecond))
	threadID := hs.createThread(t)
	events := hs.createRun(t, threadID, "打个招呼", nil)

	tokens := eventsOf(events, "token")
	if len(tokens) < 5 {
		t.Fatalf("expected >=5 token frames (real streaming), got %d: %+v", len(tokens), events)
	}
	var full strings.Builder
	for _, ev := range tokens {
		full.WriteString(ev.Content)
	}
	if !strings.Contains(full.String(), "hello") {
		t.Fatalf("content=%q", full.String())
	}
	// 帧序：run → token… → usage → end。
	if events[0].Type != "run" || events[len(events)-1].Type != "end" {
		t.Fatalf("frame order: first=%s last=%s", events[0].Type, events[len(events)-1].Type)
	}
	usage := eventsOf(events, "usage")
	if len(usage) != 1 || usage[0].PromptTokens != 11 || usage[0].CompletionTokens != 7 {
		t.Fatalf("usage=%+v", usage)
	}
}
