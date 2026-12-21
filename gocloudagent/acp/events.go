// 文件说明：events.go — ACP session/update 到统一事件的译码（含 parent_call_id、diffs、usage 累计）
//
// 用法
//
//	tr := newTranslator(profile, emit, now)
//	tr.setRoot(sessionID)
//	ok := tr.handle(updateRaw, sessionID)   // 每个 session/update 调用一次
//	tr.endTurn(stopReason, rpcErr)          // session/prompt 返回时调用
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/events.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] conn.go, profile.go, guardrails.go, runner.go
//
// 主要符号
//
//	type EmitFunc func(Event)
//	type Event struct{…}
//	type Usage struct{…}
//	type translator struct{…}
//	func newTranslator(p Profile, emit EmitFunc, now func() time.Time) *translator
//	func (t *translator) handle(raw json.RawMessage, session string) bool
//	func (t *translator) endTurn(stop string, rpcErr *rpcError)
//	func (t *translator) usage() Usage
//	func (t *translator) splitNotice(text string) string   // 本轮正文起点剥离内核告警（NoticeClassifier）
//
// 并发：SDK 式的三条 goroutine（读循环分发的通知、prompt、Start）都会进入本结构，
// 全部状态由 mu 保护。

package acp

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// EventType 是统一事件的类型（宿主直接映射为 SSE 帧）。
type EventType string

// 统一事件类型。宿主按这些值编码 SSE v4 帧。
const (
	EventToken        EventType = "token"
	EventThinking     EventType = "thinking"
	EventToolCall     EventType = "tool_call"
	EventToolResult   EventType = "tool_result"
	EventToolProgress EventType = "tool_progress"
	EventGuardrail    EventType = "guardrail_warning"
	EventError        EventType = "error"
	EventEnd          EventType = "end"
)

// Event 是 ACP 层产出的一条统一事件。
type Event struct {
	Type EventType
	// Content 是 token / thinking 的增量，或 tool_result 的正文。
	Content string
	// CallID / Name / Arguments 用于 tool_call。
	CallID    string
	Name      string
	Arguments string
	// ParentCallID 非空表示这是子代理产生的调用。
	ParentCallID string
	// Diffs 是文件变更块。
	Diffs []Diff
	// IsError / Truncated 用于 tool_result。
	IsError   bool
	Truncated bool
	// ElapsedMS / DurationMS 用于进度与结果。
	ElapsedMS  int64
	DurationMS int64
	// Code / Message 用于 error 与 guardrail_warning。
	Code    string
	Message string
	// Reason 用于 end。
	Reason string
	// GuardrailKind / GuardrailCount / GuardrailTool 用于 guardrail_warning。
	GuardrailKind  string
	GuardrailCount int
	GuardrailTool  string
}

// Usage 是一轮 run 的 token 累计。
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	ReasoningTokens  int
}

// toolProgressEvery 是工具执行期间 tool_progress 的最小间隔。
const toolProgressEvery = 5 * time.Second

// maxTurnMessages 是保留给 ClassifyError 的适配器消息上限。
const maxTurnMessages = 64

// EmitFunc 接收统一事件；实现方负责编帧与发送。
type EmitFunc func(Event)

type translator struct {
	mu        sync.Mutex
	profile   Profile
	emitFn    EmitFunc
	now       func() time.Time
	text      strings.Builder
	thinking  strings.Builder
	hadText   bool
	tools     map[string]*ToolCall
	subagents map[string]bool
	root      string
	messages  []AdapterMessage
	replaying bool
	usageAcc  Usage
	// warn 接收被剥离的内核告警（可选，由 runner 注入其 Warn）。
	warn func(msg string, err error)
}

func newTranslator(p Profile, emit EmitFunc, now func() time.Time) *translator {
	if now == nil {
		now = time.Now
	}
	if emit == nil {
		emit = func(Event) {}
	}
	return &translator{profile: p, emitFn: emit, now: now, tools: map[string]*ToolCall{}, subagents: map[string]bool{}}
}

func (t *translator) emit(ev Event) {
	if !t.replaying {
		t.emitFn(ev)
	}
}

func (t *translator) setRoot(session string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.root = session
}

func (t *translator) setReplaying(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.replaying = on
	if !on {
		t.text.Reset()
		t.thinking.Reset()
		t.tools = map[string]*ToolCall{}
		t.messages = nil
		t.hadText = false
	}
}

func (t *translator) usage() Usage {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.usageAcc
}

// AddUsage 在 prompt 响应或 usage_update 时累加 token。
func (t *translator) addUsage(u Usage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.usageAcc.PromptTokens += u.PromptTokens
	t.usageAcc.CompletionTokens += u.CompletionTokens
	t.usageAcc.CachedTokens += u.CachedTokens
	t.usageAcc.ReasoningTokens += u.ReasoningTokens
}

// sessionUpdate 是 session/update 通知的 params.update。
type sessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	RawInput      json.RawMessage `json:"rawInput"`
	RawOutput     json.RawMessage `json:"rawOutput"`
	Update        json.RawMessage `json:"update"`
	Meta          json.RawMessage `json:"_meta"`
	// usage_update 字段
	InputTokens     int `json:"inputTokens"`
	OutputTokens    int `json:"outputTokens"`
	CachedTokens    int `json:"cachedReadTokens"`
	ReasoningTokens int `json:"reasoningTokens"`
	// subagent_update 字段
	SubagentSessionID string `json:"sessionId"`
	Description       string `json:"description"`
	// plan 字段（忽略）
}

// handle 处理一条 session/update。raw 是 params 原文。
func (t *translator) handle(params json.RawMessage, session string) bool {
	var p struct {
		Update    json.RawMessage `json:"update"`
		SessionID string          `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return false
	}
	if p.SessionID != "" {
		session = p.SessionID
	}
	var u sessionUpdate
	if err := json.Unmarshal(p.Update, &u); err != nil {
		return false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	// 子会话：已登记的子代理把调用挂到父调用；未知会话一律丢弃。
	parent := ""
	switch {
	case session == "":
	case t.subagents[session]:
		parent = session
	case t.root != "" && session != t.root:
		return false
	}

	switch u.SessionUpdate {
	case UpdateAgentMessageChunk:
		if parent != "" {
			return true
		}
		if text := t.splitNotice(contentText(u.Content)); text != "" {
			t.text.WriteString(text)
			t.emit(Event{Type: EventToken, Content: text})
		}
	case UpdateAgentThoughtChunk:
		if parent != "" {
			return true
		}
		if text := contentText(u.Content); text != "" {
			t.thinking.WriteString(text)
			t.emit(Event{Type: EventThinking, Content: text})
		}
	case UpdateToolCall, UpdateToolCallUpdate:
		t.toolCall(toolUpdateFrom(u), parent)
	case UpdateUsage:
		t.usageAcc.PromptTokens += u.InputTokens
		t.usageAcc.CompletionTokens += u.OutputTokens
		t.usageAcc.CachedTokens += u.CachedTokens
		t.usageAcc.ReasoningTokens += u.ReasoningTokens
	case UpdateSubagent:
		t.subagent(u.SubagentSessionID, u.Description, string(u.Meta))
	case UpdatePlan:
		// SimpleBase 的计划走自己的 plan 工具与 plan 帧。
	default:
		// 扩展通知交给 Profile 分类（错误 / 重试）。
		t.recordMessage(u)
	}
	return true
}

// splitNotice 在「本轮尚无正文」时剥离 Profile 认出的内核诊断告警，返回应当作为正文的部分。
// 告警只记日志（经 warn），不写 t.text、不发 token 帧，也就不会进入持久化的助手内容。
// 本轮已有正文后不再判定：告警只会出现在回复起点，且这样不会误伤模型输出里的相似文字。
// 调用方持有 t.mu。
func (t *translator) splitNotice(text string) string {
	if text == "" || t.text.Len() > 0 {
		return text
	}
	nc, ok := t.profile.(NoticeClassifier)
	if !ok {
		return text
	}
	notice, rest := nc.SplitNotice(text)
	if notice == "" {
		return text
	}
	if !t.replaying && t.warn != nil {
		t.warn("acp: kernel notice dropped from reply: "+notice, nil)
	}
	return rest
}

// recordMessage 保留扩展消息供 ClassifyError 使用。
func (t *translator) recordMessage(u sessionUpdate) {
	params, _ := json.Marshal(map[string]any{"update": u})
	t.messages = append(t.messages, AdapterMessage{Method: MethodSessionUpdate, Params: params})
	if len(t.messages) > maxTurnMessages {
		t.messages = t.messages[len(t.messages)-maxTurnMessages:]
	}
}

// addAdapterMessage 记录一条非 session/update 的扩展通知。
func (t *translator) addAdapterMessage(method string, params json.RawMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = append(t.messages, AdapterMessage{Method: method, Params: params})
	if len(t.messages) > maxTurnMessages {
		t.messages = t.messages[len(t.messages)-maxTurnMessages:]
	}
}

// subagent 把一个子会话登记为已完成的调用，键为该会话 id。
func (t *translator) subagent(child, description, metaRaw string) {
	if child == "" || t.subagents[child] {
		return
	}
	t.subagents[child] = true
	call := &ToolCall{Name: "subagent", Title: description, startedAt: t.now(), done: true}
	input := map[string]any{"description": description, "session_id": child}
	if metaRaw != "" {
		var meta map[string]any
		if json.Unmarshal([]byte(metaRaw), &meta) == nil && len(meta) > 0 {
			input["meta"] = meta
		}
	}
	args, _ := json.Marshal(input)
	t.emit(Event{Type: EventToolCall, CallID: child, Name: "subagent", Arguments: string(args)})
	t.emit(Event{Type: EventToolResult, CallID: child, Name: "subagent", Content: "Started subagent session " + child})
	_ = call
}

// toolCall 跟随一次工具调用的多次更新。
func (t *translator) toolCall(u ToolCallUpdate, parent string) {
	c, ok := t.tools[u.ToolCallID]
	if !ok {
		c = &ToolCall{ID: u.ToolCallID, startedAt: t.now(), Parent: parent}
		t.tools[u.ToolCallID] = c
	}
	t.carry(c, u)
	view := t.profile.ToolView(c, u)

	status := u.Status
	if status == "" {
		status = StatusPending
	}
	if c.done || status == StatusPending {
		return
	}
	terminal := status == StatusCompleted || status == StatusFailed
	if !c.recorded {
		if !terminal && status != StatusInProgress && (c.Input == nil || view.Streaming) {
			return
		}
		t.recordToolUse(c, view)
	}
	switch {
	case terminal:
		c.done = true
		content := view.Output
		truncated := false
		if len(content) > maxToolResultBytes {
			content, truncated = content[:maxToolResultBytes], true
		}
		t.emit(Event{
			Type: EventToolResult, CallID: c.ID, Name: view.Name, Content: content,
			ParentCallID: c.Parent, IsError: view.IsError || status == StatusFailed,
			Diffs: view.Diffs, Truncated: truncated,
			DurationMS: t.now().Sub(c.startedAt).Milliseconds(),
		})
	case t.now().Sub(c.progressAt) >= toolProgressEvery:
		c.progressAt = t.now()
		t.emit(Event{
			Type: EventToolProgress, CallID: c.ID, Name: view.Name, ParentCallID: c.Parent,
			ElapsedMS: t.now().Sub(c.startedAt).Milliseconds(),
		})
	}
}

// maxToolResultBytes 是单条工具结果的落库上限（32 KiB）。
const maxToolResultBytes = 32 << 10

// carry 保留首个 title、kind、父调用与最新的非空入参。
func (t *translator) carry(c *ToolCall, u ToolCallUpdate) {
	if u.Title != "" && c.Title == "" {
		c.Title = u.Title
	}
	if u.Kind != "" && c.Kind == "" {
		c.Kind = u.Kind
	}
	if claude, ok := u.Meta["claudeCode"].(map[string]any); ok {
		if n, _ := claude["toolName"].(string); n != "" {
			c.Name = n
		}
		if p, _ := claude["parentToolUseId"].(string); p != "" {
			c.Parent = p
		}
	}
	if in := rawValue(u.RawInput); hasInput(in) {
		c.Input = in
	}
}

// recordToolUse 发出 tool_call 帧（并在此之前把缓冲的正文作为 token 帧刷出）。
func (t *translator) recordToolUse(c *ToolCall, view ToolView) {
	c.recorded, c.progressAt = true, t.now()
	if c.Parent == "" && t.text.Len() > 0 {
		t.hadText = true
	}
	name := view.Name
	if name == "" {
		name = c.Name
	}
	if name == "" {
		name = c.Title
	}
	if name == "" {
		name = "tool"
	}
	input := view.Input
	if input == nil {
		input = c.Input
	}
	args := "{}"
	if input != nil {
		if b, err := json.Marshal(input); err == nil {
			args = string(b)
		}
	}
	t.emit(Event{Type: EventToolCall, CallID: c.ID, Name: name, Arguments: args, ParentCallID: c.Parent})
}

// endTurn 处理 session/prompt 的返回。
func (t *translator) endTurn(stop string, rpcErr *rpcError) {
	t.mu.Lock()
	defer t.mu.Unlock()

	end := TurnEnd{StopReason: stop, Text: t.text.String(), HadText: t.hadText, Messages: t.messages}
	if rpcErr != nil {
		end.RPCCode, end.RPCMessage = rpcErr.Code, rpcErr.Message
	}
	t.messages = nil
	t.hadText = false
	verdict := t.profile.ClassifyError(end)

	switch {
	case verdict.Complete:
		t.pruneTools(false)
		t.emit(Event{Type: EventEnd, Reason: "stop"})
	case rpcErr == nil && stop == StopCancelled:
		t.pruneTools(true)
		t.emit(Event{Type: EventEnd, Reason: "canceled"})
	case rpcErr != nil || verdict.Code != "" || (stop != StopEndTurn && stop != ""):
		t.pruneTools(true)
		code := verdict.Code
		msg := verdict.Message
		if code == "" {
			code = "agent_error"
		}
		if msg == "" {
			switch {
			case rpcErr != nil:
				msg = fmt.Sprintf("agent error %d: %s", rpcErr.Code, rpcErr.Message)
			case stop == StopMaxTokens:
				msg = "模型输出达到长度上限"
			default:
				msg = "agent stopped: " + stop
			}
		}
		t.emit(Event{Type: EventError, Code: code, Message: msg})
		t.emit(Event{Type: EventEnd, Reason: "error", Code: code})
	default:
		t.pruneTools(false)
		t.emit(Event{Type: EventEnd, Reason: "stop"})
	}
	t.text.Reset()
	t.thinking.Reset()
}

// pruneTools 在轮次结束时清理已完成的调用；被中断时把运行中的调用标记完成。
func (t *translator) pruneTools(cutShort bool) {
	for id, c := range t.tools {
		switch {
		case c.done:
			delete(t.tools, id)
		case cutShort:
			c.done = true
		}
	}
}

// toolUpdateFrom 把 session/update 归一成 ToolCallUpdate。
func toolUpdateFrom(u sessionUpdate) ToolCallUpdate {
	out := ToolCallUpdate{
		ToolCallID: u.ToolCallID,
		Title:      u.Title,
		Kind:       u.Kind,
		Status:     u.Status,
		RawInput:   u.RawInput,
		RawOutput:  u.RawOutput,
		MetaRaw:    u.Meta,
	}
	if len(u.Content) > 0 {
		_ = json.Unmarshal(u.Content, &out.Content)
	}
	if len(u.Meta) > 0 {
		var m map[string]any
		if json.Unmarshal(u.Meta, &m) == nil {
			out.Meta = m
		}
	}
	return out
}

// contentText 从 content 块里取出文本（ACP 的 {type:"text", text:"…"}）。
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var c struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return ""
	}
	if c.Type != "" && c.Type != "text" {
		return ""
	}
	return c.Text
}

// hasInput 判断 rawInput 是否真的带了值（Claude 在 pending 更新里发空对象）。
func hasInput(v any) bool {
	if m, ok := v.(map[string]any); ok {
		return len(m) > 0
	}
	return v != nil
}
