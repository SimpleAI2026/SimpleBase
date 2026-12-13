// 文件说明：mcp_builtin_run_test.go — run 级 MCP 端点（POST /v1/projects/:projectID/agent-runs/:runID/mcp）的授权与生命周期测试
//
// 用法
//
//	go test ./internal/api -run 'TestRunMCP'
//
// 调用架构
//
//	[上游] go test
//	         │ 真实 router + 委托令牌（codex-acp 回连的同一入口）
//	         ▼
//	[本文件] internal/api/mcp_builtin_run_test.go
//	         │ 依赖
//	         ▼
//	[下游] internal/agentrun（RunMCPSession）、internal/systemdb、internal/auth
//	[同包] agent_skills_router_e2e_test.go（newSkillRouterEnv）、mcp_builtin_run.go
//
// 主要符号
//
//	newRunMCPEnv(t *testing.T) *skillRouterEnv
//	seedRunMCP(t *testing.T, env *skillRouterEnv, status string) systemdb.AgentRun
//	TestRunMCPRequiresRunToken(t *testing.T)
//	TestRunMCPRejectsCrossRunToken(t *testing.T)
//	TestRunMCPUnknownRunNotFound(t *testing.T)
//	TestRunMCPTerminalRunNotFound(t *testing.T)
//	TestRunMCPServesToolsForLiveRun(t *testing.T)

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

const (
	runMCPInitialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"harness","version":"v0"}}}`
	runMCPToolsList  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
)

// newRunMCPEnv 复用真实 router 环境并打开内置 MCP（run 级端点的前置）。
func newRunMCPEnv(t *testing.T) *skillRouterEnv {
	t.Helper()
	env := newSkillRouterEnv(t)
	env.deps.Config.Agent.MCP.Builtin = true
	env.echo = NewRouter(env.deps)
	return env
}

// seedRunMCP 造一条属于内置助手的 run 行（状态由调用方给）。
func seedRunMCP(t *testing.T, env *skillRouterEnv, status string) systemdb.AgentRun {
	t.Helper()
	ctx := context.Background()
	agents, err := env.store.ListCloudAgents(ctx, "proj-1")
	if err != nil || len(agents) == 0 {
		t.Fatalf("seeded agents: %v (%d)", err, len(agents))
	}
	run, err := env.store.CreateAgentRun(ctx, systemdb.AgentRun{
		ProjectID: "proj-1", ThreadID: env.createThread(t), AgentID: agents[0].ID,
		Status: status, Source: systemdb.AgentRunSourceManual,
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	return run
}

// runMCPToken 用运行时同款 secret 为指定 run 签发委托令牌。
func runMCPToken(t *testing.T, runID string) string {
	t.Helper()
	p := auth.Principal{
		UserID: "u-1", Role: auth.RoleUser, TenantID: "tenant-1",
		ProjectIDs:  map[string]struct{}{"proj-1": {}},
		Permissions: auth.PermissionsForRole(auth.RoleUser),
	}
	tok, err := auth.IssueDelegation("test-secret", p, "proj-1", runID, time.Minute, time.Now())
	if err != nil {
		t.Fatalf("issue delegation: %v", err)
	}
	return tok
}

// postRunMCP 向 run 级端点发一条 JSON-RPC 消息（sessionID 非空时带会话头）。
func postRunMCP(env *skillRouterEnv, runID, bearer, sessionID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/proj-1/agent-runs/"+runID+"/mcp", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+bearer)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	rec := httptest.NewRecorder()
	env.echo.ServeHTTP(rec, req)
	return rec
}

// 只有签发给本 run 的委托令牌能进：API Key 主体一律 403（助手不能经普通凭据回连自己的工具面）。
func TestRunMCPRequiresRunToken(t *testing.T) {
	env := newRunMCPEnv(t)
	run := seedRunMCP(t, env, systemdb.AgentRunRunning)
	rec := postRunMCP(env, run.ID, "sk-router-e2e-key", "", runMCPInitialize)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("api key principal: got %d %s", rec.Code, rec.Body.String())
	}
}

// 跨 run 越权：令牌签给 run A，用在 run B 上必须 403。
func TestRunMCPRejectsCrossRunToken(t *testing.T) {
	env := newRunMCPEnv(t)
	runA := seedRunMCP(t, env, systemdb.AgentRunRunning)
	runB := seedRunMCP(t, env, systemdb.AgentRunRunning)
	rec := postRunMCP(env, runB.ID, runMCPToken(t, runA.ID), "", runMCPInitialize)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-run token: got %d %s", rec.Code, rec.Body.String())
	}
}

// run 不存在：令牌有效但没有可挂载的 run → 404。
func TestRunMCPUnknownRunNotFound(t *testing.T) {
	env := newRunMCPEnv(t)
	rec := postRunMCP(env, "no-such-run", runMCPToken(t, "no-such-run"), "", runMCPInitialize)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown run: got %d %s", rec.Code, rec.Body.String())
	}
}

// 终态 run：令牌随 run 收尾作废 → 404（子进程不能再调工具）。
func TestRunMCPTerminalRunNotFound(t *testing.T) {
	env := newRunMCPEnv(t)
	run := seedRunMCP(t, env, systemdb.AgentRunCompleted)
	rec := postRunMCP(env, run.ID, runMCPToken(t, run.ID), "", runMCPInitialize)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("terminal run: got %d %s", rec.Code, rec.Body.String())
	}
}

// 在途 run：握手成功，工具面含规划工具（plan / explore / reflect）。
func TestRunMCPServesToolsForLiveRun(t *testing.T) {
	env := newRunMCPEnv(t)
	run := seedRunMCP(t, env, systemdb.AgentRunRunning)
	token := runMCPToken(t, run.ID)

	init := postRunMCP(env, run.ID, token, "", runMCPInitialize)
	if init.Code != http.StatusOK {
		t.Fatalf("initialize: got %d %s", init.Code, init.Body.String())
	}
	if !strings.Contains(init.Body.String(), "protocolVersion") {
		t.Fatalf("initialize result: %s", init.Body.String())
	}
	// 端点是 stateless + JSONResponse 的 Streamable HTTP：不发会话头，也不需要 initialized 通知。
	tools := postRunMCP(env, run.ID, token, "", runMCPToolsList)
	if tools.Code != http.StatusOK {
		t.Fatalf("tools/list: got %d %s", tools.Code, tools.Body.String())
	}
	for _, want := range []string{"plan", "explore", "reflect"} {
		if !strings.Contains(tools.Body.String(), want) {
			t.Fatalf("tools/list missing %s: %s", want, tools.Body.String())
		}
	}
}
