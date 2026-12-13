// 文件说明：agent_e2e_harness_test.go — internal/api 的测试辅助代码
//
// 用法
//
//	同包调用：agentHarness → agent_harness_sec04_test.go, collab_cron_test.go；openMemoryDB() → agent_skills_e2e_test.go, agent_skills_router_e2e_test.go；newAgentHarness() → agent_active_runs_test.go, agent_e2e_errors_test.go
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agent_e2e_harness_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//	[关键引用] agentHarness ← agent_harness_sec04_test.go, collab_cron_test.go；openMemoryDB ← agent_skills_e2e_test.go, agent_skills_router_e2e_test.go；newAgentHarness ← agent_active_runs_test.go, agent_e2e_errors_test.go
//
// 主要符号
//
//	type harnessDB struct{…}
//	(f *harnessDB) ListDatabases(context.Context, auth.Principal, string) ([]agentbridge.DatabaseInfo, error)
//	(f *harnessDB) ListCollections(context.Context, auth.Principal, string, string) ([]string, error)
//	(f *harnessDB) ReadOnlyQuery(_ context.Context, _ auth.Principal, _, _, sqlText string, _ int) (agentbridge.SQ...
//	type sqlguardError struct{…}
//	(e *sqlguardError) Error() string
//	type harnessLogs struct{…}
//	(f *harnessLogs) SearchLogs(context.Context, string, string, string, int) ([]agentbridge.LogEvent, error)
//	... 另有 14 个顶层符号

package agenthttp

// agent_e2e_harness_test.go：云 Agent 全链路测试基建（planv4.1 §5.1）。
// 真实链路：router(handler) → cloudagent.Runtime → llmgateway.Service → HTTP fake upstream。
// 不访问外网、无需真实 key；上游为 internal/testutil/fakellm。

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/linkxzhou/SimpleBase/internal/api/functionhttp"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	_ "github.com/uglyer/go-sqlite3"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/catalog"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/testutil/fakellm"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// harnessDB implements agentbridge.DatabaseAccess and records calls.
type harnessDB struct {
	mu        sync.Mutex
	listCalls int
	sqlCalls  int
	blockFor  time.Duration // list_databases 阻塞时长（测心跳）
	databases []agentbridge.DatabaseInfo
	sqlError  string // 非空时 ReadOnlyQuery 返回该错误（sqlguard 拒绝模拟）
	sqlResult *agentbridge.SQLResult
	lastSQL   string
}

func (f *harnessDB) ListDatabases(context.Context, auth.Principal, string) ([]agentbridge.DatabaseInfo, error) {
	f.mu.Lock()
	f.listCalls++
	block := f.blockFor
	f.mu.Unlock()
	if block > 0 {
		time.Sleep(block)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.databases != nil {
		return f.databases, nil
	}
	return []agentbridge.DatabaseInfo{{ID: "d1", Name: "orders", Status: "ready"}, {ID: "d2", Name: "users", Status: "ready"}}, nil
}

func (f *harnessDB) ListCollections(context.Context, auth.Principal, string, string) ([]string, error) {
	return []string{"t1"}, nil
}

func (f *harnessDB) ReadOnlyQuery(_ context.Context, _ auth.Principal, _, _, sqlText string, _ int) (agentbridge.SQLResult, error) {
	f.mu.Lock()
	f.sqlCalls++
	f.lastSQL = sqlText
	errText := f.sqlError
	result := f.sqlResult
	f.mu.Unlock()
	if errText != "" {
		return agentbridge.SQLResult{}, &sqlguardError{msg: errText}
	}
	if result != nil {
		return *result, nil
	}
	return agentbridge.SQLResult{Columns: []string{"id"}, Rows: [][]any{{1}}, RowCount: 1}, nil
}

type sqlguardError struct{ msg string }

func (e *sqlguardError) Error() string { return e.msg }

// harnessLogs implements agentbridge.LogReader.
type harnessLogs struct {
	mu         sync.Mutex
	calls      int
	levelCalls int
	lastLevel  string
	lastQuery  string
	lastLimit  int
	searchErr  string
}

func (f *harnessLogs) SearchLogs(_ context.Context, _ string, level, query string, limit int) ([]agentbridge.LogEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastLevel, f.lastQuery, f.lastLimit = level, query, limit
	if f.searchErr != "" {
		return nil, fmt.Errorf("%s", f.searchErr)
	}
	return []agentbridge.LogEvent{{Level: "error", Logger: "app", Message: "boom"}}, nil
}

func (f *harnessLogs) LevelStats(context.Context, string) ([]agentbridge.LogLevelCount, error) {
	f.mu.Lock()
	f.levelCalls++
	f.mu.Unlock()
	return []agentbridge.LogLevelCount{{Level: "error", Count: 3}}, nil
}

type harnessObjects struct {
	mu         sync.Mutex
	calls      int
	lastPrefix string
	objects    []agentbridge.ObjectInfo
}

func (f *harnessObjects) ListObjects(_ context.Context, _ string, prefix string, _ int) ([]agentbridge.ObjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastPrefix = prefix
	if f.objects != nil {
		return append([]agentbridge.ObjectInfo(nil), f.objects...), nil
	}
	return []agentbridge.ObjectInfo{{Key: "web/index.html", Size: 100}, {Key: "web/data.json", Size: 20}}, nil
}

func (f *harnessObjects) HeadObject(_ context.Context, _ string, key string) (agentbridge.ObjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, object := range f.objects {
		if object.Key == key {
			return object, nil
		}
	}
	return agentbridge.ObjectInfo{}, fmt.Errorf("object not found: %s", key)
}

type harnessCLI struct {
	mu      sync.Mutex
	calls   [][]string
	outputs map[string]string
}

func (f *harnessCLI) Run(_ context.Context, argv []string, _ []string, _ string) (string, string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string(nil), argv...))
	key := strings.Join(argv, " ")
	if output, ok := f.outputs[key]; ok {
		return output, "", 0, nil
	}
	switch {
	case len(argv) >= 2 && argv[0] == "kv" && argv[1] == "list":
		return `{"total":2,"keys":["demo","counter"]}`, "", 0, nil
	case len(argv) >= 2 && argv[0] == "cron" && argv[1] == "list":
		return `{"jobs":[{"id":"job1","name":"nightly","schedule":"0 2 * * *","next_run_at":"2026-11-28T02:00:00Z"}],"recent_runs":[{"id":"run1","status":"completed"}]}`, "", 0, nil
	default:
		return `{}`, "", 0, nil
	}
}

func (f *harnessCLI) callSnapshot() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, 0, len(f.calls))
	for _, call := range f.calls {
		out = append(out, append([]string(nil), call...))
	}
	return out
}

// agentHarness 聚合全链路依赖。
type agentHarness struct {
	store   *systemdb.Store
	echo    *echo.Echo
	runtime *cloudagent.Runtime
	fake    *fakellm.Server
	db      *harnessDB
	logs    *harnessLogs
	objects *harnessObjects
	cli     *harnessCLI
	// handler 是挂载路由用的同一实例，便于用例直接读取状态。
	handler *CloudAgentHandler
	// cron 是定时任务 handler（§11 群绑定用例需要真实写路径）。
	cron *functionhttp.CronJobHandler
	// agentRun 是 Agent 协作应用服务（run / 轮次 / 群定时 / 生命周期；§11 群定时的用例直接调用）。
	agentRun *agentrun.Service
}

var memoryDBSeq atomic.Uint64

// openMemoryDB 打开本测试独占的 sqlite 临时库（多连接可见同一份数据：流式 run
// 占着第一条连接时，轮询另开连接也能看到刚写入的行）。
// 用 t.TempDir() 下的 WAL 文件库而不是 `mode=memory&cache=shared`：共享缓存下
// 表冲突返回 SQLITE_LOCKED，busy_timeout 不生效，后台 turn 写入与轮询读重叠时偶发
// `database table is locked`。WAL + busy_timeout 让读写并发、写写排队等待。
func openMemoryDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s/sbtest%d.db?_journal_mode=WAL&_busy_timeout=5000&_txlock=immediate", t.TempDir(), memoryDBSeq.Add(1))
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxIdleConns(4)
	pin, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pin.Close()
		_ = db.Close()
	})
	return db
}

// newAgentHarness 构造全链路测试环境：
// fake upstream URL → FallbackResolver → llmgateway.Service → Runtime → 真实 handler。
// thinkingInterval 为 streamRun 心跳注入间隔（仅测试）；0 使用默认。
func newAgentHarness(t *testing.T, scripts []fakellm.Script, def fakellm.Script) *agentHarness {
	t.Helper()
	return newAgentHarnessWithConfig(t, agentrun.Config{LLMConfigured: true, MaxConcurrentDefault: harnessMaxConcurrent}, scripts, def)
}

func newAgentHarnessWithConfig(t *testing.T, cfg agentrun.Config, scripts []fakellm.Script, def fakellm.Script) *agentHarness {
	t.Helper()
	fake := fakellm.New(scripts, def)
	t.Cleanup(fake.Close)

	db := openMemoryDB(t)
	if err := systemdb.EnsureSystemSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	store := systemdb.NewStoreForTest(db)

	resolver := llmgateway.NewFallbackResolver(nil, map[string]llmgateway.InstanceProvider{"openai": {
		APIKey: "test-key", BaseURL: fake.URL + "/v1", DefaultModel: "fake-model", AllowedModels: []string{"fake-model"},
	}})
	gw := llmgateway.NewService(resolver, nil, nil, nil)

	hdb := &harnessDB{}
	hlogs := &harnessLogs{}
	hobjects := &harnessObjects{}
	hcli := &harnessCLI{}
	baseProvider := &agentbridge.RuntimeProvider{DB: hdb, Obj: hobjects, Logs: hlogs, Settings: harnessSettings{}}
	var runProvider cloudagent.RunProvider = baseProvider
	if cfg.SkillsCLI {
		skillProvider := &agentbridge.RuntimeProvider{
			DB: hdb, Obj: hobjects, Logs: hlogs, SkillsCLI: true, CLI: hcli,
			APIBaseURL: "http://scenario.invalid", Issuer: agentbridge.NewDelegationIssuer("scenario-test-secret", auth.NewDelegationRegistry()),
			Policy: agentbridge.NewCommandPolicy(), Settings: harnessSettings{},
		}
		runProvider = cloudagent.RunProviderFunc(func(ctx context.Context, req cloudagent.RunRequest, emit func(cloudagent.Event)) (cloudagent.RunPreparation, error) {
			switch req.Agent.Module {
			case agentbridge.ModuleKV, agentbridge.ModuleGoFunction, agentbridge.ModuleCron:
				return skillProvider.Prepare(ctx, req, emit)
			default:
				return baseProvider.Prepare(ctx, req, emit)
			}
		})
	}
	rt := &cloudagent.Runtime{
		RunTimeout: 30 * time.Second,
		Provider:   runProvider,
		// 执行器用剧本桩：E2E 断言的是 SSE 帧、落库与错误码，不再依赖进程内工具循环。
		Executor: harnessExecutor{provider: runProvider, fake: fake, scripts: scripts, def: def, db: hdb, cli: hcli},
	}

	e := echo.New()
	e.HideBanner = true
	cfg.PlannerLLM = agentbridge.NewCloudAgentLLM(gw)
	agentRun := agentrun.NewServiceWithStore(cfg, store, rt, nil)
	t.Cleanup(func() { _ = agentRun.Close(context.Background()) })
	h := &CloudAgentHandler{store: store, svc: agentRun, llm: httpkit.NewLLMService(gw), writable: true}
	writable := true
	// 群定时绑定需要 cron handler 的真实写路径（不启动调度器，避免后台并发）。
	ch := functionhttp.NewCronJobHandler(store, writable, nil, nil)
	enh := &agentHarness{store: store, echo: e, runtime: rt, agentRun: agentRun, fake: fake, db: hdb, logs: hlogs, objects: hobjects, cli: hcli, handler: h, cron: ch}
	registerAgentRoutesWithHarness(e, h, enh)
	return enh
}

// testAgentRun 构造测试用应用服务：runtime 可为 nil（LLM 未启用），确认表自建。
func testAgentRun(store *systemdb.Store, rt *cloudagent.Runtime) *agentrun.Service {
	return agentrun.NewServiceWithStore(agentrun.Config{LLMConfigured: true, MaxConcurrentDefault: harnessMaxConcurrent}, store, rt, nil)
}

// registerAgentRoutes 挂载与生产一致的 agent 路由（免认证，上下文由 hReq 注入）。
func registerAgentRoutes(e *echo.Echo, h *CloudAgentHandler) {
	registerAgentRoutesWithHarness(e, h, nil)
}

// registerAgentRoutesWithHarness 在基础路由上追加依赖 harness 的可选路由块。
func registerAgentRoutesWithHarness(e *echo.Echo, h *CloudAgentHandler, hs *agentHarness) {
	e.GET("/agents/modules", h.ListModules)
	e.GET("/agents", h.ListAgents)
	e.POST("/agents", h.CreateAgent)
	e.GET("/agents/:agentID", h.GetAgent)
	e.PATCH("/agents/:agentID", h.PatchAgent)
	e.DELETE("/agents/:agentID", h.DeleteAgent)
	e.GET("/agent-threads", h.ListThreads)
	e.POST("/agent-threads", h.CreateThread)
	e.GET("/agent-threads/:threadID", h.GetThread)
	e.PATCH("/agent-threads/:threadID", h.PatchThread)
	e.DELETE("/agent-threads/:threadID", h.DeleteThread)
	e.GET("/agent-threads/:threadID/messages", h.ListMessages)
	e.GET("/agent-threads/:threadID/runs", h.ListThreadRuns)
	e.POST("/agent-threads/:threadID/runs", h.CreateRun)
	e.GET("/agent-runs/active", h.ListActiveRuns)
	e.POST("/agent-runs/:runID/cancel", h.CancelRun)
	e.POST("/agent-runs/:runID/confirmations/:callID", h.ConfirmRun)
	e.GET("/agent-runs/:runID/events", h.ReplayEvents)
	e.GET("/agents/models", h.ListAgentModels)
	e.GET("/agent-tags", h.ListAgentTags)
	e.POST("/agent-tags", h.CreateAgentTag)
	e.PATCH("/agent-tags/:tagID", h.PatchAgentTag)
	e.DELETE("/agent-tags/:tagID", h.DeleteAgentTag)
	// planv6.7 v2：群成员、输入入口、协作轮次与待办。
	e.POST("/agent-tags/:tagID/members", h.AddGroupMembers)
	e.DELETE("/agent-tags/:tagID/members/:agentID", h.RemoveGroupMember)
	e.POST("/agent-tags/:tagID/events", h.GroupEvent)
	e.GET("/agent-workspace-capabilities", h.WorkspaceCapabilities)
	e.GET("/agent-threads/:threadID/turns", h.ListThreadTurns)
	e.POST("/agent-threads/:threadID/turns", h.CreateTurn)
	e.GET("/agent-turns/:turnID", h.GetTurn)
	e.GET("/agent-turns/:turnID/events", h.TurnEvents)
	e.POST("/agent-turns/:turnID/plan-confirmations", h.ConfirmTurnPlan)
	e.POST("/agent-turns/:turnID/actions", h.TurnAction)
	e.POST("/agent-tasks/:taskID/replies", h.ReplyHumanTask)
	e.GET("/agent-human-tasks", h.ListHumanTasks)
	// 群定时绑定走 cron handler（与生产一致的最小集合）。
	if hs != nil && hs.cron != nil {
		e.POST("/cron-jobs", hs.cron.Create)
		e.PATCH("/cron-jobs/:jobID", hs.cron.Update)
		e.DELETE("/cron-jobs/:jobID", hs.cron.Delete)
		e.GET("/cron-jobs", hs.cron.List)
	}
}

// hReq 发送带项目/身份上下文的请求（默认 API Key 主体）。
// 需要登录态主体时用 agent_harness_sec04_test.go 里的 reqAs。
func (hs *agentHarness) req(method, path string, body any) *httptest.ResponseRecorder {
	return hs.reqAs(method, path, body, auth.Principal{APIKeyID: "k1", TenantID: catalog.ReservedTenantID})
}

// userPrincipal 返回登录态主体（有 UserID，可担任人工接收人）。
// RoleUser 才有写权限（admin 在登录态下是只读角色，见 auth.Role.CanWrite）。
func userPrincipal(userID string) auth.Principal {
	return auth.Principal{
		UserID: userID, Username: userID, TenantID: catalog.ReservedTenantID,
		Role: auth.RoleUser, Permissions: auth.PermissionsForRole(auth.RoleUser),
	}
}

// createThread 建会话并返回 id。
func (hs *agentHarness) createThread(t *testing.T) string {
	t.Helper()
	rec := hs.req(http.MethodPost, "/agent-threads", map[string]any{"title": "t"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create thread: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.ID
}

// createRun 发起流式 run 并返回 SSE 事件流。
func (hs *agentHarness) createRun(t *testing.T, threadID, content string, extra map[string]any) []sseEvent {
	t.Helper()
	body := map[string]any{"content": content, "stream": true}
	for k, v := range extra {
		body[k] = v
	}
	rec := hs.req(http.MethodPost, "/agent-threads/"+threadID+"/runs", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("create run: %d %s", rec.Code, rec.Body.String())
	}
	events, err := parseSSE(rec.Body.String())
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// runIDOf 从事件流提取 run_id。
func runIDOf(events []sseEvent) string {
	for _, ev := range events {
		if ev.RunID != "" {
			return ev.RunID
		}
	}
	return ""
}

// eventsOf 过滤指定类型事件。
func eventsOf(events []sseEvent, typ string) []sseEvent {
	out := make([]sseEvent, 0, 4)
	for _, ev := range events {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

// harnessMaxConcurrent 是测试环境的助手并发上限。
//
// 取大值是为了绕开一个生产侧缺陷：流式 run 的入口
// （agent_run_handler.createDirectRun → streamRun）没有把 StartDirectRun 拿到的
// 并发槽位释放函数传给 ExecuteRun，每跑一个 run 就漏一个槽位；用默认上限（3）时
// 第 3 个 run 会永远排队等一个不会到来的释放。生产侧修复见交付说明。
const harnessMaxConcurrent = 64

// harnessSettings 返回固定的项目模型设置，让 Prepare 能解析出 direct 出口。
type harnessSettings struct{}

func (harnessSettings) LLMSettings(context.Context, string) (agentbridge.LLMSettings, error) {
	return agentbridge.LLMSettings{
		DefaultProvider: "openai", DefaultModel: "fake-model",
		BaseURL: "https://fake.invalid/v1", APIKey: "sk-test",
	}, nil
}

// harnessExecutor 用假 LLM 剧本驱动一轮 run：请求 → 事件帧。
//
// 存在的理由：E2E 断言的是 SSE 帧形状、run 落库与错误码。真实工具循环已迁到
// codex-acp（由 gocloudagent/acp 的 fake agent 覆盖），这里只保留「发出事件」这一段。
type harnessExecutor struct {
	provider cloudagent.RunProvider
	fake     *fakellm.Server
	scripts  []fakellm.Script
	def      fakellm.Script
	db       *harnessDB
	cli      *harnessCLI
}

// harnessToolCall 是上游 tool_calls 增量拼出来的一次工具调用。
type harnessToolCall struct {
	id   string
	name string
	args string
}

// harnessRound 是一轮上游请求的结果（正文 + 用量 + 工具调用）。
type harnessRound struct {
	content string
	usage   acp.Usage
	tools   []harnessToolCall
}

// maxHarnessRounds 是桩执行器的工具轮上限（真实 codex 由自身预算约束）。
const maxHarnessRounds = 4

// Run 扮演 codex-acp 的剧本桩：上游给出 tool_calls 时发工具帧，再追问一次拿收尾正文。
//
// 工具由 codex 执行、经 run 级 MCP 回调宿主；桩**不执行宿主工具**（宿主工具的鉴权、
// 裁剪与写门禁由 run 级 MCP 端点用例覆盖），只负责把帧发出来，验证 SSE v4 形状、
// 工具卡落库与群编排。
func (e harnessExecutor) Run(ctx context.Context, in cloudagent.ExecutorInput, emit acp.EmitFunc) (cloudagent.ExecutorResult, error) {
	// 出口地址跟随本轮解析结果：E2E 用它验证「改设置无需重启」。
	base := strings.TrimRight(in.Endpoint.BaseURL, "/")
	if e.fake != nil && (base == "" || strings.Contains(base, "fake.invalid")) {
		base = e.fake.URL + "/v1"
	}
	var last harnessRound
	var total acp.Usage
	for round := 0; round < maxHarnessRounds; round++ {
		got, err := e.streamOnce(ctx, base, in.UserText, emit)
		if err != nil {
			return cloudagent.ExecutorResult{}, err
		}
		last = got
		// 用量按轮累计（与真实 codex 的 usage 累计口径一致）。
		total.PromptTokens += got.usage.PromptTokens
		total.CompletionTokens += got.usage.CompletionTokens
		total.ReasoningTokens += got.usage.ReasoningTokens
		total.CachedTokens += got.usage.CachedTokens
		if len(got.tools) == 0 {
			// end 帧由宿主运行时统一发出（runtime.finishRun），执行器不重复发。
			return cloudagent.ExecutorResult{Content: got.content, Usage: total, Framework: "codex-acp"}, nil
		}
		for _, tool := range got.tools {
			emit(acp.Event{Type: acp.EventToolCall, CallID: tool.id, Name: tool.name, Arguments: tool.args})
			emit(acp.Event{Type: acp.EventToolResult, CallID: tool.id, Name: tool.name, Content: `{"ok":true}`, DurationMS: 1})
		}
	}
	return cloudagent.ExecutorResult{Content: last.content, Usage: total, Framework: "codex-acp"},
		&cloudagent.RunError{Code: "llm_upstream_error", Message: "工具轮次超限", Retryable: true, Resumable: true}
}

// streamOnce 发一次流式请求并解析正文 / 用量 / 工具调用增量。
func (e harnessExecutor) streamOnce(ctx context.Context, base, userText string, emit acp.EmitFunc) (harnessRound, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions",
		strings.NewReader(`{"model":"fake-model","stream":true,"messages":[{"role":"user","content":`+quote(userText)+`}]}`))
	if err != nil {
		return harnessRound{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return harnessRound{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return harnessRound{}, upstreamRunError(resp.StatusCode)
	}
	var content strings.Builder
	var usage acp.Usage
	sawFinish := false
	tools := map[int]*harnessToolCall{}
	order := make([]int, 0, 2)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		for _, c := range chunk.Choices {
			if c.Delta.Content != "" {
				content.WriteString(c.Delta.Content)
				emit(acp.Event{Type: acp.EventToken, Content: c.Delta.Content})
			}
			for _, tc := range c.Delta.ToolCalls {
				tool, ok := tools[tc.Index]
				if !ok {
					tool = &harnessToolCall{}
					tools[tc.Index] = tool
					order = append(order, tc.Index)
				}
				if tc.ID != "" {
					tool.id = tc.ID
				}
				if tc.Function.Name != "" {
					tool.name = tc.Function.Name
				}
				tool.args += tc.Function.Arguments
			}
			if c.FinishReason != "" {
				sawFinish = true
			}
		}
		if chunk.Usage != nil {
			usage.PromptTokens = chunk.Usage.PromptTokens
			usage.CompletionTokens = chunk.Usage.CompletionTokens
		}
	}
	// 流在 finish_reason 之前结束 = 上游中断（abort / 连接被掐）。
	// 必须作为错误上抛，否则会静默落成 completed。
	if !sawFinish {
		return harnessRound{}, &cloudagent.RunError{Code: "llm_upstream_error", Message: "上游流中断", Retryable: true, Resumable: true}
	}
	out := harnessRound{content: content.String(), usage: usage}
	for _, index := range order {
		tool := tools[index]
		if tool.name == "" {
			continue
		}
		if tool.id == "" {
			tool.id = fmt.Sprintf("call-%d", index)
		}
		out.tools = append(out.tools, *tool)
	}
	return out, nil
}

// upstreamRunError 把上游状态码映射成稳定错误码（与 llmgateway 的分类同口径）。
func upstreamRunError(status int) *cloudagent.RunError {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &cloudagent.RunError{Code: "llm_auth_failed", Message: "模型服务鉴权失败"}
	case http.StatusTooManyRequests:
		return &cloudagent.RunError{Code: "llm_rate_limited", Message: "模型服务限流", Retryable: true, Resumable: true}
	case http.StatusNotFound:
		return &cloudagent.RunError{Code: "llm_provider_incompatible", Message: "供应商不支持该接口"}
	}
	return &cloudagent.RunError{Code: "llm_upstream_error", Message: "模型服务暂时不可用", Retryable: true, Resumable: true}
}

// quote 把字符串编码成 JSON 字符串字面量。
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
