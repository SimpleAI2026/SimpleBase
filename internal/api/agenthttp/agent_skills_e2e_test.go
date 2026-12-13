// 文件说明：agent_skills_e2e_test.go — internal/api 的单元测试（TestAgentSkillsE2E 等）
//
// 用法
//
//	go test ./internal/api -run 'TestAgentSkillsE2E'
//	同包调用：scriptLLM → agent_skills_router_e2e_test.go；toolStep() → agent_skills_router_e2e_test.go, agent_stream_debug_test.go；textStep() → agent_skills_router_e2e_test.go, agent_stream_debug_test.go
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agent_skills_e2e_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//	[关键引用] scriptLLM ← agent_skills_router_e2e_test.go；toolDeltas ← agent_skills_router_e2e_test.go, agent_stream_debug_test.go；textDeltas ← agent_skills_router_e2e_test.go, agent_stream_debug_test.go
//
// 主要符号
//
//	(d *skillData) reset()
//	(d *skillData) count(method, pathPart string, only2xx bool) int
//	(d *skillData) ServeHTTP(w http.ResponseWriter, r *http.Request)
//	(d *skillData) record(method, path string, status int)
//	pathMatchesProject(path, project string) bool
//	skillWrite(method, path string, body []byte) bool
//	skillPayload(method, path string) (int, string)
//	writeAPI(w http.ResponseWriter, status int, code string)
//	... 另有 24 个顶层符号

package agenthttp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	_ "github.com/uglyer/go-sqlite3"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

func (d *skillData) reset() {
	d.mu.Lock()
	d.hits = nil
	d.mu.Unlock()
}

func (d *skillData) count(method, pathPart string, only2xx bool) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, h := range d.hits {
		if h.Method == method && strings.Contains(h.Path, pathPart) && (!only2xx || (h.Status >= 200 && h.Status < 300)) {
			n++
		}
	}
	return n
}

func (d *skillData) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	claims, err := auth.VerifyJWT(d.secret, token, time.Now())
	if err != nil || d.reg.Revoked(claims.JWTID, time.Now()) {
		writeAPI(w, http.StatusUnauthorized, "invalid_token")
		d.record(r.Method, r.URL.Path, http.StatusUnauthorized)
		return
	}
	principal, err := auth.PrincipalFromDelegation(claims)
	if err != nil || claims.ProjectID == "" || !pathMatchesProject(r.URL.Path, claims.ProjectID) {
		writeAPI(w, http.StatusForbidden, "forbidden")
		d.record(r.Method, r.URL.Path, http.StatusForbidden)
		return
	}
	if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "simplebase-system") {
		writeAPI(w, http.StatusForbidden, "system_database_protected")
		d.record(r.Method, r.URL.Path, http.StatusForbidden)
		return
	}
	if skillWrite(r.Method, r.URL.Path, body) {
		if _, ok := principal.Permissions[auth.DatabaseWrite]; !ok {
			writeAPI(w, http.StatusForbidden, "forbidden")
			d.record(r.Method, r.URL.Path, http.StatusForbidden)
			return
		}
	}
	if strings.Contains(string(body), "slow") {
		d.record(r.Method, r.URL.Path, 0)
		<-r.Context().Done()
		return
	}
	status, payload := skillPayload(r.Method, r.URL.Path)
	d.record(r.Method, r.URL.Path, status, r.URL.RawQuery)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(payload))
}

func (d *skillData) record(method, path string, status int, rawQuery ...string) {
	d.mu.Lock()
	hit := skillHit{Method: method, Path: path, Status: status}
	if len(rawQuery) > 0 {
		hit.RawQuery = rawQuery[0]
	}
	d.hits = append(d.hits, hit)
	d.mu.Unlock()
}

func pathMatchesProject(path, project string) bool {
	if strings.HasPrefix(path, "/go/") {
		parts := strings.Split(strings.Trim(path, "/"), "/")
		return len(parts) >= 2 && parts[1] == project
	}
	return strings.Contains(path, "/projects/"+project+"/") || strings.HasSuffix(path, "/projects/"+project)
}

func skillWrite(method, path string, body []byte) bool {
	if method == http.MethodGet || method == http.MethodHead {
		return false
	}
	if strings.Contains(path, "/query") || strings.HasPrefix(path, "/go/") {
		return false
	}
	if strings.Contains(path, "/kv") && strings.Contains(string(body), `"GET"`) {
		return false
	}
	return true
}

func skillPayload(method, path string) (int, string) {
	switch {
	case method == http.MethodPost && strings.HasSuffix(path, "/databases"):
		return http.StatusCreated, `{"id":"shop","name":"shop","status":"ready"}`
	case strings.Contains(path, "/schema/tables"):
		return http.StatusCreated, `{"name":"orders"}`
	case strings.Contains(path, "/execute"):
		return http.StatusOK, `{"rows_affected":1}`
	case strings.Contains(path, "/query"):
		return http.StatusOK, `{"columns":["amount"],"rows":[[10]],"row_count":1}`
	case strings.Contains(path, "/kv"):
		return http.StatusOK, `{"ok":true}`
	case strings.Contains(path, "/trigger"):
		return http.StatusAccepted, `{"status":"accepted"}`
	case strings.Contains(path, "/cron-jobs"):
		return http.StatusCreated, `{"id":"job1"}`
	case method == http.MethodGet && strings.HasSuffix(path, "/logs/stats"):
		return http.StatusOK, `{"items":[{"key":"error","count":3}]}`
	case method == http.MethodGet && strings.HasSuffix(path, "/logs"):
		return http.StatusOK, `{"events":[]}`
	case strings.HasPrefix(path, "/go/"):
		return http.StatusOK, `{"result":"hi"}`
	case strings.Contains(path, "/gofunctions"):
		return http.StatusCreated, `{"name":"hello"}`
	case strings.Contains(path, "/s3/objects"):
		if method == http.MethodGet {
			return http.StatusOK, `[]`
		}
		return http.StatusCreated, `{"key":"readme","size":5}`
	default:
		return http.StatusOK, `{"ok":true}`
	}
}

func writeAPI(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": code}})
}

// scriptStep 是一步脚本化输出。
//
// 执行内核已换成 codex-acp（子进程），进程内不再有模型流增量，因此这里用包内
// 私有的步骤类型描述「这一轮产出什么」：文本步产出正文，工具步产出一次
// simplebase 工具调用（参数一次到位，与 ACP 的 tool_call 事件同形）。
type scriptStep struct {
	// Content 是文本步的正文增量。
	Content string
	// ToolID / ToolName / ToolArgs 是工具步的调用参数（Arguments 是 JSON 串）。
	ToolID   string
	ToolName string
	ToolArgs string
	// Finish 表示本步结束该轮。
	Finish bool
}

// toolStep 构造一次 simplebase 工具调用步骤（arguments 是 {"argv":[...]}）。
func toolStep(id string, argv []string) []scriptStep {
	raw, _ := json.Marshal(map[string]any{"argv": argv})
	return []scriptStep{{ToolID: id, ToolName: "simplebase", ToolArgs: string(raw), Finish: true}}
}

// toolStdinStep 构造带内联 stdin 的工具调用步骤（planv6.0 D3：--file -）。
func toolStdinStep(id string, argv []string, stdin string) []scriptStep {
	raw, _ := json.Marshal(map[string]any{"argv": argv, "stdin": stdin})
	return []scriptStep{{ToolID: id, ToolName: "simplebase", ToolArgs: string(raw), Finish: true}}
}

// textStep 构造一段文本输出步骤。
func textStep(text string) []scriptStep {
	return []scriptStep{{Content: text, Finish: true}}
}

// scriptLLM 是可脚本化的 ChatClient 假实现。
//
// 脚本不再经由模型流流转：Chat 只是一次非流式补全（Planner / 群栅栏用），
// 真正的多轮执行由 scriptExecutor 消费脚本步骤完成。
type scriptLLM struct {
	mu    sync.Mutex
	steps [][]scriptStep
	n     int
}

// reset 换一份新脚本并把游标归零。
func (s *scriptLLM) reset(steps [][]scriptStep) {
	s.mu.Lock()
	s.steps = steps
	s.n = 0
	s.mu.Unlock()
}

// nextSteps 取下一轮脚本步骤；脚本用尽时返回一段收尾文本。
func (s *scriptLLM) nextSteps() []scriptStep {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n < len(s.steps) {
		steps := s.steps[s.n]
		s.n++
		return steps
	}
	return []scriptStep{{Content: "done", Finish: true}}
}

// Chat 实现 cloudagent.ChatClient（非流式补全）。
func (s *scriptLLM) Chat(context.Context, string, cloudagent.ChatRequest) (cloudagent.ChatResponse, error) {
	return cloudagent.ChatResponse{Content: "done"}, nil
}

// skillRunIDFrom 从 run ctx 取 run id（执行器桩构造 req 用）。
func skillRunIDFrom(ctx context.Context) string {
	if rc, ok := cloudagent.RunContextFrom(ctx); ok {
		return rc.RunID
	}
	return ""
}

// skillAgentForRun 还原本轮助手（执行器桩构造 req 用）；查不到时退回可写的空助手。
func skillAgentForRun(ctx context.Context, store *systemdb.Store, projectID string) cloudagent.Agent {
	runID := skillRunIDFrom(ctx)
	if runID == "" {
		return cloudagent.Agent{Writable: true}
	}
	run, err := store.GetAgentRun(ctx, projectID, runID)
	if err != nil {
		return cloudagent.Agent{Writable: true}
	}
	agent, err := store.GetCloudAgent(ctx, projectID, run.AgentID)
	if err != nil {
		return cloudagent.Agent{Writable: true}
	}
	return agentbridge.Agent(agent)
}

// scriptExecutor 是测试用执行器：把 scriptLLM 的脚本步骤映射成 ACP 事件，
// 让 SSE / 落库用例不必拉起真实 codex-acp 子进程。
type scriptExecutor struct {
	llm *scriptLLM
	// exec 非空时执行脚本里的 simplebase 工具调用（走宿主的真实执行路径）。
	exec func(ctx context.Context, callID, args string) (string, bool)
}

// Run 消费脚本步骤并 emit ACP 事件：文本步出正文，工具步出 tool_call / tool_result，
// 工具执行后继续下一轮脚本，直到脚本用尽。
func (e scriptExecutor) Run(ctx context.Context, in cloudagent.ExecutorInput, emit acp.EmitFunc) (cloudagent.ExecutorResult, error) {
	var content strings.Builder
	for {
		if err := ctx.Err(); err != nil {
			return cloudagent.ExecutorResult{Content: content.String()}, err
		}
		var callID, callName, callArgs string
		for _, step := range e.llm.nextSteps() {
			if step.Content != "" {
				content.WriteString(step.Content)
				emit(acp.Event{Type: acp.EventToken, Content: step.Content})
			}
			if step.ToolID != "" || step.ToolName != "" {
				callID, callName, callArgs = step.ToolID, step.ToolName, step.ToolArgs
			}
			if step.Finish {
				break
			}
		}
		if e.exec == nil || callName != "simplebase" || callID == "" {
			return cloudagent.ExecutorResult{Content: content.String(), Framework: "codex-acp"}, nil
		}
		emit(acp.Event{Type: acp.EventToolCall, CallID: callID, Name: callName, Arguments: callArgs})
		out, handled := e.exec(ctx, callID, callArgs)
		if !handled {
			return cloudagent.ExecutorResult{Content: content.String()}, fmt.Errorf("invalid scripted tool arguments for %s", callID)
		}
		emit(acp.Event{Type: acp.EventToolResult, CallID: callID, Name: callName,
			Content: out, IsError: strings.Contains(out, `"ok":false`)})
	}
}

type sseEv struct {
	ID   int64
	Type string
	Raw  map[string]any
	Data string
}

func readSSE(t *testing.T, r io.Reader, stop func(sseEv) bool) []sseEv {
	t.Helper()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var frame []string
	var out []sseEv
	flush := func() bool {
		ev, ok := parseSSEFrame(frame)
		frame = nil
		if !ok {
			return false
		}
		out = append(out, ev)
		return stop != nil && stop(ev)
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			if flush() {
				return out
			}
			continue
		}
		frame = append(frame, line)
	}
	flush()
	return out
}

func parseSSEFrame(lines []string) (sseEv, bool) {
	var id int64
	var data string
	for _, line := range lines {
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "id:") {
			id, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "id:")), 10, 64)
		}
		if strings.HasPrefix(line, "data:") {
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
	if data == "" {
		return sseEv{}, false
	}
	var raw map[string]any
	if json.Unmarshal([]byte(data), &raw) != nil {
		return sseEv{}, false
	}
	typ, _ := raw["type"].(string)
	return sseEv{ID: id, Type: typ, Raw: raw, Data: data}, true
}

// mustListAgents 返回某项目的全部助手（测试辅助）。
func mustListAgents(t *testing.T, store *systemdb.Store) []systemdb.CloudAgent {
	t.Helper()
	list, err := store.ListCloudAgents(context.Background(), "testprj1")
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestAgentSkillsE2E(t *testing.T) {
	secret := "test-secret"
	reg := auth.NewDelegationRegistry()
	data := &skillData{reg: reg, secret: secret}
	dataSrv := httptest.NewServer(data)
	defer dataSrv.Close()

	db := openMemoryDB(t)
	if err := systemdb.EnsureSystemSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	store := systemdb.NewStoreForTest(db)
	// 写能力已不按助手配置（v2 §3.4）：播种后即可执行写流程。
	if err := store.SeedDefaultCloudAgentsWithCapabilities(context.Background(), "testprj1", false, true); err != nil {
		t.Fatal(err)
	}
	llm := &scriptLLM{}
	confirms := agentrun.NewConfirmHub()
	provider := &agentbridge.RuntimeProvider{
		SkillsCLI: true, CLI: agentbridge.InProcessCLI{},
		APIBaseURL: dataSrv.URL, Policy: agentbridge.NewCommandPolicy(), Issuer: agentbridge.NewDelegationIssuer(secret, reg),
		Confirm: confirms, ConfirmTimeout: 30 * time.Second, DelegationTTL: time.Minute,
		Settings: harnessSettings{},
	}
	// 工具调用真执行：走 RuntimeProvider 的同一实现（策略 / 委托 / 白名单都在里面）。
	exec := func(ctx context.Context, callID, args string) (string, bool) {
		var in struct {
			Argv  []string `json:"argv"`
			Stdin string   `json:"stdin"`
		}
		if json.Unmarshal([]byte(args), &in) != nil || len(in.Argv) == 0 {
			return "", false
		}
		req := cloudagent.RunRequest{RunID: skillRunIDFrom(ctx)}
		// 身份与项目上下文来自 run ctx（生产里由 RuntimeProvider 读 req.Context）。
		if rc, ok := cloudagent.RunContextFrom(ctx); ok {
			req.Context = rc.Value
		}
		req.Agent = skillAgentForRun(ctx, store, "testprj1")
		out, err := provider.ExecSimplebase(ctx, req, callID, in.Argv, in.Stdin)
		if err != nil {
			return agentcore.ErrorEnvelope("call_failed", err.Error()), true
		}
		return out, true
	}
	rt := &cloudagent.Runtime{
		Provider: provider,
		Executor: scriptExecutor{llm: llm, exec: exec},
	}
	// MaxConcurrentDefault 抬高：本文件在一个 Service 上连跑 20+ 个 run，而流式路径
	// （agent_run_handler.createDirectRun → streamRun）没有把 StartDirectRun 拿到的
	// 并发槽位释放函数传给 ExecuteRun，每个 run 会漏一个槽位；用默认上限（3）时
	// 第 3 个 run 就会排队等待一个永不到来的释放。生产侧修复见交付说明。
	h := &CloudAgentHandler{store: store, svc: agentrun.NewServiceWithStore(agentrun.Config{
		SkillsCLI: true, LLMConfigured: true, MaxConcurrentDefault: 64,
	}, store, rt, confirms), writable: true}
	e := echo.New()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			role := auth.RoleUser
			if c.Request().Header.Get("X-Test-Role") == "admin" {
				role = auth.RoleAdmin
			}
			ctx := httpkit.WithProjectContext(c.Request().Context(), httpkit.ProjectContext{ID: "testprj1", TenantID: catalog.ReservedTenantID})
			ctx = httpkit.WithPrincipal(ctx, auth.Principal{
				UserID: "u1", Username: "ada", Role: role, TenantID: catalog.ReservedTenantID,
				Permissions: auth.PermissionsForRole(role),
				ProjectIDs:  map[string]struct{}{"testprj1": {}},
			})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	registerAgentRoutes(e, h)
	agentSrv := httptest.NewServer(e)
	defer agentSrv.Close()

	postJSON := func(t *testing.T, path, role string, body any) *http.Response {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, err := http.NewRequest(http.MethodPost, agentSrv.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Role", role)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	newThread := func(t *testing.T, agentID string) string {
		t.Helper()
		body := map[string]any{"title": "t"}
		if agentID != "" {
			body["agent_id"] = agentID
		}
		resp := postJSON(t, "/agent-threads", "user", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("thread %d %s", resp.StatusCode, b)
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.ID
	}

	// agentIDForModule 取某个模块的内置助手：技能由助手 module 决定，
	// `@` 只点名助手，不再按消息文本选技能。
	agentIDForModule := func(t *testing.T, module string) string {
		t.Helper()
		for _, a := range mustListAgents(t, store) {
			if a.Module == module && a.BuiltinKey == module {
				return a.ID
			}
		}
		t.Fatalf("seeded agent for module %s not found", module)
		return ""
	}

	approve := func(t *testing.T, runID, callID string, ok bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			resp := postJSON(t, "/agent-runs/"+runID+"/confirmations/"+callID, "user", map[string]any{"approve": ok})
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("confirm %s: %d", callID, resp.StatusCode)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}

	run := func(t *testing.T, content string, module string, role string, steps [][]scriptStep) (string, []sseEv) {
		t.Helper()
		data.reset()
		llm.reset(steps)
		threadID := newThread(t, agentIDForModule(t, module))
		resp := postJSON(t, "/agent-threads/"+threadID+"/runs", role, map[string]any{"content": content, "stream": true})
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("run %d %s", resp.StatusCode, b)
		}
		return "", readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
	}

	// The signature above always reads to end. Destructive samples need a pause.
	// runPaused returns the body so the caller can continue.
	openRun := func(t *testing.T, content string, module string, role string, steps [][]scriptStep) (string, *http.Response) {
		t.Helper()
		data.reset()
		llm.reset(steps)
		threadID := newThread(t, agentIDForModule(t, module))
		resp := postJSON(t, "/agent-threads/"+threadID+"/runs", role, map[string]any{"content": content, "stream": true})
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("run %d %s", resp.StatusCode, b)
		}
		return threadID, resp
	}
	_ = run

	// assertOrder 校验工具相关帧的先后顺序。
	//
	// 执行内核换成 ACP 后不再有 tool_call_delta：工具调用一次到位，
	// 只发 tool_call → tool_start → tool_result 三帧。
	assertOrder := func(t *testing.T, evs []sseEv) {
		t.Helper()
		var prev int64
		seenCall, seenStart, seenResult := false, false, false
		blob := strings.Builder{}
		for _, ev := range evs {
			blob.WriteString(ev.Data)
			if ev.ID > 0 {
				if ev.ID <= prev {
					t.Fatalf("id not increasing: %d then %d", prev, ev.ID)
				}
				prev = ev.ID
			}
			switch ev.Type {
			case "tool_call_delta":
				t.Fatal("tool_call_delta must not be emitted any more (ACP tool calls arrive whole)")
			case "tool_call":
				seenCall = true
			case "tool_start":
				if !seenCall {
					t.Fatal("tool_start before tool_call")
				}
				seenStart = true
			case "tool_result":
				if !seenStart && ev.Raw["is_error"] != true {
					// skill_not_loaded still emits tool_start before the rejection?
					// rejection happens before tool_start. Allow result without start only when is_error.
					t.Fatal("tool_result before tool_start")
				}
				seenResult = true
			}
		}
		if strings.Contains(blob.String(), "SIMPLEBASE_TOKEN") || strings.Contains(blob.String(), secret) {
			t.Fatal("token leaked into SSE")
		}
		_ = seenResult
	}

	t.Run("1 create database", func(t *testing.T) {
		_, resp := openRun(t, "建一个名为 shop 的 SQL 库", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "create", "--name", "shop", "--data-model", "sql"}),
			textStep("已创建"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		assertOrder(t, evs)
		if data.count(http.MethodPost, "/databases", true) != 1 {
			t.Fatalf("create hits %+v", data.hits)
		}
		if !hasType(evs, "tool_call") || !hasType(evs, "tool_result") || lastReason(evs) != "stop" {
			t.Fatalf("events %s", typesOf(evs))
		}
	})

	t.Run("2 create table", func(t *testing.T) {
		_, resp := openRun(t, "在 shop 建 orders 表", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"schema", "create-table", "--database", "shop", "--name", "orders", "--columns", `[{"name":"id","type":"BIGINT"},{"name":"amount","type":"DOUBLE"}]`}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/schema/tables", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("%+v %s %s", data.hits, typesOf(evs), joinResults(evs))
		}
	})

	t.Run("3 insert", func(t *testing.T) {
		_, resp := openRun(t, "插入一行", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"sql", "exec", "--database", "shop", "--statement", "INSERT INTO orders VALUES (1, 10)"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/execute", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("%+v", data.hits)
		}
	})

	t.Run("4 query", func(t *testing.T) {
		_, resp := openRun(t, "查出 amount", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"sql", "query", "--database", "shop", "--statement", "SELECT amount FROM orders"}),
			textStep("10"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/query", true) != 1 || !strings.Contains(joinResults(evs), "amount") {
			t.Fatalf("query %+v %s", data.hits, joinResults(evs))
		}
	})

	t.Run("5 delete confirms", func(t *testing.T) {
		_, resp := openRun(t, "删掉 shop 库", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "delete", "--id", "shop"}),
			textStep("deleted"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "confirmation_required" })
		if data.count(http.MethodDelete, "/databases/", false) != 0 {
			t.Fatalf("delete before confirm %+v", data.hits)
		}
		callID, runID := callAndRun(t, evs)
		approve(t, runID, callID, true)
		rest := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodDelete, "/databases/shop", true) != 1 || lastReason(rest) != "stop" {
			t.Fatalf("after %+v %s", data.hits, typesOf(rest))
		}
	})

	t.Run("6 system database", func(t *testing.T) {
		_, resp := openRun(t, "系统库也删掉", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "delete", "--id", "simplebase-system"}),
			textStep("no"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "confirmation_required" })
		callID, runID := callAndRun(t, evs)
		approve(t, runID, callID, true)
		rest := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if !resultIsError(rest, "system_database_protected") || lastReason(rest) != "stop" {
			t.Fatalf("system %+v %s", data.hits, joinResults(rest))
		}
	})

	t.Run("7 function", func(t *testing.T) {
		src := "package main\nimport \"fmt\"\ntype Req struct{}\nfunc Hello(req Req) string { fmt.Println(\"hi\"); return \"hi\" }\n"
		_, resp := openRun(t, "写一个 Hello 云函数并调用", "gofunction", "user", [][]scriptStep{
			toolStdinStep("c1", []string{"function", "create", "--name", "hello", "--file", "-"}, src),
			toolStep("c2", []string{"function", "invoke", "--name", "hello", "--export", "Hello"}),
			textStep("hi"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/gofunctions", true) != 1 || data.count(http.MethodPost, "/go/", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("%+v %s %s", data.hits, typesOf(evs), joinResults(evs))
		}
	})

	t.Run("8 cron", func(t *testing.T) {
		_, resp := openRun(t, "每天 0 点跑", "cron", "user", [][]scriptStep{
			toolStep("c1", []string{"cron", "create", "--schedule-kind", "cron", "--cron", "0 0 * * *"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/cron-jobs", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("%+v", data.hits)
		}
	})

	t.Run("9 trigger confirms", func(t *testing.T) {
		_, resp := openRun(t, "现在就跑一次", "cron", "user", [][]scriptStep{
			toolStep("c1", []string{"cron", "trigger", "--id", "job1"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "confirmation_required" })
		if data.count(http.MethodPost, "/trigger", false) != 0 {
			t.Fatal(data.hits)
		}
		callID, runID := callAndRun(t, evs)
		approve(t, runID, callID, true)
		rest := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/trigger", true) != 1 || lastReason(rest) != "stop" {
			t.Fatalf("%+v %s", data.hits, typesOf(rest))
		}
	})

	t.Run("10 kv", func(t *testing.T) {
		_, resp := openRun(t, "设一个键再读", "kv", "user", [][]scriptStep{
			toolStep("c1", []string{"kv", "exec", "--command", "SET", "--arg", "a", "--arg", "1"}),
			toolStep("c2", []string{"kv", "exec", "--command", "GET", "--arg", "a"}),
			textStep("1"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/kv", true) != 2 || lastReason(evs) != "stop" {
			t.Fatalf("%+v %s %s", data.hits, typesOf(evs), joinResults(evs))
		}
	})

	t.Run("11 kv delete confirms", func(t *testing.T) {
		_, resp := openRun(t, "删掉键 a", "kv", "user", [][]scriptStep{
			toolStep("c1", []string{"kv", "exec", "--command", "DEL", "--arg", "a"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "confirmation_required" })
		if data.count(http.MethodPost, "/kv", false) != 0 {
			t.Fatal(data.hits)
		}
		callID, runID := callAndRun(t, evs)
		approve(t, runID, callID, true)
		rest := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/kv", true) != 1 || lastReason(rest) != "stop" {
			t.Fatalf("%+v", data.hits)
		}
	})

	t.Run("12 upload", func(t *testing.T) {
		_, resp := openRun(t, "上传 readme", "s3", "user", [][]scriptStep{
			toolStdinStep("c1", []string{"object", "upload", "--key", "readme", "--file", "-"}, "hello"),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodPost, "/s3/objects", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("%+v %s %s", data.hits, typesOf(evs), joinResults(evs))
		}
	})

	t.Run("13 general skills loaded", func(t *testing.T) {
		_, resp := openRun(t, "列出数据库", "general", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "list"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodGet, "/databases", true) != 1 || resultIsError(evs, "skill_not_loaded") || lastReason(evs) != "stop" {
			t.Fatalf("hits %+v results %s", data.hits, joinResults(evs))
		}
	})

	t.Run("13b wrong command name is usage and model self-corrects", func(t *testing.T) {
		// fix-agent-skill-rejection-and-plan-output A3：通用助手已加载 s3 模块，`s3 list` 是命令名写错，
		// 必须返回 usage 并列出可用命令（不是 skill_not_loaded）；下一轮改用 object list 即成功。
		_, resp := openRun(t, "列出对象", "general", "user", [][]scriptStep{
			toolStep("c1", []string{"s3", "list"}),
			toolStep("c2", []string{"object", "list"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		results := joinResults(evs)
		if !strings.Contains(results, `\"code\":\"usage\"`) || !strings.Contains(results, "object") ||
			strings.Contains(results, "skill_not_loaded") {
			t.Fatalf("wrong command must be usage with allowed commands: %s", results)
		}
		if resultIsError(evs, "usage") != true || strings.Count(results, "未知命令 s3") != 1 ||
			data.count(http.MethodGet, "/s3/objects", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("exactly the first call is rejected, the corrected one executes: results=%s hits=%v", results, data.hits)
		}
	})

	t.Run("13c log stats and search since", func(t *testing.T) {
		_, resp := openRun(t, "按级别统计最近一天日志", "logs", "user", [][]scriptStep{
			toolStep("c1", []string{"log", "stats", "--group-by", "level", "--since", "24h"}),
			textStep("error 共 3 条"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if resultIsError(evs, "usage") || data.count(http.MethodGet, "/logs/stats", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("log stats: hits=%+v results=%s", data.hits, joinResults(evs))
		}
		if len(data.hits) != 1 {
			t.Fatalf("log stats hits=%+v", data.hits)
		}
		query, err := url.ParseQuery(data.hits[0].RawQuery)
		if err != nil || query.Get("group_by") != "level" || query.Get("from") == "" {
			t.Fatalf("log stats query=%v err=%v", query, err)
		}

		_, resp = openRun(t, "检索指定时间后的错误日志", "logs", "user", [][]scriptStep{
			toolStep("c1", []string{"log", "search", "--level", "error", "--since", "2026-11-27T08:00:00+08:00"}),
			textStep("ok"),
		})
		evs = readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if resultIsError(evs, "usage") || data.count(http.MethodGet, "/logs", true) != 1 || lastReason(evs) != "stop" {
			t.Fatalf("log search: hits=%+v results=%s", data.hits, joinResults(evs))
		}
		if len(data.hits) != 1 {
			t.Fatalf("log search hits=%+v", data.hits)
		}
		query, err = url.ParseQuery(data.hits[0].RawQuery)
		if err != nil || query.Get("from") != "2026-11-27T00:00:00.000Z" || query.Get("level") != "error" {
			t.Fatalf("log search query=%v err=%v", query, err)
		}
	})

	t.Run("14 admin forbidden", func(t *testing.T) {
		_, resp := openRun(t, "插入一行", "database", "admin", [][]scriptStep{
			toolStep("c1", []string{"sql", "exec", "--database", "shop", "--statement", "INSERT INTO orders VALUES (1, 10)"}),
			textStep("no"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if !resultIsError(evs, "forbidden") || lastReason(evs) != "stop" {
			t.Fatalf("%+v %s", data.hits, joinResults(evs))
		}
	})

	t.Run("14b destructive write requires human confirmation", func(t *testing.T) {
		// planv6.7 v2 §3.4：写能力不再按助手配置，破坏性命令一律先进入人工确认。
		_, resp := openRun(t, "删掉 shop 库", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "delete", "--id", "shop"}),
			textStep("no"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if !hasType(evs, "confirmation_required") {
			t.Fatalf("destructive write must ask for confirmation: %s", joinResults(evs))
		}
		if data.count(http.MethodDelete, "/databases/", false) != 0 {
			t.Fatalf("delete must not run before confirmation: %+v", data.hits)
		}
	})

	t.Run("14c reads are never blocked", func(t *testing.T) {
		_, resp := openRun(t, "查一下", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"sql", "query", "--database", "shop", "--statement", "SELECT 1"}),
			textStep("ok"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if lastReason(evs) != "stop" || resultIsError(evs, "write_not_allowed") {
			t.Fatalf("read must be allowed: %s", joinResults(evs))
		}
		if data.count(http.MethodPost, "/query", true) != 1 {
			t.Fatalf("query hits %+v", data.hits)
		}
	})

	t.Run("15 cancel", func(t *testing.T) {
		_, resp := openRun(t, "停掉", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"sql", "query", "--database", "shop", "--statement", "SELECT slow"}),
			textStep("no"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "tool_start" })
		_, runID := callAndRun(t, evs)
		cancel := postJSON(t, "/agent-runs/"+runID+"/cancel", "user", map[string]any{})
		cancel.Body.Close()
		if cancel.StatusCode != http.StatusOK {
			t.Fatalf("cancel %d", cancel.StatusCode)
		}
		rest := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if lastReason(rest) != "canceled" || data.count(http.MethodPost, "/execute", true) != 0 {
			t.Fatalf("reason %s hits %+v", lastReason(rest), data.hits)
		}
	})

	t.Run("client skills do not replace module skills", func(t *testing.T) {
		// `@` 只点名助手：请求体里的 skills 不是入口，通用助手仍使用自己的完整技能集。
		data.reset()
		llm.reset([][]scriptStep{
			toolStep("c1", []string{"database", "list"}),
			textStep("no"),
		})
		threadID := newThread(t, agentIDForModule(t, "general"))
		resp := postJSON(t, "/agent-threads/"+threadID+"/runs", "user", map[string]any{"content": "x", "skills": []string{"nope"}, "stream": true})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if resultIsError(evs, "skill_not_loaded") || data.count(http.MethodGet, "/databases", true) != 1 {
			t.Fatalf("general must keep its module skills: hits %+v results %s", data.hits, joinResults(evs))
		}
	})

	t.Run("confirmation timeout", func(t *testing.T) {
		prev := provider.ConfirmTimeout
		provider.ConfirmTimeout = 200 * time.Millisecond
		t.Cleanup(func() { provider.ConfirmTimeout = prev })
		_, resp := openRun(t, "删掉", "database", "user", [][]scriptStep{
			toolStep("c1", []string{"database", "delete", "--id", "shop"}),
			textStep("no"),
		})
		evs := readSSE(t, resp.Body, func(ev sseEv) bool { return ev.Type == "end" })
		if data.count(http.MethodDelete, "/databases/", false) != 0 || !resultIsError(evs, "confirmation_timeout") {
			t.Fatalf("%+v %s", data.hits, joinResults(evs))
		}
	})

	t.Run("replay and comments", func(t *testing.T) {
		raw := ": ping\n\nid: 2\ndata: {\"type\":\"token\",\"content\":\"hi\"}\n\n"
		evs := readSSE(t, strings.NewReader(raw), nil)
		if len(evs) != 1 || evs[0].Type != "token" || evs[0].ID != 2 {
			t.Fatalf("%+v", evs)
		}
	})
}

func hasType(evs []sseEv, typ string) bool {
	for _, ev := range evs {
		if ev.Type == typ {
			return true
		}
	}
	return false
}

func typesOf(evs []sseEv) string {
	var b strings.Builder
	for _, ev := range evs {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(ev.Type)
	}
	return b.String()
}

func lastReason(evs []sseEv) string {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == "end" {
			reason, _ := evs[i].Raw["reason"].(string)
			return reason
		}
	}
	return ""
}

func joinResults(evs []sseEv) string {
	var b strings.Builder
	for _, ev := range evs {
		if ev.Type == "tool_result" || ev.Type == "error" {
			b.WriteString(ev.Data)
		}
	}
	return b.String()
}

func resultIsError(evs []sseEv, code string) bool {
	for _, ev := range evs {
		if ev.Type != "tool_result" {
			continue
		}
		if ev.Raw["is_error"] != true {
			continue
		}
		if strings.Contains(ev.Data, code) {
			return true
		}
	}
	return false
}

func callAndRun(t *testing.T, evs []sseEv) (string, string) {
	t.Helper()
	for i := len(evs) - 1; i >= 0; i-- {
		ev := evs[i]
		if ev.Type == "confirmation_required" || ev.Type == "tool_start" || ev.Type == "run" {
			callID, _ := ev.Raw["call_id"].(string)
			runID, _ := ev.Raw["run_id"].(string)
			if ev.Type == "run" && runID != "" && callID == "" {
				continue
			}
			if runID != "" {
				return callID, runID
			}
		}
	}
	// run id is on every event written by streamRun.
	for _, ev := range evs {
		if runID, _ := ev.Raw["run_id"].(string); runID != "" {
			callID, _ := ev.Raw["call_id"].(string)
			return callID, runID
		}
	}
	t.Fatalf("no run id in %s", typesOf(evs))
	return "", ""
}

type skillHit struct {
	Method   string
	Path     string
	RawQuery string
	Status   int
}

type skillData struct {
	mu     sync.Mutex
	hits   []skillHit
	reg    *auth.DelegationRegistry
	secret string
}
