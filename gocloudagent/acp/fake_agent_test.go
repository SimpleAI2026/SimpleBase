// 文件说明：fake_agent_test.go — 脚本化假 ACP Agent（测试二进制自我重放），覆盖握手 / 流式 / 权限 / 恢复 / 取消 / 退出 / 溢出
//
// 用法
//
//	go test ./acp/
//	TestMain 在 FAKE_ACP_AGENT=1 时把测试二进制当作 ACP Agent 执行；
//	FAKE_ACP_SCRIPT 选择脚本：
//	  basic / bigline / subagent / exit / hold / stderr / repeat / notice
//	  permission / resume / load / none / newfail / noid / noinit
//	  overflow / cancel / tree / error401 / error404 / maxtokens / hangstderr
//	FAKE_ACP_DUMP 非空时把收到的方法、取消通知与子进程 pid 追加写入该文件。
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
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeDumpEnv = "FAKE_ACP_DUMP"

// TestMain 让测试二进制在被当作 Agent 拉起时扮演 Agent。
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_ACP_AGENT") == "1" {
		runFakeAgent()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// dumpLine 追加一行记录到 FAKE_ACP_DUMP（仅测试用）。
func dumpLine(line string) {
	path := os.Getenv(fakeDumpEnv)
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

// spawnSelf 以另一个脚本把测试二进制拉成子进程（用于孙进程回收）。
func spawnSelf(script string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "FAKE_ACP_AGENT=1", "FAKE_ACP_SCRIPT="+script)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// runFakeAgent 是最小 ACP Agent：应答 initialize / session/new / session/prompt，
// 并按脚本推送 session/update 通知。
func runFakeAgent() {
	script := os.Getenv("FAKE_ACP_SCRIPT")
	switch script {
	case "tree-child":
		dumpLine(fmt.Sprintf("tree pid=%d role=child", os.Getpid()))
		if _, err := spawnSelf("tree-grandchild"); err != nil {
			dumpLine("tree spawn error=" + err.Error())
		}
		time.Sleep(60 * time.Second)
		return
	case "tree-grandchild":
		dumpLine(fmt.Sprintf("tree pid=%d role=grandchild", os.Getpid()))
		time.Sleep(60 * time.Second)
		return
	}

	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()

	var writeMu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = w.Write(b)
		_ = w.WriteByte('\n')
		_ = w.Flush()
	}
	update := func(params map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": MethodSessionUpdate, "params": params})
	}
	cancelCh := make(chan struct{}, 1)
	sessionID := "sess-1"

	// 反向请求（权限询问）的响应通过 id 回到等待的 goroutine。
	var pendingMu sync.Mutex
	pending := map[string]chan json.RawMessage{}
	nextAgentID := 0
	callAgentRequest := func(method string, params any) (json.RawMessage, *rpcError) {
		pendingMu.Lock()
		nextAgentID++
		id := fmt.Sprintf("fake-agent-%d", nextAgentID)
		ch := make(chan json.RawMessage, 1)
		pending[id] = ch
		pendingMu.Unlock()
		send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		select {
		case raw := <-ch:
			var env struct {
				Result json.RawMessage `json:"result"`
				Error  *rpcError       `json:"error"`
			}
			_ = json.Unmarshal(raw, &env)
			pendingMu.Lock()
			delete(pending, id)
			pendingMu.Unlock()
			return env.Result, env.Error
		case <-time.After(5 * time.Second):
			pendingMu.Lock()
			delete(pending, id)
			pendingMu.Unlock()
			return nil, &rpcError{Code: -32000, Message: "permission request timed out"}
		}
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
		if req.Method == "" {
			// 客户端对反向请求的响应。
			key := strings.Trim(string(req.ID), `"`)
			pendingMu.Lock()
			ch, ok := pending[key]
			pendingMu.Unlock()
			if ok {
				select {
				case ch <- append(json.RawMessage(nil), line...):
				default:
				}
			}
			continue
		}
		dumpLine("method=" + req.Method)
		if script == "hangstderr" {
			// 握手期间只往 stderr 写原因、从不回 initialize：模拟 node 缺失一类的启动失败。
			fmt.Fprintln(os.Stderr, "fatal: cannot start codex")
			time.Sleep(30 * time.Second)
			return
		}
		switch {
		case req.Method == MethodInitialize:
			caps := map[string]any{
				"loadSession":         true,
				"sessionCapabilities": map[string]any{"resume": map[string]any{}},
			}
			switch script {
			case "load":
				caps = map[string]any{"loadSession": true}
			case "none":
				caps = map[string]any{}
			}
			if script == "noinit" {
				continue
			}
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"protocolVersion":   ProtocolVersionNumber,
				"agentCapabilities": caps,
			}})
		case req.Method == MethodSessionNew:
			switch script {
			case "newfail":
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": "session/new failed"}})
			case "noid":
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
			default:
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"sessionId": "sess-1"}})
			}
		case req.Method == MethodSessionResume:
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID != "" {
				sessionID = p.SessionID
			}
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"sessionId": "sess-resumed"}})
		case req.Method == MethodSessionLoad:
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID != "" {
				sessionID = p.SessionID
			}
			// session/load 会重放历史；重放期间 Runner 必须抑制事件。
			update(map[string]any{"sessionId": sessionID, "update": map[string]any{
				"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "replayed-history"},
			}})
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
		case req.Method == MethodSessionPrompt:
			sid := sessionID
			go func(id json.RawMessage) {
				reply := func(result map[string]any) {
					send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
				}
				usage := map[string]any{"inputTokens": 11, "outputTokens": 7, "cachedReadTokens": 3, "reasoningTokens": 1}
				endTurn := func() {
					reply(map[string]any{"stopReason": StopEndTurn, "usage": usage})
				}
				switch script {
				case "bigline":
					big := strings.Repeat("x", 11<<20)
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute", "status": StatusInProgress,
					}})
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted,
						"rawOutput": big,
					}})
				case "subagent":
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateSubagent, "sessionId": sid + ":subagent:t1", "description": "explore",
					}})
					update(map[string]any{"sessionId": sid + ":subagent:t1", "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c9", "title": "read", "kind": "read", "status": StatusInProgress,
					}})
					update(map[string]any{"sessionId": sid + ":subagent:t1", "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c9", "status": StatusCompleted, "rawOutput": "ok",
					}})
				case "notice":
					// 模拟 codex 对未收录模型的告警：先以独立 agent_message_chunk 到达，再接正文（A-08）。
					for _, text := range []string{
						"Model metadata for `fake-model` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.",
						"OK",
					} {
						update(map[string]any{"sessionId": sid, "update": map[string]any{
							"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text},
						}})
					}
				case "exit":
					os.Exit(3)
				case "stderr":
					fmt.Fprintln(os.Stderr, "leaking key: "+os.Getenv("FAKE_LEAK"))
					endTurn()
					return
				case "hold":
					time.Sleep(3 * time.Second)
				case "cancel":
					select {
					case <-cancelCh:
					case <-time.After(5 * time.Second):
					}
					reply(map[string]any{"stopReason": StopCancelled, "usage": usage})
					return
				case "permission":
					res, rerr := callAgentRequest(MethodSessionRequestPermission, map[string]any{
						"sessionId": sid,
						"toolCall":  map[string]any{"toolCallId": "perm-call", "title": "write file"},
						"options": []map[string]any{
							{"optionId": "allow-1", "name": "Allow", "kind": "allow_once"},
							{"optionId": "reject-1", "name": "Reject", "kind": "reject_once"},
						},
					})
					text := "permission-error:" + fmt.Sprint(rerr)
					if rerr == nil {
						text = "permission:" + string(res)
					}
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text},
					}})
				case "perm-question":
					res, rerr := callAgentRequest(MethodSessionRequestPermission, map[string]any{
						"sessionId": sid,
						"toolCall":  map[string]any{"toolCallId": "pq-1", "title": "AskUserQuestion", "rawInput": map[string]any{"question": "选哪个框架？"}},
						"options": []map[string]any{
							{"optionId": "vue", "name": "Vue 3", "kind": "allow_once"},
							{"optionId": "react", "name": "React", "kind": "allow_once"},
						},
					})
					text := "pq-error:" + fmt.Sprint(rerr)
					if rerr == nil {
						text = "pq:" + string(res)
					}
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text},
					}})
				case "elicit-form":
					res, rerr := callAgentRequest(MethodElicitationCreate, map[string]any{
						"mode":       "form",
						"message":    "请选择环境",
						"sessionId":  sid,
						"toolCallId": "el-1",
						"requestedSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"env": map[string]any{"type": "string", "title": "目标环境"},
							},
						},
					})
					text := "elicit-error:" + fmt.Sprint(rerr)
					if rerr == nil {
						text = "elicit:" + string(res)
					}
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text},
					}})
				case "elicit-url":
					res, rerr := callAgentRequest(MethodElicitationCreate, map[string]any{
						"mode":          "url",
						"message":       "sign in",
						"elicitationId": "e-url",
						"url":           "https://example.com/auth",
						"requestId":     7,
					})
					text := "elicit-error:" + fmt.Sprint(rerr)
					if rerr == nil {
						text = "elicit:" + string(res)
					}
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": text},
					}})
				case "repeat":
					for i := 1; i <= 5; i++ {
						update(map[string]any{"sessionId": sid, "update": map[string]any{
							"sessionUpdate": UpdateToolCall, "toolCallId": fmt.Sprintf("r%d", i),
							"title": "shell", "kind": "execute", "status": StatusInProgress,
							"rawInput": map[string]any{"command": "echo loop"},
						}})
					}
				case "error401":
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": "session_info_update",
						"_meta": map[string]any{"codex": map[string]any{"error": map[string]any{
							"message":        "unauthorized",
							"codexErrorInfo": map[string]any{"unauthorized": map[string]any{"httpStatusCode": 401}},
						}}},
					}})
				case "error404":
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": "session_info_update",
						"_meta": map[string]any{"codex": map[string]any{"error": map[string]any{
							"message":        "not found",
							"codexErrorInfo": map[string]any{"notFound": map[string]any{"httpStatusCode": 404}},
						}}},
					}})
				case "maxtokens":
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "partial"},
					}})
					reply(map[string]any{"stopReason": StopMaxTokens, "usage": usage})
					return
				case "overflow":
					for i := 0; i < 4000; i++ {
						update(map[string]any{"sessionId": sid, "update": map[string]any{
							"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusInProgress,
						}})
					}
					endTurn()
					return
				case "rpcerror":
					send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": "rpc boom"}})
					return
				case "tree":
					dumpLine(fmt.Sprintf("tree pid=%d role=agent", os.Getpid()))
					if _, err := spawnSelf("tree-child"); err != nil {
						dumpLine("tree spawn error=" + err.Error())
					}
					time.Sleep(60 * time.Second)
					return
				case "noinit", "newfail", "noid", "none":
					// 不应到达 prompt。
				default:
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "hello "},
					}})
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateToolCall, "toolCallId": "c1", "title": "shell", "kind": "execute", "status": StatusInProgress,
						"rawInput": map[string]any{"command": "echo hi"},
					}})
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateToolCallUpdate, "toolCallId": "c1", "status": StatusCompleted, "rawOutput": "hi\n",
					}})
					update(map[string]any{"sessionId": sid, "update": map[string]any{
						"sessionUpdate": UpdateAgentMessageChunk, "content": map[string]any{"type": "text", "text": "world"},
					}})
				}
				endTurn()
			}(req.ID)
		case req.Method == MethodSessionCancel:
			dumpLine("cancel sessionId=" + sessionID)
			select {
			case cancelCh <- struct{}{}:
			default:
			}
		case req.Method == MethodSessionSetConfigOption:
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
		default:
			if len(req.ID) > 0 {
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unknown method " + req.Method}})
			}
		}
	}
}

var _ = io.Discard
