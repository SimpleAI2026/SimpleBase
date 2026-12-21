// 文件说明：guardrails.go — 运行护栏：连续相同工具调用的指纹、告警 / 暂停阈值与 guardrail_warning 事件
//
// 用法
//
//	g := newGuard(GuardLimits{Warn: 4, Pause: 8})
//	ge, stop := g.observe(toolName, argumentsJSON) // 每个 tool_call 发出前调用
//	if stop { /* 本轮中止 */ }
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go（tool_call 事件发出前）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/guardrails.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] events.go
//
// 主要符号
//
//	type GuardLimits struct{…}
//	type GuardEvent struct{…}
//	type guard struct{…}
//	func newGuard(limits GuardLimits) *guard
//	func (g *guard) observe(name, args string) (GuardEvent, bool)
//
// 语义：指纹 = 工具名 + 规范化入参（键排序后的 JSON）。只有「与上一次完全相同」
// 才计数，任何不同调用立刻清零——这正是失控循环的形状，也不会误伤正常重复查询。

package acp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// 默认阈值（与设计稿一致：4 次告警 / 8 次暂停）。
const (
	defaultGuardWarn  = 4
	defaultGuardPause = 8
)

// GuardLimits 是护栏阈值。
//
// 零值（或负数）由 normalize 回填默认 4 / 8，与宿主 systemdb.AgentGuardrails
// 的既有契约一致；Pause < Warn 时 Pause 抬到 Warn，保证先告警再暂停。
type GuardLimits struct {
	Warn  int
	Pause int
}

// normalize 回填默认值。
func (l GuardLimits) normalize() GuardLimits {
	if l.Warn <= 0 {
		l.Warn = defaultGuardWarn
	}
	if l.Pause <= 0 {
		l.Pause = defaultGuardPause
	}
	if l.Pause < l.Warn {
		l.Pause = l.Warn
	}
	return l
}

// GuardEvent 是一次护栏触发。
type GuardEvent struct {
	Kind  string // "warn" | "pause"
	Count int
	Tool  string
}

// guard 跟踪「连续相同调用」的计数。
type guard struct {
	mu     sync.Mutex
	limits GuardLimits
	last   string
	count  int
	warned bool
}

func newGuard(limits GuardLimits) *guard {
	return &guard{limits: limits.normalize()}
}

// observe 记录一次调用，返回触发的护栏事件与是否达到暂停阈值。
func (g *guard) observe(name, args string) (GuardEvent, bool) {
	// 入参尚未就绪（如 commandExecution 的 command 为空）时无法区分调用，不计数，避免误判重复。
	if emptyCommandArgs(args) {
		return GuardEvent{}, false
	}
	fp := fingerprint(name, args)
	g.mu.Lock()
	defer g.mu.Unlock()

	if fp != g.last {
		g.last, g.count, g.warned = fp, 1, false
		return GuardEvent{}, false
	}
	g.count++
	switch {
	case g.limits.Pause > 0 && g.count >= g.limits.Pause:
		return GuardEvent{Kind: "pause", Count: g.count, Tool: name}, true
	case g.count >= g.limits.Warn && !g.warned:
		g.warned = true
		return GuardEvent{Kind: "warn", Count: g.count, Tool: name}, false
	}
	return GuardEvent{}, false
}

// fingerprint 是「工具名 + 规范化入参」的 SHA-256。
func fingerprint(name, args string) string {
	sum := sha256.Sum256([]byte(name + "\x00" + canonicalJSON(args)))
	return hex.EncodeToString(sum[:8])
}

// canonicalJSON 按键排序重整 JSON；非对象或解析失败时原样返回（连同空白归一）。
func canonicalJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, err := json.Marshal(sortKeys(v))
	if err != nil {
		return s
	}
	return string(b)
}

// sortKeys 递归地把 map 键排序（json.Marshal 本身已按 key 排序，此处只为显式化）。
func sortKeys(v any) any {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(t))
		for _, k := range keys {
			out[k] = sortKeys(t[k])
		}
		return out
	case []any:
		for i, e := range t {
			t[i] = sortKeys(e)
		}
		return t
	}
	return v
}

// emptyCommandArgs 报告入参是 command 为空的命令调用（工具帧先于入参到达）。
func emptyCommandArgs(args string) bool {
	var v struct {
		Command *string `json:"command"`
	}
	if json.Unmarshal([]byte(args), &v) != nil || v.Command == nil {
		return false
	}
	return strings.TrimSpace(*v.Command) == ""
}
