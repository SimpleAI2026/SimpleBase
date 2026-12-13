// 文件说明：fake_agent_test.go — 脚本化假 ACP Agent（测试二进制自我重放）
//
// 用法
//
//	go test ./cli/
//	TestMain 在 GOCLOUDAGENT_FAKE_ACP=1 时把测试二进制当作 ACP Agent 执行；
//	GOCLOUDAGENT_FAKE_SCRIPT 选择脚本（basic / mcp / replan / stderr）。
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/fake_agent_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/mcp（仅 replan 脚本调用本地 MCP 工具）
//	[同包] group_test.go, secret_test.go
//
// 主要符号
//
//	const fakeAgentEnv / fakeScriptEnv / fakeTargetEnv
//	func TestMain(m *testing.M)
//	func runFakeAgent()
//	func runFakeScript(script string, servers []map[string]any, update func(string, map[string]any))
//	func callFakePlanTool(servers []map[string]any) string

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// 假 Agent 的环境变量与固定会话 id。
const (
	fakeAgentEnv  = "GOCLOUDAGENT_FAKE_ACP"
	fakeScriptEnv = "GOCLOUDAGENT_FAKE_SCRIPT"
	fakeTargetEnv = "GOCLOUDAGENT_FAKE_TARGET"
	fakeDumpEnv   = "GOCLOUDAGENT_FAKE_DUMP"
	fakeSessionID = "sess-fake-1"
)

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

	var servers []map[string]any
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
			var p struct {
				MCPServers []map[string]any `json:"mcpServers"`
			}
			_ = json.Unmarshal(req.Params, &p)
			servers = p.MCPServers
			ok(req.ID, map[string]any{"sessionId": fakeSessionID})
		case "session/resume", "session/load", "session/set_config_option":
			ok(req.ID, map[string]any{})
		case "session/prompt":
			go func(id json.RawMessage) {
				runFakeScript(script, servers, update)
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
func runFakeScript(script string, servers []map[string]any, update func(string, map[string]any)) {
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
	case "mcp":
		names := make([]string, 0, len(servers))
		for _, s := range servers {
			if n, ok := s["name"].(string); ok {
				names = append(names, n)
			}
		}
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "mcp:" + strings.Join(names, ",")},
		})
	case "replan":
		update(fakeSessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "plan:" + callFakePlanTool(servers)},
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

// callFakePlanTool 通过 session/new 下发的 MCP 地址调用本地 plan 工具（action=replan）。
func callFakePlanTool(servers []map[string]any) string {
	url := ""
	for _, s := range servers {
		if n, _ := s["name"].(string); n == planMCPName {
			url, _ = s["url"].(string)
		}
	}
	if url == "" {
		return "no plan server"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, err := mcp.ConnectHTTP(ctx, planMCPName, mcp.HTTPOptions{
		Endpoint:   url,
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	})
	if err != nil {
		return "connect error: " + err.Error()
	}
	defer session.Close()
	target := os.Getenv(fakeTargetEnv)
	if target == "" {
		target = "assistant"
	}
	args, _ := json.Marshal(map[string]any{
		"action": plan.ActionReplan,
		"goal":   "重新分工",
		"dispatches": []map[string]any{{
			"ref": "d1", "target_kind": plan.TargetAgent, "target_id": target,
			"message": "继续做剩下的事",
		}},
	})
	res, err := session.CallTool(ctx, plan.ToolPlan, args)
	if err != nil {
		return "call error: " + err.Error()
	}
	return res.Text
}
