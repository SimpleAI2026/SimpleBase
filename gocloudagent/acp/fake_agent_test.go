// 文件说明：fake_agent_test.go — 脚本化假 ACP Agent（测试二进制自我重放），覆盖握手 / 流式 / 权限 / 取消 / 退出
//
// 用法
//
//	go test ./acp/
//	TestMain 在 FAKE_ACP_AGENT=1 时把测试二进制当作 ACP Agent 执行；
//	FAKE_ACP_SCRIPT 选择脚本（basic / bigline / subagent / exit）。
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/acp/fake_agent_test.go
//	         │
//	         ▼
//	[下游] 仅标准库

package acp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain 让测试二进制在被当作 Agent 拉起时扮演 Agent。
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_ACP_AGENT") == "1" {
		runFakeAgent()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runFakeAgent 是最小 ACP Agent：应答 initialize / session/new / session/prompt，
// 并按脚本推送 session/update 通知。
func runFakeAgent() {
	script := os.Getenv("FAKE_ACP_SCRIPT")
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()

	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write(b)
		_ = w.WriteByte('\n')
		_ = w.Flush()
	}
	update := func(params map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": MethodSessionUpdate, "params": params})
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}
		switch {
		case req.Method == MethodInitialize:
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"protocolVersion": ProtocolVersionNumber,
				"agentCapabilities": map[string]any{
					"loadSession":         true,
					"sessionCapabilities": map[string]any{"resume": map[string]any{}},
				},
			}})
		case req.Method == MethodSessionNew:
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"sessionId": "sess-1"}})
		case req.Method == MethodSessionPrompt:
			go func(id json.RawMessage) {
				switch script {
				case "bigline":
					big := strings.Repeat("x", 11<<20)
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute", "status": StatusInProgress,
					}})
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted,
						"rawOutput": big,
					}})
				case "subagent":
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateSubagent, "sessionId": "sess-1:subagent:t1", "description": "explore",
					}})
					update(map[string]any{"sessionId": "sess-1:subagent:t1", "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c9", "title": "read", "kind": "read", "status": StatusInProgress,
					}})
					update(map[string]any{"sessionId": "sess-1:subagent:t1", "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c9", "status": StatusCompleted, "rawOutput": "ok",
					}})
				case "exit":
					os.Exit(3)
				case "stderr":
					fmt.Fprintln(os.Stderr, "leaking key: "+os.Getenv("FAKE_LEAK"))
					send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"stopReason": StopEndTurn}})
				case "hold":
					time.Sleep(3 * time.Second)
				default:
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "hello "},
					}})
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute", "status": StatusInProgress,
						"rawInput": map[string]any{"command": "echo hi"},
					}})
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted, "rawOutput": "hi\n",
					}})
					update(map[string]any{"sessionId": "sess-1", "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "world"},
					}})
				}
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{
					"stopReason": StopEndTurn,
					"usage":      map[string]any{"inputTokens": 11, "outputTokens": 7, "cachedReadTokens": 3, "reasoningTokens": 1},
				}})
			}(req.ID)
		case req.Method == MethodSessionCancel:
			// 通知，无响应。
		case req.Method == MethodSessionSetConfigOption:
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
		default:
			if len(req.ID) > 0 {
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unknown method " + req.Method}})
			}
		}
	}
}

var _ = fmt.Sprintf
