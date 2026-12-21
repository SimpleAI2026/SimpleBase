// 文件说明：oai_responses_test.go — internal/api 的单元测试（TestRespInputString、TestRespInputItemsToMessages 等）
//
// 用法
//
//	go test ./internal/api -run 'TestRespInputString|TestRespInputItemsToMessages|TestRespToolsAndToolChoice|TestRespRejectsUnsupported'
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/oai_responses_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//
// 主要符号
//
//	postResponses(t *testing.T, e *echo.Echo, body string) *httptest.ResponseRecorder
//	setupResponsesRouter(t *testing.T, h *LLMHandler) *echo.Echo
//	sseEvents(t *testing.T, body string) []struct{ Name, Data string }
//	TestRespInputString(t *testing.T)
//	TestRespInputItemsToMessages(t *testing.T)
//	TestRespToolsAndToolChoice(t *testing.T)
//	TestRespRejectsUnsupported(t *testing.T)
//	TestRespNonStreamShape(t *testing.T)
//	... 另有 13 个顶层符号

package llmhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/voocel/litellm/providers"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

func postResponses(t *testing.T, e *echo.Echo, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func setupResponsesRouter(t *testing.T, h *LLMHandler) *echo.Echo {
	t.Helper()
	e := setupLLMRouter(t, h, true, true)
	e.POST("/v1/responses", h.Responses)
	return e
}

// sseEvents 把 Responses 的 SSE 拆成 (event 名, data) 列表。
func sseEvents(t *testing.T, body string) []struct{ Name, Data string } {
	t.Helper()
	var out []struct{ Name, Data string }
	for _, block := range strings.Split(strings.TrimSpace(body), "\n\n") {
		var name, data string
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			}
		}
		if name != "" {
			out = append(out, struct{ Name, Data string }{name, data})
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 请求转换
// ---------------------------------------------------------------------------

func TestRespInputString(t *testing.T) {
	svc := &fakeLLMSvc{}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"model":"m","instructions":"be brief","input":"hi","max_output_tokens":7,"temperature":0.2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	got := svc.lastReq
	if len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.Messages[0].Content != "be brief" ||
		got.Messages[1].Role != "user" || got.Messages[1].Content != "hi" {
		t.Fatalf("messages=%+v", got.Messages)
	}
	if got.Model != "m" || *got.MaxTokens != 7 || *got.Temperature != 0.2 {
		t.Fatalf("scalars=%+v", got)
	}
}

// Responses 默认输出上限：未指定时回填，显式值优先，配置 0 不回填；chat 路径不受影响。
func TestRespDefaultMaxOutputTokens(t *testing.T) {
	for _, tc := range []struct {
		name       string
		defaultMax int
		body       string
		want       int
	}{
		{"backfills default", 8192, `{"input":"hi"}`, 8192},
		{"explicit value wins", 8192, `{"input":"hi","max_output_tokens":2048}`, 2048},
		{"zero disables backfill", 0, `{"input":"hi"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeLLMSvc{}
			h := NewLLMHandler(svc, nil, nil, nil, tc.defaultMax)
			e := setupResponsesRouter(t, h)
			rec := postResponses(t, e, `{"model":"m",`+strings.TrimPrefix(tc.body, `{`))
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
			}
			got := svc.lastReq.MaxTokens
			if tc.want == 0 {
				if got != nil {
					t.Fatalf("max_tokens = %d, want omitted", *got)
				}
				return
			}
			if got == nil || *got != tc.want {
				t.Fatalf("max_tokens = %v, want %d", got, tc.want)
			}
		})
	}
}

func TestChatCompletionsIgnoresResponsesDefaultMaxTokens(t *testing.T) {
	svc := &fakeLLMSvc{}
	e := setupLLMRouter(t, NewLLMHandler(svc, nil, nil, nil, 8192), true, true)
	rec := doRequest(e, http.MethodPost, "/v1/chat/completions", oaiChatRequest{
		Model: "m", Messages: userMsg("hi"),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	if svc.lastReq.MaxTokens != nil {
		t.Fatalf("chat path must keep max_tokens forwarded as-is, got %d", *svc.lastReq.MaxTokens)
	}
}

// 数组形态：简写消息、内容块、developer 角色、reasoning 被忽略、工具往返。
func TestRespInputItemsToMessages(t *testing.T) {
	svc := &fakeLLMSvc{}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"input":[
	  {"role":"developer","content":"rules"},
	  {"type":"message","role":"user","content":[{"type":"input_text","text":"run "},{"type":"input_text","text":"pwd"}]},
	  {"type":"reasoning","id":"rs_1","summary":[]},
	  {"type":"function_call","call_id":"c1","name":"shell","arguments":"{\"command\":\"pwd\"}"},
	  {"type":"function_call","call_id":"c2","name":"shell","arguments":""},
	  {"type":"function_call_output","call_id":"c1","output":"/tmp"},
	  {"type":"function_call_output","call_id":"c2","output":[{"type":"input_text","text":"done"}]},
	  {"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}
	]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	m := svc.lastReq.Messages
	if len(m) != 6 {
		t.Fatalf("messages(%d)=%+v", len(m), m)
	}
	if m[0].Role != "system" || m[0].Content != "rules" {
		t.Fatalf("developer must map to system: %+v", m[0])
	}
	if m[1].Role != "user" || m[1].Content != "run pwd" {
		t.Fatalf("content parts must be joined: %+v", m[1])
	}
	// 两个紧邻的 function_call 合并进同一条 assistant 消息，arguments 为空补 {}。
	if m[2].Role != "assistant" || len(m[2].ToolCalls) != 2 || m[2].ToolCalls[0].ID != "c1" ||
		m[2].ToolCalls[0].Arguments != `{"command":"pwd"}` || m[2].ToolCalls[1].Arguments != "{}" {
		t.Fatalf("parallel calls must merge into one assistant message: %+v", m[2])
	}
	if m[3].Role != "tool" || m[3].ToolCallID != "c1" || m[3].Content != "/tmp" {
		t.Fatalf("tool output 1: %+v", m[3])
	}
	if m[4].Role != "tool" || m[4].ToolCallID != "c2" || m[4].Content != "done" {
		t.Fatalf("tool output 2 (content parts): %+v", m[4])
	}
	if m[5].Role != "assistant" || m[5].Content != "ok" {
		t.Fatalf("assistant message: %+v", m[5])
	}
}

// 空 assistant message（仅工具调用 / 仅推理轮次由 Codex 带出）必须丢弃，否则 chat 上游 400。
func TestRespInputDropsEmptyAssistantMessage(t *testing.T) {
	svc := &fakeLLMSvc{}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"input":[
	  {"role":"user","content":"go"},
	  {"type":"message","role":"assistant","content":[]},
	  {"type":"message","role":"assistant","content":[{"type":"output_text","text":""}]},
	  {"type":"function_call","call_id":"c1","name":"shell","arguments":"{}"},
	  {"type":"function_call_output","call_id":"c1","output":"ok"},
	  {"type":"reasoning","id":"rs_1","summary":[]},
	  {"type":"message","role":"assistant","content":[]}
	]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	m := svc.lastReq.Messages
	if len(m) != 3 || m[0].Role != "user" || m[1].Role != "assistant" || len(m[1].ToolCalls) != 1 ||
		m[2].Role != "tool" || m[2].ToolCallID != "c1" {
		t.Fatalf("empty assistant messages must be dropped and tool call kept: %+v", m)
	}
	for i, msg := range m {
		if msg.Role == "assistant" && msg.Content == "" && len(msg.ToolCalls) == 0 {
			t.Fatalf("message %d is an invalid empty assistant message: %+v", i, m)
		}
	}
}

// Responses 的工具声明是平铺的，tool_choice 的函数选择也是平铺的；都要转成 chat 形状。
func TestRespToolsAndToolChoice(t *testing.T) {
	svc := &fakeLLMSvc{}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"input":"x",
	  "tools":[{"type":"function","name":"shell","description":"run","parameters":{"type":"object","properties":{"command":{"type":"string"}}}}],
	  "tool_choice":{"type":"function","name":"shell"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	got := svc.lastReq
	if len(got.Tools) != 1 || got.Tools[0].Name != "shell" || got.Tools[0].Description != "run" ||
		!strings.Contains(string(got.Tools[0].Parameters), `"command"`) {
		t.Fatalf("tools=%+v", got.Tools)
	}
	var choice struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(got.ToolChoice, &choice); err != nil || choice.Type != "function" || choice.Function.Name != "shell" {
		t.Fatalf("tool_choice must be converted to the chat shape: %s err=%v", got.ToolChoice, err)
	}

	for _, c := range []string{`"auto"`, `"none"`, `"required"`} {
		svc := &fakeLLMSvc{}
		e := setupResponsesRouter(t, &LLMHandler{svc: svc})
		rec := postResponses(t, e, `{"input":"x","tools":[{"type":"function","name":"t"}],"tool_choice":`+c+`}`)
		if rec.Code != http.StatusOK || string(svc.lastReq.ToolChoice) != c {
			t.Fatalf("tool_choice %s: status=%d got=%s", c, rec.Code, svc.lastReq.ToolChoice)
		}
	}
}

// 不支持的用法一律 400 + OpenAI 错误信封，且不会触达上游。
func TestRespRejectsUnsupported(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"previous_response_id", `{"input":"x","previous_response_id":"resp_1"}`, "previous_response_id is not supported"},
		{"conversation", `{"input":"x","conversation":"conv_1"}`, "conversation is not supported"},
		{"background", `{"input":"x","background":true}`, "background mode is not supported"},
		{"structured_output", `{"input":"x","text":{"format":{"type":"json_schema"}}}`, "structured outputs are unavailable"},
		{"builtin_tool", `{"input":"x","tools":[{"type":"web_search"}]}`, "tools[0].type must be"},
		{"empty_tool_name", `{"input":"x","tools":[{"type":"function","name":" "}]}`, "name must not be empty"},
		{"missing_input", `{"model":"m"}`, "input is required"},
		{"null_input", `{"input":null}`, "input is required"},
		{"bad_input_type", `{"input":42}`, "input must be a string or an array"},
		{"empty_input_array", `{"input":[]}`, "input must not be empty"},
		{"image_part", `{"input":[{"role":"user","content":[{"type":"input_image","image_url":"http://x/a.png"}]}]}`, "text only"},
		{"unknown_item", `{"input":[{"type":"file_search_call"}]}`, "is not supported"},
		{"bad_role", `{"input":[{"role":"tool","content":"x"}]}`, "is not supported"},
		{"call_without_id", `{"input":[{"type":"function_call","name":"t"}]}`, "requires call_id and name"},
		{"output_without_id", `{"input":[{"type":"function_call_output","output":"x"}]}`, "requires call_id"},
		{"bad_choice", `{"input":"x","tools":[{"type":"function","name":"t"}],"tool_choice":"sometimes"}`, "tool_choice must be"},
		{"choice_without_tools", `{"input":"x","tool_choice":"required"}`, "requires tools"},
		{"allowed_tools_choice", `{"input":"x","tools":[{"type":"function","name":"t"}],"tool_choice":{"type":"allowed_tools"}}`, "tool_choice object must be"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeLLMSvc{}
			e := setupResponsesRouter(t, &LLMHandler{svc: svc})
			rec := postResponses(t, e, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
			}
			assertOAIError(t, rec.Body.String(), "invalid_request_error", "invalid_request")
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("message should mention %q: %s", tc.want, rec.Body.String())
			}
			if len(svc.lastReq.Messages) != 0 {
				t.Fatalf("an invalid request must not reach the model: %+v", svc.lastReq)
			}
		})
	}
	t.Run("bad_json", func(t *testing.T) {
		e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{}})
		rec := postResponses(t, e, `{`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rec.Code)
		}
		assertOAIError(t, rec.Body.String(), "invalid_request_error", "invalid_request")
	})
	t.Run("missing_project", func(t *testing.T) {
		h := &LLMHandler{svc: &fakeLLMSvc{}}
		e := setupLLMRouter(t, h, false, true)
		e.POST("/v1/responses", h.Responses)
		if rec := postResponses(t, e, `{"input":"x"}`); rec.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d", rec.Code)
		}
	})
}

// ---------------------------------------------------------------------------
// 非流式响应
// ---------------------------------------------------------------------------

func TestRespNonStreamShape(t *testing.T) {
	svc := &fakeLLMSvc{resp: httpkit.LLMResponse{
		Content: "hello", Model: "up-model", FinishReason: "stop",
		Usage: httpkit.LLMTokenUsage{PromptTokens: 3, CompletionTokens: 4, ReasoningTokens: 1},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"model":"req-model","instructions":"sys","input":"hi","temperature":0.5,"metadata":{"k":"v"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["object"] != "response" || raw["status"] != "completed" || !strings.HasPrefix(raw["id"].(string), "resp_") {
		t.Fatalf("envelope=%s", rec.Body.String())
	}
	// 官方 SDK 的响应模型把这些字段当必填：缺失会解析失败。
	for _, k := range []string{"created_at", "model", "output", "parallel_tool_calls", "tool_choice", "tools", "usage", "metadata", "error", "incomplete_details", "instructions", "temperature", "top_p"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("response object must carry %q: %s", k, rec.Body.String())
		}
	}
	if raw["model"] != "up-model" {
		t.Fatalf("model should report what actually ran, got %v", raw["model"])
	}
	if raw["instructions"] != "sys" || raw["tool_choice"] != "auto" || raw["error"] != nil || raw["incomplete_details"] != nil {
		t.Fatalf("echoed fields wrong: %s", rec.Body.String())
	}
	out := raw["output"].([]any)
	if len(out) != 1 {
		t.Fatalf("output=%v", out)
	}
	msg := out[0].(map[string]any)
	part := msg["content"].([]any)[0].(map[string]any)
	if msg["type"] != "message" || msg["role"] != "assistant" || msg["status"] != "completed" ||
		part["type"] != "output_text" || part["text"] != "hello" {
		t.Fatalf("message item=%v", msg)
	}
	if _, ok := part["annotations"].([]any); !ok {
		t.Fatalf("annotations must be [] not null: %v", part)
	}
	usage := raw["usage"].(map[string]any)
	if usage["input_tokens"] != float64(3) || usage["output_tokens"] != float64(4) || usage["total_tokens"] != float64(7) {
		t.Fatalf("usage=%v", usage)
	}
	if usage["output_tokens_details"].(map[string]any)["reasoning_tokens"] != float64(1) {
		t.Fatalf("reasoning tokens lost: %v", usage)
	}
}

func TestRespNonStreamToolCalls(t *testing.T) {
	svc := &fakeLLMSvc{resp: httpkit.LLMResponse{
		FinishReason: "tool_calls",
		ToolCalls: []httpkit.LLMToolCall{
			{ID: "call_a", Name: "shell", Arguments: `{"command":"pwd"}`},
			{Name: "glob", Arguments: ""},
		},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: svc})
	rec := postResponses(t, e, `{"input":"x","tools":[{"type":"function","name":"shell"},{"type":"function","name":"glob"}]}`)
	var raw struct {
		Status string           `json:"status"`
		Output []map[string]any `json:"output"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	// 只有工具调用、没有正文：不应凭空多出一条空 message。
	if raw.Status != "completed" || len(raw.Output) != 2 {
		t.Fatalf("output=%s", rec.Body.String())
	}
	a, b := raw.Output[0], raw.Output[1]
	if a["type"] != "function_call" || a["call_id"] != "call_a" || a["name"] != "shell" || a["arguments"] != `{"command":"pwd"}` {
		t.Fatalf("call a=%v", a)
	}
	if b["type"] != "function_call" || b["name"] != "glob" || b["arguments"] != "" {
		t.Fatalf("call b=%v", b)
	}
	// 上游没给 id 时合成一个，客户端回灌 function_call_output 需要它。
	if id, _ := b["call_id"].(string); !strings.HasPrefix(id, "call_") {
		t.Fatalf("missing call_id must be synthesized: %v", b)
	}
	// arguments 即使为空串也必须出现（SDK 视为必填字符串）。
	if _, ok := b["arguments"]; !ok {
		t.Fatalf("arguments key dropped: %v", b)
	}
}

func TestRespNonStreamEmptyAndIncomplete(t *testing.T) {
	t.Run("empty_reply_has_no_empty_message", func(t *testing.T) {
		// 不得捏造空 assistant message：Codex 会把它回灌到下一轮，DeepSeek 等
		// chat 上游会以「Invalid assistant message」400 拒绝。
		out := respOutputFromLLM(httpkit.LLMResponse{}, respMeta{})
		if len(out) != 0 {
			t.Fatalf("output=%v", out)
		}
	})
	t.Run("length_is_incomplete", func(t *testing.T) {
		svc := &fakeLLMSvc{resp: httpkit.LLMResponse{Content: "cut", FinishReason: "length"}}
		e := setupResponsesRouter(t, &LLMHandler{svc: svc})
		rec := postResponses(t, e, `{"input":"x"}`)
		var raw struct {
			Status            string `json:"status"`
			IncompleteDetails struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if raw.Status != "incomplete" || raw.IncompleteDetails.Reason != "max_output_tokens" {
			t.Fatalf("body=%s", rec.Body.String())
		}
	})
	t.Run("svc_error_is_openai_envelope", func(t *testing.T) {
		e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{chatErr: errors.New("boom sk-leak")}})
		rec := postResponses(t, e, `{"input":"x"}`)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "sk-leak") {
			t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
		}
		assertOAIError(t, rec.Body.String(), "api_error", "internal_error")
	})
	t.Run("quota_denied", func(t *testing.T) {
		e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{}, usage: &fakeUsage{errLLM: errors.New("q")}})
		if rec := postResponses(t, e, `{"input":"x"}`); rec.Code == http.StatusOK {
			t.Fatalf("quota must reject: %s", rec.Body.String())
		}
	})
}

// ---------------------------------------------------------------------------
// 流式事件
// ---------------------------------------------------------------------------

func TestRespStreamTextEventSequence(t *testing.T) {
	reader := &seqStream{chunks: []*httpkit.LLMStreamChunk{
		{Type: "content", Content: "he"},
		{Type: "content", Content: "llo"},
		{FinishReason: "stop"},
		{Done: true, Usage: &httpkit.LLMTokenUsage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5}},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"model":"m","input":"hi","stream":true}`)
	if rec.Code != http.StatusOK || rec.Header().Get(echo.HeaderContentType) != "text/event-stream" {
		t.Fatalf("status=%d ct=%s", rec.Code, rec.Header().Get(echo.HeaderContentType))
	}
	evs := sseEvents(t, rec.Body.String())
	var names []string
	for _, ev := range evs {
		names = append(names, ev.Name)
	}
	want := []string{
		"response.created", "response.in_progress",
		"response.output_item.added", "response.content_part.added",
		"response.output_text.delta", "response.output_text.delta",
		"response.output_text.done", "response.content_part.done", "response.output_item.done",
		"response.completed",
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("events:\n got %v\nwant %v", names, want)
	}
	// 不得有 chat 流的 [DONE] 哨兵：Responses 流以终态事件收尾。
	if strings.Contains(rec.Body.String(), "[DONE]") {
		t.Fatalf("responses stream must not use the chat [DONE] sentinel")
	}
	// 每个事件的 data.type 与 event 名一致，sequence_number 从 0 单调递增。
	for i, ev := range evs {
		var d struct {
			Type string `json:"type"`
			Seq  int    `json:"sequence_number"`
		}
		if err := json.Unmarshal([]byte(ev.Data), &d); err != nil {
			t.Fatalf("event %d bad json: %q", i, ev.Data)
		}
		if d.Type != ev.Name || d.Seq != i {
			t.Fatalf("event %d: type=%q (event %q) seq=%d", i, d.Type, ev.Name, d.Seq)
		}
	}
	// delta 内容与最终聚合文本。
	var d1 struct {
		Delta string `json:"delta"`
	}
	_ = json.Unmarshal([]byte(evs[4].Data), &d1)
	if d1.Delta != "he" {
		t.Fatalf("first delta=%q", d1.Delta)
	}
	var done struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal([]byte(evs[6].Data), &done)
	if done.Text != "hello" {
		t.Fatalf("output_text.done text=%q", done.Text)
	}
	// created 的响应骨架：in_progress、output 为 []、usage 为 null。
	var created struct {
		Response map[string]any `json:"response"`
	}
	_ = json.Unmarshal([]byte(evs[0].Data), &created)
	if created.Response["status"] != "in_progress" || created.Response["usage"] != nil ||
		len(created.Response["output"].([]any)) != 0 {
		t.Fatalf("created skeleton=%v", created.Response)
	}
	// completed 带完整 output 与 usage。
	var final struct {
		Response struct {
			Status string `json:"status"`
			Output []struct {
				Type    string `json:"type"`
				Status  string `json:"status"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
				TotalTokens  int `json:"total_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(evs[len(evs)-1].Data), &final); err != nil {
		t.Fatal(err)
	}
	r := final.Response
	if r.Status != "completed" || len(r.Output) != 1 || r.Output[0].Status != "completed" ||
		r.Output[0].Content[0].Text != "hello" || r.Usage.InputTokens != 3 || r.Usage.TotalTokens != 5 {
		t.Fatalf("completed=%+v", r)
	}
}

// 文本在前、工具调用在后：先收尾 message，再依次打开 function_call，output_index 递增。
func TestRespStreamToolCalls(t *testing.T) {
	reader := &seqStream{chunks: []*httpkit.LLMStreamChunk{
		{Type: "content", Content: "let me check"},
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallID: "call_1", ToolCallName: "shell"},
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallArgs: `{"command":`},
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallArgs: `"pwd"}`},
		{Type: "tool_call_delta", ToolCallIndex: 1, ToolCallID: "call_2", ToolCallName: "glob"},
		{Type: "tool_call_delta", ToolCallIndex: 1, ToolCallArgs: `{}`},
		{FinishReason: "tool_calls"},
		{Done: true},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"input":"x","stream":true,"tools":[{"type":"function","name":"shell"},{"type":"function","name":"glob"}]}`)
	evs := sseEvents(t, rec.Body.String())

	// message 的收尾事件必须出现在第一个 function_call 打开之前。
	idxMsgDone, idxFirstFC := -1, -1
	for i, ev := range evs {
		if ev.Name == "response.output_item.done" && idxMsgDone < 0 {
			idxMsgDone = i
		}
		if ev.Name == "response.output_item.added" && strings.Contains(ev.Data, `"function_call"`) && idxFirstFC < 0 {
			idxFirstFC = i
		}
	}
	if idxMsgDone < 0 || idxFirstFC < 0 || idxMsgDone > idxFirstFC {
		t.Fatalf("message must be closed before tool calls open (done=%d firstFC=%d)", idxMsgDone, idxFirstFC)
	}

	// 按 output_index 聚合 arguments 增量，应还原出完整参数。
	args := map[int]string{}
	var argDone []struct {
		Idx  int
		Name string
		Args string
	}
	for _, ev := range evs {
		switch ev.Name {
		case "response.function_call_arguments.delta":
			var d struct {
				OutputIndex int    `json:"output_index"`
				Delta       string `json:"delta"`
			}
			_ = json.Unmarshal([]byte(ev.Data), &d)
			args[d.OutputIndex] += d.Delta
		case "response.function_call_arguments.done":
			var d struct {
				OutputIndex int    `json:"output_index"`
				Name        string `json:"name"`
				Arguments   string `json:"arguments"`
			}
			_ = json.Unmarshal([]byte(ev.Data), &d)
			argDone = append(argDone, struct {
				Idx  int
				Name string
				Args string
			}{d.OutputIndex, d.Name, d.Arguments})
		}
	}
	if args[1] != `{"command":"pwd"}` || args[2] != `{}` {
		t.Fatalf("aggregated deltas=%v", args)
	}
	if len(argDone) != 2 || argDone[0].Idx != 1 || argDone[0].Name != "shell" || argDone[0].Args != `{"command":"pwd"}` ||
		argDone[1].Idx != 2 || argDone[1].Name != "glob" {
		t.Fatalf("arguments.done=%+v", argDone)
	}

	var final struct {
		Response struct {
			Status string           `json:"status"`
			Output []map[string]any `json:"output"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(evs[len(evs)-1].Data), &final); err != nil {
		t.Fatal(err)
	}
	out := final.Response.Output
	if evs[len(evs)-1].Name != "response.completed" || len(out) != 3 ||
		out[0]["type"] != "message" || out[1]["type"] != "function_call" || out[2]["type"] != "function_call" {
		t.Fatalf("final output=%v last=%s", out, evs[len(evs)-1].Name)
	}
	if out[1]["call_id"] != "call_1" || out[1]["arguments"] != `{"command":"pwd"}` || out[2]["call_id"] != "call_2" {
		t.Fatalf("function_call items=%v", out)
	}
}

// 只有工具调用的流不应凭空多出一条空 message。
func TestRespStreamToolOnlyHasNoEmptyMessage(t *testing.T) {
	reader := &seqStream{chunks: []*httpkit.LLMStreamChunk{
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallID: "c", ToolCallName: "t", ToolCallArgs: "{}"},
		{Done: true},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"input":"x","stream":true,"tools":[{"type":"function","name":"t"}]}`)
	if strings.Contains(rec.Body.String(), `"type":"message"`) {
		t.Fatalf("no message item expected: %s", rec.Body.String())
	}
	evs := sseEvents(t, rec.Body.String())
	if evs[len(evs)-1].Name != "response.completed" {
		t.Fatalf("last=%s", evs[len(evs)-1].Name)
	}
}

func TestRespStreamEmptyAndIncomplete(t *testing.T) {
	t.Run("empty_stream_does_not_fabricate_a_message", func(t *testing.T) {
		e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: &seqStream{chunks: []*httpkit.LLMStreamChunk{{Done: true}}}}})
		rec := postResponses(t, e, `{"input":"x","stream":true}`)
		evs := sseEvents(t, rec.Body.String())
		if evs[len(evs)-1].Name != "response.completed" || strings.Contains(rec.Body.String(), `"type":"message"`) {
			t.Fatalf("an empty stream must not fabricate a message item: %s", rec.Body.String())
		}
	})
	t.Run("length_ends_incomplete", func(t *testing.T) {
		reader := &seqStream{chunks: []*httpkit.LLMStreamChunk{{Type: "content", Content: "x"}, {FinishReason: "length"}, {Done: true}}}
		e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
		rec := postResponses(t, e, `{"input":"x","stream":true}`)
		evs := sseEvents(t, rec.Body.String())
		last := evs[len(evs)-1]
		if last.Name != "response.incomplete" || !strings.Contains(last.Data, `"max_output_tokens"`) {
			t.Fatalf("last=%s %s", last.Name, last.Data)
		}
	})
}

// 流已开始后遇到不可重试的上游错误（如鉴权失败）：发标准的 response.failed 事件，
// 且只用固定文案，不泄漏上游原文。
func TestRespStreamMidErrorEmitsFailedEvent(t *testing.T) {
	reader := &errAfterStream{first: &httpkit.LLMStreamChunk{Type: "content", Content: "part"}, err: &providers.LiteLLMError{StatusCode: 401, Type: providers.ErrorTypeAuth, Message: "upstream said sk-leak"}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"input":"x","stream":true}`)
	evs := sseEvents(t, rec.Body.String())
	last := evs[len(evs)-1]
	if last.Name != "response.failed" {
		t.Fatalf("last=%s", last.Name)
	}
	if strings.Contains(rec.Body.String(), "sk-leak") {
		t.Fatalf("upstream error text leaked: %s", rec.Body.String())
	}
	var d struct {
		Response struct {
			Status string `json:"status"`
			Error  struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(last.Data), &d); err != nil {
		t.Fatal(err)
	}
	if d.Response.Status != "failed" || d.Response.Error.Code == "" || d.Response.Error.Message == "" {
		t.Fatalf("failed event=%+v", d.Response)
	}
	for _, ev := range evs {
		if ev.Name == "response.completed" {
			t.Fatalf("a failed stream must not also complete")
		}
	}
}

// 可重试的上游错误（限流 / 超时 / 5xx）中断流时不发终态事件，让 Codex 断流重连接管重试。
func TestRespStreamRetryableMidErrorLeavesStreamForReconnect(t *testing.T) {
	reader := &errAfterStream{first: &httpkit.LLMStreamChunk{Type: "content", Content: "part"}, err: &providers.LiteLLMError{StatusCode: 502, Message: "bad gateway sk-leak"}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"input":"x","stream":true}`)
	body := rec.Body.String()
	if strings.Contains(body, "response.failed") || strings.Contains(body, "response.completed") {
		t.Fatalf("retryable mid-stream error must not emit a terminal event: %s", body)
	}
	if strings.Contains(body, "sk-leak") {
		t.Fatalf("upstream error text leaked: %s", body)
	}
}

// 校验类 400 的消息里带 tool_calls 字段名时，不得误判成「模型不支持工具调用」。
func TestIsToolsUnsupportedIgnoresFieldNames(t *testing.T) {
	deepseek := &providers.LiteLLMError{
		StatusCode: 400, Type: providers.ErrorTypeValidation,
		Message: `[litellm:openai:validation] bad request (HTTP 400): {"error":{"message":"Invalid assistant message: content, tool_calls or reasoning_content must be set","type":"invalid_request_error"}}`,
	}
	if isToolsUnsupported(deepseek) {
		t.Fatal("validation error mentioning tool_calls must not be treated as tools_not_supported")
	}
	real := &providers.LiteLLMError{StatusCode: 400, Message: `{"error":{"message":"tools is not supported by this model"}}`}
	if !isToolsUnsupported(real) {
		t.Fatal("real tools-unsupported error must still be detected")
	}
}

func TestRespStreamSetupErrorIsHTTPError(t *testing.T) {
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{streamErr: errors.New("no stream")}})
	rec := postResponses(t, e, `{"input":"x","stream":true}`)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "event:") {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	assertOAIError(t, rec.Body.String(), "api_error", "internal_error")
}

// 上游补发真实 id：合成的 call_id 被替换，已是上游给的 id 则不被覆盖。
func TestRespStreamCallIDHandling(t *testing.T) {
	reader := &seqStream{chunks: []*httpkit.LLMStreamChunk{
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallName: "a"},                         // 无 id：合成
		{Type: "tool_call_delta", ToolCallIndex: 0, ToolCallID: "late_id", ToolCallArgs: "{}"}, // 补发真实 id
		{Type: "tool_call_delta", ToolCallIndex: 1, ToolCallID: "real_1", ToolCallName: "b"},
		{Type: "tool_call_delta", ToolCallIndex: 1, ToolCallID: "other", ToolCallArgs: "{}"}, // 不得覆盖
		{Done: true},
	}}
	e := setupResponsesRouter(t, &LLMHandler{svc: &fakeLLMSvc{reader: reader}})
	rec := postResponses(t, e, `{"input":"x","stream":true,"tools":[{"type":"function","name":"a"},{"type":"function","name":"b"}]}`)
	evs := sseEvents(t, rec.Body.String())
	var final struct {
		Response struct {
			Output []map[string]any `json:"output"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(evs[len(evs)-1].Data), &final); err != nil {
		t.Fatal(err)
	}
	out := final.Response.Output
	if len(out) != 2 || out[0]["call_id"] != "late_id" || out[1]["call_id"] != "real_1" {
		t.Fatalf("call ids=%v", out)
	}
}

// ---------------------------------------------------------------------------

// Codex 把 MCP / 子代理工具装进 type=namespace：工具声明与历史消息使用扁平名，
// 出站 function_call 必须还原 namespace + 短名，普通 function 工具不写空 namespace。
func TestRespNamespaceToolsRoundTrip(t *testing.T) {
	var req oaiRespRequest
	body := `{"model":"m","input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"function_call","call_id":"c1","namespace":"mcp__runtime","name":"get_goal","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"ok"}],
		"tools":[
		{"type":"function","name":"shell"},
		{"type":"function","name":"custom__tool"},
		{"type":"namespace","name":"mcp__runtime","description":"d","tools":[
			{"type":"function","name":"get_goal","parameters":{"type":"object"}}]}]}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	lreq, msg := req.toLLMRequest()
	if msg != "" {
		t.Fatalf("unexpected rejection: %s", msg)
	}
	if len(lreq.Tools) != 3 || lreq.Tools[0].Name != "shell" ||
		lreq.Tools[1].Name != "custom__tool" || lreq.Tools[2].Name != "mcp__runtime__get_goal" {
		t.Fatalf("tools = %+v", lreq.Tools)
	}
	if got := lreq.Messages[1].ToolCalls[0].Name; got != "mcp__runtime__get_goal" {
		t.Fatalf("history tool name = %q", got)
	}
	if got := lreq.Messages[1].ToolCalls[0].ID; got != "c1" {
		t.Fatalf("history tool call id = %q", got)
	}
	if len(lreq.Messages) != 3 || lreq.Messages[2].Role != "tool" || lreq.Messages[2].ToolCallID != "c1" {
		t.Fatalf("function_call_output not paired by call_id: %+v", lreq.Messages)
	}

	meta := newRespMeta(req)
	out := respOutputFromLLM(httpkit.LLMResponse{ToolCalls: []httpkit.LLMToolCall{
		{ID: "c2", Name: "mcp__runtime__get_goal", Arguments: "{}"},
		{ID: "c3", Name: "shell", Arguments: "{}"},
		{ID: "c4", Name: "custom__tool", Arguments: "{}"},
	}}, meta)
	first := out[0].(oaiRespFunctionItem)
	if first.Namespace != "mcp__runtime" || first.Name != "get_goal" {
		t.Fatalf("namespaced function_call must restore namespace + short name: %+v", first)
	}
	if raw, err := json.Marshal(first); err != nil || !strings.Contains(string(raw), `"namespace":"mcp__runtime"`) {
		t.Fatalf("outbound function_call must carry namespace: %s err=%v", raw, err)
	}
	second := out[1].(oaiRespFunctionItem)
	if second.Namespace != "" || second.Name != "shell" {
		t.Fatalf("plain function altered: %+v", second)
	}
	if raw, err := json.Marshal(second); err != nil || strings.Contains(string(raw), `"namespace"`) {
		t.Fatalf("plain function must omit empty namespace: %s err=%v", raw, err)
	}
	third := out[2].(oaiRespFunctionItem)
	if third.Namespace != "" || third.Name != "custom__tool" {
		t.Fatalf("undeclared namespace-like name altered: %+v", third)
	}
	if raw, err := json.Marshal(third); err != nil || strings.Contains(string(raw), `"namespace"`) {
		t.Fatalf("undeclared namespace-like name must not gain namespace: %s err=%v", raw, err)
	}
}

func TestRespNamespaceChildToolTypeRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{
			name: "built-in tool",
			body: `{"model":"m","input":"x","tools":[{"type":"web_search"}]}`,
			want: []string{`tools[0].type`, `"web_search"`},
		},
		{
			name: "non-function namespace child",
			body: `{"model":"m","input":"x","tools":[{"type":"function","name":"shell"},{"type":"namespace","name":"mcp__runtime","tools":[{"type":"web_search"}]}]}`,
			want: []string{`tools[1].tools[0].type`, `"web_search"`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req oaiRespRequest
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatal(err)
			}
			_, msg := req.toLLMRequest()
			for _, want := range tc.want {
				if !strings.Contains(msg, want) {
					t.Fatalf("error %q missing %q", msg, want)
				}
			}
		})
	}
}
