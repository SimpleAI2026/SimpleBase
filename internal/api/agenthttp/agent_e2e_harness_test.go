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
	return newAgentHarnessWithConfig(t, agentrun.Config{}, scripts, def)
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
	baseProvider := &agentbridge.RuntimeProvider{DB: hdb, Obj: hobjects, Logs: hlogs}
	var runProvider cloudagent.RunProvider = baseProvider
	if cfg.SkillsCLI {
		skillProvider := &agentbridge.RuntimeProvider{
			DB: hdb, Obj: hobjects, Logs: hlogs, SkillsCLI: true, CLI: hcli,
			APIBaseURL: "http://scenario.invalid", Issuer: agentbridge.NewDelegationIssuer("scenario-test-secret", auth.NewDelegationRegistry()),
			Policy: agentbridge.NewCommandPolicy(), ToolProtocol: "native",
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
		LLM: agentbridge.NewCloudAgentLLM(gw), Provider: runProvider,
		ToolProtocol: "native",
		RunTimeout:   30 * time.Second,
	}

	e := echo.New()
	e.HideBanner = true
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
	return agentrun.NewServiceWithStore(agentrun.Config{}, store, rt, nil)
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
