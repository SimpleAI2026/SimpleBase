// 文件说明：fake_agent_test.go — 脚本化假 ACP Agent（测试二进制自我重放）
//
// 用法
//
//	go test ./cli/
//	TestMain 在 GOCLOUDAGENT_FAKE_ACP=1 时把测试二进制当作 ACP Agent 执行；
//	GOCLOUDAGENT_FAKE_SCRIPT 选择脚本（basic / stderr）。
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/fake_agent_test.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] repl_test.go, secret_test.go, session_resume_test.go
//
// 主要符号
//
//	const fakeAgentEnv / fakeScriptEnv
//	func fakeAgentCommand(t *testing.T) string
//	func TestMain(m *testing.M)
//	func runFakeAgent()
//	func runFakeScript(script string, update func(string, map[string]any))

package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// 假 Agent 的环境变量与固定会话 id。
const (
	fakeAgentEnv   = "GOCLOUDAGENT_FAKE_ACP"
	fakeScriptEnv  = "GOCLOUDAGENT_FAKE_SCRIPT"
	fakeDumpEnv    = "GOCLOUDAGENT_FAKE_DUMP"
	fakeMethodsEnv = "GOCLOUDAGENT_FAKE_METHODS"
	fakeSessionID  = "sess-fake-1"
)

// fakeAgentCommand 返回测试二进制路径（被当作脚本化 ACP Agent 拉起）。
func fakeAgentCommand(t *testing.T) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	return bin
}

// TestMain 让测试二进制在被当作 Agent 拉起时扮演 Agent。
func TestMain(m *testing.M) {
	if os.Getenv(fakeAgentEnv) == "1" {
		runFakeAgent()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runFakeAgent 是最小 ACP Agent：应答 initialize / session/new / session/prompt，
// 并按脚本推送 session/update 通知。
func runFakeAgent() {
	script := os.Getenv(fakeScriptEnv)
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()

	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write(b)
		_ = w.WriteByte('\n')
		_ = w.Flush()
	}
	ok := func(id json.RawMessage, result any) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	update := func(sessionID string, body map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
			"sessionId": sessionID,
			"update":    body,
		}})
	}
	recordMethod := func(method string, params json.RawMessage) {
		path := os.Getenv(fakeMethodsEnv)
		if path == "" {
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(params, &p)
		fmt.Fprintf(f, "%s sessionId=%s\n", method, p.SessionID)
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			ok(req.ID, map[string]any{
				"protocolVersion": 1,
				"agentCapabilities": map[string]any{
					"loadSession":         true,
					"sessionCapabilities": map[string]any{"resume": map[string]any{}},
				},
			})
		case "session/new":
			recordMethod(req.Method, req.Params)
			ok(req.ID, map[string]any{"sessionId": fakeSessionID})
		case "session/resume", "session/load", "session/set_config_option":
			recordMethod(req.Method, req.Params)
			ok(req.ID, map[string]any{})
		case "session/prompt":
			go func(id json.RawMessage) {
				runFakeScript(script, update)
				ok(id, map[string]any{
					"stopReason": "end_turn",
					"usage":      map[string]any{"inputTokens": 3, "outputTokens": 2},
				})
			}(req.ID)
		case "session/cancel":
			// 通知，无需响应。
		default:
			if len(req.ID) > 0 {
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID,
					"error": map[string]any{"code": -32601, "message": "unknown method " + req.Method}})
			}
		}
	}
}

// runFakeScript 按脚本推送一轮更新。
func runFakeScript(script string, update func(string, map[string]any)) {
	switch script {
	case "stderr":
		// 把子进程拿到的凭据写进 dump 文件（测试据此断言「注入成功但没外泄」）。
		if dump := os.Getenv(fakeDumpEnv); dump != "" {
			_ = os.WriteFile(dump, []byte(os.Getenv("OPENAI_API_KEY")), 0o600)
		}
		fmt.Fprintln(os.Stderr, "agent stderr with key: "+os.Getenv("OPENAI_API_KEY"))
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "ok"},
		})
	default:
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "hello "},
		})
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "shell",
			"kind": "execute", "status": "in_progress",
			"rawInput": map[string]any{"command": "echo hi"},
		})
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "tool_call_update", "toolCallId": "c1",
			"status": "completed", "rawOutput": "hi\n",
		})
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "world"},
		})
	}
}
