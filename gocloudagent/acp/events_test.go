// 文件说明：events_test.go — session/update 译码与 endTurn 裁定：token/thinking、工具生命周期、子代理、回放抑制、错误/结束事件
//
// 用法
//
//	GOWORK=off go test ./acp -run 'TestTranslator|TestEndTurn'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/events_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 events.go, profile_codex.go

package acp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// verdictProfile 用固定的 TurnVerdict 覆盖 Profile.ClassifyError。
type verdictProfile struct {
	Profile
	verdict TurnVerdict
}

func (p *verdictProfile) ClassifyError(TurnEnd) TurnVerdict { return p.verdict }

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newTestClock() *testClock               { return &testClock{t: time.Unix(1_700_000_000, 0)} }
func collectorFilter(events []Event, typ EventType) []Event {
	var out []Event
	for _, ev := range events {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

func updateParams(t *testing.T, session string, fields map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]any{"sessionId": session, "update": fields})
	if err != nil {
		t.Fatalf("marshal update: %v", err)
	}
	return b
}

func newTestTranslator(p Profile) (*translator, *[]Event, *testClock) {
	clock := newTestClock()
	var events []Event
	tr := newTranslator(p, func(ev Event) { events = append(events, ev) }, clock.now)
	return tr, &events, clock
}

func TestEndTurnVerdicts(t *testing.T) {
	base := NewCodexProfile(CodexConfig{})
	for _, tc := range []struct {
		name      string
		profile   Profile
		stop      string
		rpcErr    *rpcError
		wantErr   bool
		errCode   string
		errMsg    string
		endReason string
		endCode   string
	}{
		{
			name: "complete", profile: &verdictProfile{Profile: base, verdict: TurnVerdict{Complete: true}},
			stop: StopEndTurn, endReason: "stop",
		},
		{
			name: "canceled", profile: base, stop: StopCancelled, endReason: "canceled",
		},
		{
			name: "max tokens", profile: base, stop: StopMaxTokens,
			wantErr: true, errCode: "agent_error", errMsg: "模型输出达到长度上限",
			endReason: "error", endCode: "agent_error",
		},
		{
			name: "rpc error", profile: base, stop: "", rpcErr: &rpcError{Code: -32000, Message: "boom"},
			wantErr: true, errCode: "agent_error", errMsg: "agent error -32000: boom",
			endReason: "error", endCode: "agent_error",
		},
		{
			name: "verdict code", profile: &verdictProfile{Profile: base, verdict: TurnVerdict{Code: "llm_unauthorized", Message: "bad creds"}},
			stop: StopEndTurn, wantErr: true, errCode: "llm_unauthorized", errMsg: "bad creds",
			endReason: "error", endCode: "llm_unauthorized",
		},
		{
			name: "unknown stop", profile: base, stop: StopRefusal,
			wantErr: true, errCode: "agent_error", errMsg: "agent stopped: refusal",
			endReason: "error", endCode: "agent_error",
		},
		{
			name: "empty stop without error", profile: base, stop: "", endReason: "stop",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, events, _ := newTestTranslator(tc.profile)
			tr.setRoot("sess-1")
			tr.handle(updateParams(t, "sess-1", map[string]any{
				"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "hi"},
			}), "sess-1")
			stored := tr.text.String()
			tr.endTurn(tc.stop, tc.rpcErr)
			errs := collectorFilter(*events, EventError)
			if tc.wantErr {
				if len(errs) != 1 || errs[0].Code != tc.errCode || !strings.Contains(errs[0].Message, tc.errMsg) {
					t.Fatalf("error events = %+v, want code=%s msg~%s", errs, tc.errCode, tc.errMsg)
				}
			} else if len(errs) != 0 {
				t.Fatalf("unexpected error events: %+v", errs)
			}
			ends := collectorFilter(*events, EventEnd)
			if len(ends) != 1 || ends[0].Reason != tc.endReason || ends[0].Code != tc.endCode {
				t.Fatalf("end events = %+v, want reason=%s code=%s", ends, tc.endReason, tc.endCode)
			}
			if tr.text.Len() != 0 || tr.thinking.Len() != 0 {
				t.Fatal("text/thinking buffers must be reset after endTurn")
			}
			if stored != "hi" {
				t.Fatalf("stored text = %q", stored)
			}
		})
	}
}

func TestEndTurnErrorFrameOrderAndMessageCap(t *testing.T) {
	tr, events, _ := newTestTranslator(&verdictProfile{Profile: NewCodexProfile(CodexConfig{}), verdict: TurnVerdict{Code: "custom_error"}})
	for i := 0; i < maxTurnMessages+5; i++ {
		tr.handle(updateParams(t, "", map[string]any{"sessionUpdate": "session_info_update"}), "")
	}
	tr.endTurn(StopEndTurn, nil)
	if len(tr.messages) != 0 {
		t.Fatalf("messages not cleared after endTurn: %d", len(tr.messages))
	}
	// 事件顺序：error 在 end 之前。
	if len(*events) != 2 || (*events)[0].Type != EventError || (*events)[1].Type != EventEnd {
		t.Fatalf("events = %+v, want error then end", *events)
	}
	if (*events)[0].Code != "custom_error" {
		t.Fatalf("code = %q", (*events)[0].Code)
	}
}

func TestTranslatorAdapterMessageCap(t *testing.T) {
	tr, _, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
	for i := 0; i < maxTurnMessages+5; i++ {
		tr.addAdapterMessage("session/info", json.RawMessage(`{"i":1}`))
	}
	if len(tr.messages) != maxTurnMessages {
		t.Fatalf("messages = %d, want cap %d", len(tr.messages), maxTurnMessages)
	}
}

func TestTranslatorTokenThinkingAndUnknownSession(t *testing.T) {
	tr, events, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
	tr.setRoot("sess-1")
	if !tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "hello "},
	}), "sess-1") {
		t.Fatal("root session update rejected")
	}
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentThoughtChunk, "content": map[string]any{"type": "text", "text": "thinking"},
	}), "sess-1")
	// 未知会话一律丢弃。
	if tr.handle(updateParams(t, "other", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "leak"},
	}), "other") {
		t.Fatal("unknown session update accepted")
	}
	// plan 更新被忽略（SimpleBase 用自己的 plan 帧）。
	tr.handle(updateParams(t, "sess-1", map[string]any{"sessionUpdate": UpdatePlan}), "sess-1")
	if len(*events) != 2 {
		t.Fatalf("events = %+v, want token+thinking only", *events)
	}
	if (*events)[0].Type != EventToken || (*events)[0].Content != "hello " {
		t.Fatalf("token event = %+v", (*events)[0])
	}
	if (*events)[1].Type != EventThinking || (*events)[1].Content != "thinking" {
		t.Fatalf("thinking event = %+v", (*events)[1])
	}
	// 非 text 内容块被忽略。
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "image", "text": "x"},
	}), "sess-1")
	if len(*events) != 2 {
		t.Fatalf("non-text content emitted: %+v", *events)
	}
}

func TestTranslatorToolLifecycleProgressResult(t *testing.T) {
	tr, events, clock := newTestTranslator(NewCodexProfile(CodexConfig{}))
	tr.setRoot("sess-1")
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute",
		"status": StatusInProgress, "rawInput": map[string]any{"command": "echo hi"},
	}), "sess-1")
	calls := collectorFilter(*events, EventToolCall)
	if len(calls) != 1 || calls[0].Name != "commandExecution" || !strings.Contains(calls[0].Arguments, "echo hi") {
		t.Fatalf("tool_call events = %+v", calls)
	}
	// 5 秒后仍未完成 -> tool_progress。
	clock.advance(6 * time.Second)
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusInProgress,
	}), "sess-1")
	prog := collectorFilter(*events, EventToolProgress)
	if len(prog) != 1 || prog[0].ElapsedMS < 6000 || prog[0].Name != "commandExecution" {
		t.Fatalf("tool_progress = %+v", prog)
	}
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted, "rawOutput": "hi\n",
	}), "sess-1")
	results := collectorFilter(*events, EventToolResult)
	if len(results) != 1 || results[0].Content != "hi\n" || results[0].IsError || results[0].DurationMS < 6000 {
		t.Fatalf("tool_result = %+v", results)
	}
	// 同一 toolCallId 的后续 pending 更新不应再发事件。
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusPending,
	}), "sess-1")
	if len(collectorFilter(*events, EventToolResult)) != 1 {
		t.Fatal("completed tool emitted again")
	}
}

func TestTranslatorToolResultTruncationAndFailure(t *testing.T) {
	tr, events, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
	tr.setRoot("sess-1")
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute",
		"status": StatusInProgress, "rawInput": map[string]any{"command": "cat big"},
	}), "sess-1")
	big := strings.Repeat("x", maxToolResultBytes+100)
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusFailed, "rawOutput": big,
	}), "sess-1")
	results := collectorFilter(*events, EventToolResult)
	if len(results) != 1 || !results[0].Truncated || !results[0].IsError || len(results[0].Content) != maxToolResultBytes {
		t.Fatalf("truncated result = %+v len=%d", results, len(results[0].Content))
	}
}

func TestTranslatorDiffsMergeAndSubagentNesting(t *testing.T) {
	tr, events, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
	tr.setRoot("sess-1")
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "edit", "kind": "edit", "status": StatusInProgress,
		"rawInput": map[string]any{"changes": map[string]any{"path": "a.go"}},
	}), "sess-1")
	content := []map[string]any{
		{"type": "diff", "path": "a.go", "oldText": "x", "newText": "y", "_meta": map[string]any{"kind": "modify"}},
		{"type": "diff", "path": "b.go"},
		{"type": "diff", "path": "a.go"},
	}
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted, "content": content,
	}), "sess-1")
	results := collectorFilter(*events, EventToolResult)
	if len(results) != 1 || len(results[0].Diffs) != 2 {
		t.Fatalf("diff result = %+v", results)
	}
	if results[0].Diffs[0].Path != "a.go" || results[0].Diffs[0].Kind != "modify" || results[0].Diffs[1].Path != "b.go" {
		t.Fatalf("diffs = %+v", results[0].Diffs)
	}

	// 子代理：登记子会话后，其工具调用带父调用 id；未知会话被丢弃。
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateSubagent, "sessionId": "sess-1:sub", "description": "explore",
	}), "sess-1")
	subCalls := collectorFilter(*events, EventToolCall)
	if len(subCalls) < 2 || subCalls[len(subCalls)-1].Name != "subagent" {
		t.Fatalf("subagent tool call missing: %+v", subCalls)
	}
	tr.handle(updateParams(t, "sess-1:sub", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "c9", "title": "read", "kind": "read", "status": StatusInProgress,
	}), "sess-1:sub")
	var nested bool
	for _, ev := range collectorFilter(*events, EventToolCall) {
		if ev.CallID == "c9" && ev.ParentCallID == "sess-1:sub" {
			nested = true
		}
	}
	if !nested {
		t.Fatalf("child tool call not nested: %+v", *events)
	}
	before := len(*events)
	tr.handle(updateParams(t, "unknown:sub", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "c10", "title": "read", "kind": "read", "status": StatusInProgress,
	}), "unknown:sub")
	if len(*events) != before {
		t.Fatal("unknown subagent session emitted events")
	}
}

func TestTranslatorUsageAndReplaySuppression(t *testing.T) {
	tr, events, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
	tr.setRoot("sess-1")
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateUsage, "inputTokens": 5, "outputTokens": 3, "cachedReadTokens": 1, "reasoningTokens": 2,
	}), "sess-1")
	tr.addUsage(Usage{PromptTokens: 1, CompletionTokens: 1})
	u := tr.usage()
	if u.PromptTokens != 6 || u.CompletionTokens != 4 || u.CachedTokens != 1 || u.ReasoningTokens != 2 {
		t.Fatalf("usage = %+v", u)
	}

	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "before"},
	}), "sess-1")
	tr.setReplaying(true)
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "hidden"},
	}), "sess-1")
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateToolCall, "toolCallId": "h1", "title": "shell", "kind": "execute",
		"status": StatusInProgress, "rawInput": map[string]any{"command": "x"},
	}), "sess-1")
	count := len(*events)
	tr.setReplaying(false)
	if tr.text.Len() != 0 || tr.thinking.Len() != 0 || len(tr.tools) != 0 || len(tr.messages) != 0 {
		t.Fatal("setReplaying(false) did not reset translator state")
	}
	if len(*events) != count {
		t.Fatal("replay emitted events")
	}
	tr.handle(updateParams(t, "sess-1", map[string]any{
		"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "after"},
	}), "sess-1")
	if tr.text.String() != "after" {
		t.Fatalf("text after replay = %q", tr.text.String())
	}
}

func TestToolUpdateHelpers(t *testing.T) {
	if got := contentText(json.RawMessage(`{"type":"text","text":"hi"}`)); got != "hi" {
		t.Fatalf("contentText = %q", got)
	}
	if got := contentText(json.RawMessage(`{"type":"image","text":"hi"}`)); got != "" {
		t.Fatalf("non-text contentText = %q", got)
	}
	if hasInput(map[string]any{}) || hasInput(nil) || !hasInput(map[string]any{"a": 1}) || !hasInput("raw") {
		t.Fatal("hasInput semantics broken")
	}
	u := toolUpdateFrom(sessionUpdate{
		ToolCallID: "c", Title: "t", Kind: "execute", Status: StatusCompleted,
		RawInput: json.RawMessage(`{"x":1}`), RawOutput: json.RawMessage(`"out"`),
		Content: json.RawMessage(`[{"type":"content","text":"ok"}]`),
		Meta:    json.RawMessage(`{"k":"v"}`),
	})
	if u.ToolCallID != "c" || u.Title != "t" || len(u.Content) != 1 || u.Content[0].Text != "ok" || u.Meta["k"] != "v" {
		t.Fatalf("toolUpdateFrom = %+v", u)
	}
}

// TestTranslatorKernelNoticeNeverEntersReply 覆盖 A-08：codex 内核的模型元数据告警经 agent_message_chunk
// 到达时，只进 warn 日志，不进 token 帧与累计正文；正文原样保留，且只在本轮起点判定。
func TestTranslatorKernelNoticeNeverEntersReply(t *testing.T) {
	const warn = "Model metadata for `deepseek-flash` not found. Defaulting to fallback metadata; this can degrade performance and cause issues."
	chunk := func(text string) map[string]any {
		return map[string]any{"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text}}
	}
	newT := func() (*translator, *[]Event, *[]string) {
		tr, events, _ := newTestTranslator(NewCodexProfile(CodexConfig{}))
		tr.setRoot("s")
		var warns []string
		tr.warn = func(msg string, _ error) { warns = append(warns, msg) }
		return tr, events, &warns
	}
	tokens := func(events []Event) string {
		var b strings.Builder
		for _, ev := range collectorFilter(events, EventToken) {
			b.WriteString(ev.Content)
		}
		return b.String()
	}

	t.Run("告警先于正文且各自成块", func(t *testing.T) {
		tr, events, warns := newT()
		tr.handle(updateParams(t, "s", chunk(warn)), "s")
		tr.handle(updateParams(t, "s", chunk("OK")), "s")
		if got := tr.text.String(); got != "OK" {
			t.Fatalf("accumulated text = %q, want OK", got)
		}
		if got := tokens(*events); got != "OK" {
			t.Fatalf("token frames = %q, want OK", got)
		}
		if len(*warns) != 1 || !strings.Contains((*warns)[0], "deepseek-flash") {
			t.Fatalf("warns = %v, want one kernel notice log", *warns)
		}
	})

	t.Run("告警与正文同块", func(t *testing.T) {
		tr, events, warns := newT()
		tr.handle(updateParams(t, "s", chunk(warn+"OK")), "s")
		if tr.text.String() != "OK" || tokens(*events) != "OK" || len(*warns) != 1 {
			t.Fatalf("text=%q tokens=%q warns=%v", tr.text.String(), tokens(*events), *warns)
		}
	})

	t.Run("纯告警块不产生任何 token 帧", func(t *testing.T) {
		tr, events, _ := newT()
		tr.handle(updateParams(t, "s", chunk(warn)), "s")
		if n := len(collectorFilter(*events, EventToken)); n != 0 || tr.text.Len() != 0 {
			t.Fatalf("token frames=%d text=%q, want none", n, tr.text.String())
		}
	})

	t.Run("正文中段的相似文字原样保留", func(t *testing.T) {
		tr, events, warns := newT()
		tr.handle(updateParams(t, "s", chunk("下面是原文：")), "s")
		tr.handle(updateParams(t, "s", chunk(warn)), "s")
		want := "下面是原文：" + warn
		if tr.text.String() != want || tokens(*events) != want || len(*warns) != 0 {
			t.Fatalf("text=%q tokens=%q warns=%v, want verbatim", tr.text.String(), tokens(*events), *warns)
		}
	})

	t.Run("无告警时与原行为一致", func(t *testing.T) {
		tr, events, warns := newT()
		tr.handle(updateParams(t, "s", chunk("hello ")), "s")
		tr.handle(updateParams(t, "s", chunk("world")), "s")
		if tr.text.String() != "hello world" || tokens(*events) != "hello world" || len(*warns) != 0 {
			t.Fatalf("text=%q tokens=%q warns=%v", tr.text.String(), tokens(*events), *warns)
		}
	})

	t.Run("下一轮起点重新判定", func(t *testing.T) {
		tr, events, warns := newT()
		tr.handle(updateParams(t, "s", chunk("first")), "s")
		tr.endTurn("end_turn", nil)
		*events = nil
		tr.handle(updateParams(t, "s", chunk(warn+"second")), "s")
		if tr.text.String() != "second" || tokens(*events) != "second" || len(*warns) != 1 {
			t.Fatalf("text=%q tokens=%q warns=%v", tr.text.String(), tokens(*events), *warns)
		}
	})

	t.Run("没有 NoticeClassifier 的 Profile 不受影响", func(t *testing.T) {
		tr, events, _ := newTestTranslator(&verdictProfile{Profile: nil})
		tr.setRoot("s")
		tr.handle(updateParams(t, "s", chunk(warn)), "s")
		if tokens(*events) != warn {
			t.Fatalf("tokens=%q, want verbatim for profiles without a classifier", tokens(*events))
		}
	})
}
