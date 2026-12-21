// 文件说明：agent_routes_test.go — internal/api 的单元测试（TestB3AgentRouteSetLocked、TestB3AgentRoutesAbsentWithoutSystem 等）
//
// 用法
//
//	go test ./internal/api -run 'TestB3AgentRouteSetLocked|TestB3AgentRoutesAbsentWithoutSystem|TestB3AgentScheduleRoutesRemoved|TestB3AgentPlanModeRoutesRemoved'
//	同包调用：diffKeys() → gofunction_cron_routes_test.go
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agent_routes_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//	[关键引用] diffKeys ← gofunction_cron_routes_test.go
//
// 主要符号
//
//	var agentBlockRoutes
//	var agentWriteOps
//	var agentReadOps
//	TestB3AgentRouteSetLocked(t *testing.T)
//	TestB3AgentRoutesAbsentWithoutSystem(t *testing.T)
//	TestB3AgentScheduleRoutesRemoved(t *testing.T)
//	TestB3AgentPlanModeRoutesRemoved(t *testing.T)
//	TestB3AgentWriteRoutesForbiddenWithReadOnlyPermission(t *testing.T)
//	... 另有 4 个顶层符号

package api

// b3_agent_routes_test.go：planv6.0 B3 agent 路由块表征测试。
// 在提取挂载函数前锁定旧实现行为：
//   1. agent 路由集合恰好等于清单；
//   2. deps.System == nil 时整块不挂载（404）；
//   3. 只读权限（DatabaseRead）下写路由 403，读路由可达；
//   4. agent 块全部 require（不带 delegable），委托令牌一律 403；
//   5. writable=false 时写路由被 writeGate 拦截 503；
//   6. POST /agent-threads/:threadID/runs 保持 DatabaseRead + writeGate
//      （创建 run 只需读权限 + 写门禁，B3 不得改成 DatabaseWrite）；
//   7. 旧 /agent-schedules 已整体下线（planv6.6 DC-5）：路由不再挂载，
//      定时执行统一到 /cron-jobs（target_kind=agent）。
//   8. 固定六阶段计划模式的 /plans 路由已下线（planv6.8 B14），整份 Plan 的确认
//      统一走 /agent-turns/:turnID/plan-confirmations（DatabaseWrite + writeGate）。
// status 断言取自当前实现。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// agentBlockRoutes 是 agent 块的完整路由清单（含审批队列与 MCP Server 配置）。
var agentBlockRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/projects/:projectID/agents/modules"},
	{http.MethodGet, "/v1/projects/:projectID/agents"},
	{http.MethodGet, "/v1/projects/:projectID/agents/models"},
	{http.MethodPost, "/v1/projects/:projectID/agents"},
	{http.MethodGet, "/v1/projects/:projectID/agents/:agentID"},
	{http.MethodPatch, "/v1/projects/:projectID/agents/:agentID"},
	{http.MethodDelete, "/v1/projects/:projectID/agents/:agentID"},
	{http.MethodGet, "/v1/projects/:projectID/agent-threads"},
	{http.MethodPost, "/v1/projects/:projectID/agent-threads"},
	{http.MethodGet, "/v1/projects/:projectID/agent-threads/:threadID"},
	{http.MethodPatch, "/v1/projects/:projectID/agent-threads/:threadID"},
	{http.MethodDelete, "/v1/projects/:projectID/agent-threads/:threadID"},
	{http.MethodGet, "/v1/projects/:projectID/agent-threads/:threadID/messages"},
	{http.MethodGet, "/v1/projects/:projectID/agent-threads/:threadID/runs"},
	{http.MethodPost, "/v1/projects/:projectID/agent-threads/:threadID/runs"},
	// planv6.7 v2：协作轮次（发起一轮与创建 run 同权限口径，均为 read + writeGate）。
	{http.MethodGet, "/v1/projects/:projectID/agent-threads/:threadID/turns"},
	{http.MethodPost, "/v1/projects/:projectID/agent-threads/:threadID/turns"},
	{http.MethodGet, "/v1/projects/:projectID/agent-turns/:turnID"},
	{http.MethodGet, "/v1/projects/:projectID/agent-turns/:turnID/events"},
	{http.MethodPost, "/v1/projects/:projectID/agent-turns/:turnID/actions"},
	{http.MethodPost, "/v1/projects/:projectID/agent-turns/:turnID/plan-confirmations"},
	{http.MethodPost, "/v1/projects/:projectID/agent-tasks/:taskID/replies"},
	{http.MethodGet, "/v1/projects/:projectID/agent-human-tasks"},
	{http.MethodGet, "/v1/projects/:projectID/agent-workspace-capabilities"},
	{http.MethodGet, "/v1/projects/:projectID/agent-runs/active"},
	{http.MethodPost, "/v1/projects/:projectID/agent-runs/:runID/cancel"},
	{http.MethodPost, "/v1/projects/:projectID/agent-runs/:runID/confirmations/:callID"},
	{http.MethodPost, "/v1/projects/:projectID/agent-runs/:runID/questions/:callID"},
	{http.MethodGet, "/v1/projects/:projectID/agent-runs/:runID/events"},
	{http.MethodGet, "/v1/projects/:projectID/agent-approvals"},
	// planv6.7 AGC-NAV / v2：群（标签）与成员、输入入口。
	{http.MethodGet, "/v1/projects/:projectID/agent-tags"},
	{http.MethodPost, "/v1/projects/:projectID/agent-tags"},
	{http.MethodPatch, "/v1/projects/:projectID/agent-tags/:tagID"},
	{http.MethodDelete, "/v1/projects/:projectID/agent-tags/:tagID"},
	{http.MethodPost, "/v1/projects/:projectID/agent-tags/:tagID/members"},
	{http.MethodDelete, "/v1/projects/:projectID/agent-tags/:tagID/members/:agentID"},
	{http.MethodPost, "/v1/projects/:projectID/agent-tags/:tagID/events"},
	{http.MethodGet, "/v1/projects/:projectID/mcp/servers"},
	{http.MethodPost, "/v1/projects/:projectID/mcp/servers"},
	{http.MethodPatch, "/v1/projects/:projectID/mcp/servers/:serverID"},
	{http.MethodDelete, "/v1/projects/:projectID/mcp/servers/:serverID"},
	{http.MethodPost, "/v1/projects/:projectID/mcp/servers/:serverID/test"},
	// ACP 变更：集群门户 / 运行监控 / 助手详情 / 一键运行（只读查询 + 低门槛写门禁）。
	{http.MethodGet, "/v1/projects/:projectID/agents/insights"},
	{http.MethodGet, "/v1/projects/:projectID/agents/:agentID/overview"},
	{http.MethodGet, "/v1/projects/:projectID/agents/:agentID/runs"},
	{http.MethodPost, "/v1/projects/:projectID/agents/:agentID/runs"},
	{http.MethodGet, "/v1/projects/:projectID/agent-runs"},
	{http.MethodGet, "/v1/projects/:projectID/agent-runs/:runID"},
}

// agentWriteOps 是 agent 块中标 DatabaseWrite 的路由。
var agentWriteOps = []struct{ method, path string }{
	{http.MethodPost, "/v1/projects/proj-1/agents"},
	{http.MethodPatch, "/v1/projects/proj-1/agents/a1"},
	{http.MethodDelete, "/v1/projects/proj-1/agents/a1"},
	{http.MethodPost, "/v1/projects/proj-1/agent-threads"},
	{http.MethodPatch, "/v1/projects/proj-1/agent-threads/t1"},
	{http.MethodDelete, "/v1/projects/proj-1/agent-threads/t1"},
	{http.MethodPost, "/v1/projects/proj-1/agent-runs/r1/cancel"},
	{http.MethodPost, "/v1/projects/proj-1/agent-runs/r1/confirmations/c1"},
	{http.MethodPost, "/v1/projects/proj-1/agent-runs/r1/questions/c1"},
	// planv6.7 v2：轮次动作（取消 / 重试任务 / 恢复）是破坏性操作，标 DatabaseWrite。
	{http.MethodPost, "/v1/projects/proj-1/agent-turns/tn1/actions"},
	// 整份 Plan 的批准 / 编辑 / 拒绝会直接放行任务执行。
	{http.MethodPost, "/v1/projects/proj-1/agent-turns/tn1/plan-confirmations"},
	// 群写入（含成员与新建并加入）。
	{http.MethodPost, "/v1/projects/proj-1/agent-tags"},
	{http.MethodPatch, "/v1/projects/proj-1/agent-tags/tg1"},
	{http.MethodDelete, "/v1/projects/proj-1/agent-tags/tg1"},
	{http.MethodPost, "/v1/projects/proj-1/agent-tags/tg1/members"},
	{http.MethodDelete, "/v1/projects/proj-1/agent-tags/tg1/members/a1"},
}

// agentReadOps 是块内 DatabaseRead 只读路由（无 handler 外副作用）。
var agentReadOps = []struct{ method, path string }{
	{http.MethodGet, "/v1/projects/proj-1/agents/modules"},
	{http.MethodGet, "/v1/projects/proj-1/agents"},
	{http.MethodGet, "/v1/projects/proj-1/agents/models"},
	{http.MethodGet, "/v1/projects/proj-1/agents/a1"},
	{http.MethodGet, "/v1/projects/proj-1/agent-threads"},
	{http.MethodGet, "/v1/projects/proj-1/agent-threads/t1"},
	{http.MethodGet, "/v1/projects/proj-1/agent-threads/t1/messages"},
	{http.MethodGet, "/v1/projects/proj-1/agent-threads/t1/runs"},
	{http.MethodGet, "/v1/projects/proj-1/agent-runs/active"},
	{http.MethodGet, "/v1/projects/proj-1/agent-runs/r1/events"},
	// planv6.7 v2：轮次与待办的只读查询。
	{http.MethodGet, "/v1/projects/proj-1/agent-threads/t1/turns"},
	{http.MethodGet, "/v1/projects/proj-1/agent-turns/tn1"},
	{http.MethodGet, "/v1/projects/proj-1/agent-turns/tn1/events"},
	{http.MethodGet, "/v1/projects/proj-1/agent-human-tasks"},
	{http.MethodGet, "/v1/projects/proj-1/agent-workspace-capabilities"},
	{http.MethodGet, "/v1/projects/proj-1/agent-tags"},
	// ACP 变更：门户洞察 / 助手概览 / 运行列表 / 单次运行详情。
	{http.MethodGet, "/v1/projects/proj-1/agents/insights"},
	{http.MethodGet, "/v1/projects/proj-1/agents/a1/overview"},
	{http.MethodGet, "/v1/projects/proj-1/agents/a1/runs"},
	{http.MethodGet, "/v1/projects/proj-1/agent-runs"},
	{http.MethodGet, "/v1/projects/proj-1/agent-runs/r1"},
}

// TestB3AgentRouteSetLocked：真实 Routes() 中 agent 路由集合
// 恰好等于清单，无多无少。
func TestB3AgentRouteSetLocked(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	e := NewRouter(deps)

	want := map[string]bool{}
	for _, r := range agentBlockRoutes {
		want[r.method+" "+r.path] = true
	}
	got := map[string]bool{}
	for _, r := range e.Routes() {
		if !strings.Contains(r.Path, "/agents") && !strings.Contains(r.Path, "/agent-threads") &&
			!strings.Contains(r.Path, "/agent-runs") && !strings.Contains(r.Path, "/agent-approvals") &&
			!strings.Contains(r.Path, "/agent-tags") && !strings.Contains(r.Path, "/agent-turns") &&
			!strings.Contains(r.Path, "/agent-tasks") && !strings.Contains(r.Path, "/agent-human-tasks") &&
			!strings.Contains(r.Path, "/agent-workspace-capabilities") &&
			!strings.Contains(r.Path, "/mcp/servers") {
			continue
		}
		got[r.Method+" "+r.Path] = true
	}
	if len(got) != len(want) {
		t.Fatalf("agent route count: got %d want %d\nextra: %v", len(got), len(want), diffKeys(got, want))
	}
	for k := range want {
		if !got[k] {
			t.Fatalf("missing route %s; got=%v", k, keys(got))
		}
	}
}

// TestB3AgentRoutesAbsentWithoutSystem：System == nil 时整块不挂载。
// 断言用 Routes() 集合（不发起请求）：v1 组带 auth 中间件，未认证请求
// 会先被组级伪路由（/v1/projects/:projectID/*）拦成 401，无法区分挂载。
func TestB3AgentRoutesAbsentWithoutSystem(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	deps.System = nil
	e := NewRouter(deps)
	mounted := map[string]bool{}
	for _, r := range e.Routes() {
		if r.Name == "echo_route_not_found" {
			continue
		}
		mounted[r.Method+" "+r.Path] = true
	}
	for _, r := range agentBlockRoutes {
		if mounted[r.method+" "+r.path] {
			t.Fatalf("%s %s: route must not mount without System", r.method, r.path)
		}
	}
}

// TestB3AgentScheduleRoutesRemoved：旧 /agent-schedules 已整体下线
// （planv6.6 DC-5）：任何方法都不得再挂载该路由前缀。
func TestB3AgentScheduleRoutesRemoved(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	e := NewRouter(deps)
	for _, r := range e.Routes() {
		if strings.Contains(r.Path, "/agent-schedules") {
			t.Fatalf("stale route mounted: %s %s", r.Method, r.Path)
		}
	}
}

// TestB3AgentPlanModeRoutesRemoved：固定六阶段计划模式的 /plans 路由已整体下线
// （planv6.8 B14：计划统一由 plan 工具产生，群轮次经 /turns + plan-confirmations）。
func TestB3AgentPlanModeRoutesRemoved(t *testing.T) {
	deps, _ := fullRouterDeps(t)
	e := NewRouter(deps)
	for _, r := range e.Routes() {
		if strings.Contains(r.Path, "/plans") {
			t.Fatalf("stale plan-mode route mounted: %s %s", r.Method, r.Path)
		}
	}
}

// TestB3AgentWriteRoutesForbiddenWithReadOnlyPermission：
// DatabaseRead 身份访问写路由返回 403，读路由可达。
func TestB3AgentWriteRoutesForbiddenWithReadOnlyPermission(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Auth = auth.NewService(&memAuthRepo{rec: auth.APIKeyRecord{
		ID: "key-ro", KeyHash: deps.Auth.HashKey(key), TenantID: "tenant-1",
		ProjectIDs:  []string{"proj-1"},
		Permissions: []auth.Permission{auth.DatabaseRead},
	}}, "secret")
	e := NewRouter(deps)

	for _, op := range agentWriteOps {
		req := httptest.NewRequest(op.method, op.path, strings.NewReader("{}"))
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s: want 403, got %d %s", op.method, op.path, rec.Code, rec.Body.String())
		}
	}
	for _, op := range agentReadOps {
		req := httptest.NewRequest(op.method, op.path, nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		// 只断言通过权限中间件：403=权限拒绝，404=资源不存在（handler 内
		// 正常业务路径，如 agent 不存在），二者都不该发生的是 403。
		if rec.Code == http.StatusForbidden {
			t.Fatalf("%s %s: read route must pass permission gate, got %d %s", op.method, op.path, rec.Code, rec.Body.String())
		}
	}
}

// TestB3AgentCreateRunKeepsReadPermission：POST /agent-threads/:id/runs
// 是 DatabaseRead + writeGate（不是 DatabaseWrite）：DatabaseRead 身份
// 在 writable 实例上必须通过权限中间件（非 403）。
func TestB3AgentCreateRunKeepsReadPermission(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Auth = auth.NewService(&memAuthRepo{rec: auth.APIKeyRecord{
		ID: "key-ro", KeyHash: deps.Auth.HashKey(key), TenantID: "tenant-1",
		ProjectIDs:  []string{"proj-1"},
		Permissions: []auth.Permission{auth.DatabaseRead},
	}}, "secret")
	e := NewRouter(deps)

	req := httptest.NewRequest(http.MethodPost, "/v1/projects/proj-1/agent-threads/t1/runs", strings.NewReader(`{"content":"hi"}`))
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("create run with DatabaseRead must pass permission gate, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestB3AgentRoutesRejectDelegatedTokens：agent 块全部 require
// （无 delegable），委托令牌一律 403（读路由也不放行）。
func TestB3AgentRoutesRejectDelegatedTokens(t *testing.T) {
	env := newSkillRouterEnv(t)
	tok := env.delegationToken(t)

	all := append(append([]struct{ method, path string }{}, agentWriteOps...), agentReadOps...)
	for _, op := range all {
		req := httptest.NewRequest(op.method, op.path, strings.NewReader("{}"))
		req.Header.Set(echoContentType, "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		env.echo.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s: delegated token must be rejected on agent routes, got %d %s", op.method, op.path, rec.Code, rec.Body.String())
		}
	}
}

// TestB3AgentWriteGateOnReadOnlyInstance：Writable=false 时写路由 503
// writer_unavailable。
func TestB3AgentWriteGateOnReadOnlyInstance(t *testing.T) {
	deps, key := fullRouterDeps(t)
	deps.Config.Instance.Writable = false
	e := NewRouter(deps)

	for _, op := range agentWriteOps {
		req := httptest.NewRequest(op.method, op.path, strings.NewReader("{}"))
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+key)
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "writer_unavailable") {
			t.Fatalf("%s %s: want 503 writer_unavailable, got %d %s", op.method, op.path, rec.Code, rec.Body.String())
		}
	}
}

// diffKeys 返回 got 中不在 want 里的 key（诊断用）。
func diffKeys(got, want map[string]bool) []string {
	var out []string
	for k := range got {
		if !want[k] {
			out = append(out, k)
		}
	}
	return out
}
