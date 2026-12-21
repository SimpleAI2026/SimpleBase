// 文件说明：run_test.go — internal/agentrun 的单元测试（TestAgentRunMetricsAuditOmitsConversation 等）
//
// 用法
//
//	go test ./internal/agentrun -run 'TestAgentRunMetricsAuditOmitsConversation'
//	同包调用：openAgentStore() → plan_tools_test.go, shutdown_test.go
//
// 调用架构
//
//	[上游] internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/run_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] confirm.go, cron.go, errors.go, group_engine.go, group_runner.go 等 17 个
//	[关键引用] openAgentStore ← plan_tools_test.go, shutdown_test.go
//
// 主要符号
//
//	var memoryDBSeq
//	openMemoryDB(t *testing.T) *sql.DB
//	openAgentStore(t *testing.T) *systemdb.Store
//	type fakeAudit struct{…}
//	(f *fakeAudit) Record(_ context.Context, e audit.Event) error
//	TestAgentRunMetricsAuditOmitsConversation(t *testing.T)

package agentrun

// run_test.go：固定助手会话 run 用例的测试夹具与收尾审计用例（自 internal/api/agent_optimization_test.go 随实现迁入）。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/audit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"

	_ "github.com/uglyer/go-sqlite3"
)

var memoryDBSeq atomic.Uint64

// openMemoryDB 打开本测试独占的 sqlite 临时库（多连接可见同一份数据：流式 run
// 占着第一条连接时，轮询另开连接也能看到刚写入的行）。
// 用 t.TempDir() 下的 WAL 文件库而不是 `mode=memory&cache=shared`：共享缓存下
// 表冲突返回 SQLITE_LOCKED，busy_timeout 不生效，后台 turn 写入与轮询读重叠时偶发
// `database table is locked`。WAL + busy_timeout 让读写并发、写写排队等待。
func openMemoryDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s/agentrun%d.db?_journal_mode=WAL&_busy_timeout=5000&_txlock=immediate", t.TempDir(), memoryDBSeq.Add(1))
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

// openAgentStore 打开带系统 schema 的内存系统库。
func openAgentStore(t *testing.T) *systemdb.Store {
	t.Helper()
	db := openMemoryDB(t)
	if err := systemdb.EnsureSystemSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return systemdb.NewStoreForTest(db)
}

// fakeAudit 记录最后一条审计事件。
type fakeAudit struct {
	last audit.Event
}

func (f *fakeAudit) Record(_ context.Context, e audit.Event) error {
	f.last = e
	return nil
}

// 收尾审计只记元数据：不落 LLM 正文；run 行回填用量。
func TestAgentRunMetricsAuditOmitsConversation(t *testing.T) {
	store := openAgentStore(t)
	thread, err := store.CreateAgentThread(context.Background(), systemdb.AgentThread{ProjectID: "testprj1", Title: "title"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateAgentRun(context.Background(), systemdb.AgentRun{ID: "audit-test-run", ThreadID: thread.ID, ProjectID: "testprj1", AgentID: "agent", InitiatorID: "user:u1"})
	if err != nil {
		t.Fatal(err)
	}
	aud := &fakeAudit{}
	s := NewService(Config{}, Ports{Runs: store, Audit: aud}, nil, nil)
	res := cloudagent.RunResult{Content: "private conversation", ToolCallsJSON: "[]", DurationMS: 500, PromptTokens: 12, CompletionTokens: 3, ToolCalls: 1}
	if err := s.finishRun(context.Background(), run, systemdb.CloudAgent{ID: "agent"}, res, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(aud.last.Detail, res.Content) || aud.last.Kind != "agent.run" ||
		aud.last.PrincipalID != "user:u1" || !strings.Contains(aud.last.Detail, "prompt_tokens=12") {
		t.Fatalf("audit=%+v", aud.last)
	}
	row, err := store.GetAgentRun(context.Background(), "testprj1", run.ID)
	if err != nil || row.DurationMS != 500 || row.CompletionTokens != 3 || row.ToolCalls != 1 || row.Status != systemdb.AgentRunCompleted {
		t.Fatalf("run=%+v err=%v", row, err)
	}
}

// runGuardrailsCapture 把一次 run 的 RunContext 护栏阈值留下来，验证助手配置确实进入运行时。
type runGuardrailsCapture struct {
	got    cloudagent.GuardrailLimits
	locale string
}

func (p *runGuardrailsCapture) Prepare(_ context.Context, req cloudagent.RunRequest, _ func(cloudagent.Event)) (cloudagent.RunPreparation, error) {
	rc, ok := req.Context.(agentbridge.RunContext)
	if !ok {
		return cloudagent.RunPreparation{}, errors.New("missing agentbridge run context")
	}
	p.got = rc.Guardrails
	p.locale = rc.Locale
	return cloudagent.RunPreparation{
		Model: "test-model", Instruction: "test",
		Endpoint: cloudagent.ModelEndpoint{
			Mode: "direct", BaseURL: "https://api.example.com/v1", Model: "test-model", EnvKey: "OPENAI_API_KEY",
		},
	}, nil
}

func TestRunContextInjectsAgentGuardrails(t *testing.T) {
	store := openAgentStore(t)
	agentID := seedProject(t, store)
	for _, tc := range []struct {
		name                string
		warn, pause         int
		wantWarn, wantPause int
	}{
		{"configured thresholds", 2, 3, 2, 3},
		{"zero keeps defaults", 0, 0, 0, 0},
		{"negative clamps to zero", -2, -5, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			agent, err := store.GetCloudAgent(ctx, "testprj1", agentID)
			if err != nil {
				t.Fatal(err)
			}
			agent.Guardrails = systemdb.AgentGuardrails{RepeatWarn: tc.warn, RepeatPause: tc.pause}
			if _, err := store.UpdateCloudAgent(ctx, agent); err != nil {
				t.Fatal(err)
			}
			thread, err := store.CreateAgentThread(ctx, systemdb.AgentThread{
				ProjectID: "testprj1", Title: "guardrails", AgentID: agentID,
			})
			if err != nil {
				t.Fatal(err)
			}
			provider := &runGuardrailsCapture{}
			rt := &cloudagent.Runtime{
				RunTimeout: time.Minute, Provider: provider,
				Executor: chatExecutor{chat: groupRunnerChat{}},
			}
			s := NewServiceWithStore(Config{LLMConfigured: true}, store, rt, nil)
			d, err := s.StartDirectRun(ctx, DirectRunInput{
				ProjectID: "testprj1", Thread: thread, Principal: auth.Principal{UserID: "u1"}, Content: "work",
			})
			if err != nil {
				t.Fatal(err)
			}
			if out := s.ExecuteRun(nil, d, nil); out.RunErr != nil || out.PersistErr != nil {
				t.Fatalf("run outcome = %+v", out)
			}
			if want := (cloudagent.GuardrailLimits{Warn: tc.wantWarn, Pause: tc.wantPause}); provider.got != want {
				t.Fatalf("run guardrails = %+v, want %+v", provider.got, want)
			}
		})
	}
}

// 失败收尾把分类错误详情写入 run 行（error 列），供历史消息展示具体原因；取消不写详情。
func TestAgentRunFailureStoresErrorDetail(t *testing.T) {
	newRun := func(t *testing.T, store *systemdb.Store, id string) systemdb.AgentRun {
		t.Helper()
		thread, err := store.CreateAgentThread(context.Background(), systemdb.AgentThread{ProjectID: "testprj1", Title: "title"})
		if err != nil {
			t.Fatal(err)
		}
		run, err := store.CreateAgentRun(context.Background(), systemdb.AgentRun{ID: id, ThreadID: thread.ID, ProjectID: "testprj1", AgentID: "agent"})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}

	t.Run("分类详情与错误码分别落库", func(t *testing.T) {
		store := openAgentStore(t)
		s := NewService(Config{}, Ports{Runs: store}, nil, nil)
		run := newRun(t, store, "fail-detail-run")
		runErr := &cloudagent.RunError{Code: "llm_auth_failed", Message: "模型服务鉴权失败"}
		if err := s.finishRun(context.Background(), run, systemdb.CloudAgent{ID: "agent"}, cloudagent.RunResult{}, runErr); err != nil {
			t.Fatal(err)
		}
		row, err := store.GetAgentRun(context.Background(), "testprj1", run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != systemdb.AgentRunFailed || row.ErrorCode != "llm_auth_failed" || row.Error != "模型服务鉴权失败" {
			t.Fatalf("run=%+v", row)
		}
	})

	t.Run("详情按字符截断到上限", func(t *testing.T) {
		store := openAgentStore(t)
		s := NewService(Config{}, Ports{Runs: store}, nil, nil)
		run := newRun(t, store, "fail-truncate-run")
		runErr := &cloudagent.RunError{Code: "internal_error", Message: strings.Repeat("错", 500)}
		if err := s.finishRun(context.Background(), run, systemdb.CloudAgent{ID: "agent"}, cloudagent.RunResult{}, runErr); err != nil {
			t.Fatal(err)
		}
		row, err := store.GetAgentRun(context.Background(), "testprj1", run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := len([]rune(row.Error)); got != runErrorDetailLimit {
			t.Fatalf("error detail runes = %d, want %d", got, runErrorDetailLimit)
		}
	})

	t.Run("取消不写错误详情", func(t *testing.T) {
		store := openAgentStore(t)
		s := NewService(Config{}, Ports{Runs: store}, nil, nil)
		run := newRun(t, store, "cancel-detail-run")
		if err := s.finishRun(context.Background(), run, systemdb.CloudAgent{ID: "agent"}, cloudagent.RunResult{}, context.Canceled); err != nil {
			t.Fatal(err)
		}
		row, err := store.GetAgentRun(context.Background(), "testprj1", run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != systemdb.AgentRunCanceled || row.Error != "" || row.ErrorCode != "" {
			t.Fatalf("run=%+v", row)
		}
	})
}

// seedContinueFixture 造一条 thread + 一个已终态的 run 及其产出消息，供续跑/重试用例使用。
func seedContinueFixture(t *testing.T, store *systemdb.Store, runID, status, errCode string, withToolCard bool) (systemdb.AgentThread, systemdb.CloudAgent) {
	t.Helper()
	ctx := context.Background()
	if err := store.SeedDefaultCloudAgentsWithCapabilities(ctx, "testprj1", false, false); err != nil {
		t.Fatal(err)
	}
	agents, err := store.ListCloudAgents(ctx, "testprj1")
	if err != nil || len(agents) == 0 {
		t.Fatalf("agents=%v err=%v", agents, err)
	}
	agent := agents[0]
	thread, err := store.CreateAgentThread(ctx, systemdb.AgentThread{ProjectID: "testprj1", Title: "t", AgentID: agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAgentRun(ctx, systemdb.AgentRun{
		ID: runID, ThreadID: thread.ID, ProjectID: "testprj1", AgentID: agent.ID, Status: systemdb.AgentRunRunning,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendAgentMessage(ctx, systemdb.AgentMessage{
		ThreadID: thread.ID, ProjectID: "testprj1", Role: "user", Content: "原始问题", AgentID: agent.ID, RunID: runID,
	}); err != nil {
		t.Fatal(err)
	}
	cards := "[]"
	if withToolCard {
		cards = `[{"name":"list_databases","arguments":"{}","content":"ok","is_error":false}]`
	}
	if _, err := store.AppendAgentMessage(ctx, systemdb.AgentMessage{
		ThreadID: thread.ID, ProjectID: "testprj1", Role: "assistant", Content: "已完成第一步",
		AgentID: agent.ID, RunID: runID, ToolCallsJSON: cards,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateAgentRunStatus(ctx, "testprj1", runID, status, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if errCode != "" {
		if err := store.UpdateAgentRunMetrics(ctx, "testprj1", runID, systemdb.AgentRun{ErrorCode: errCode}); err != nil {
			t.Fatal(err)
		}
	}
	return thread, agent
}

// 续跑：目标 run 的产出保留在历史里，用户输入前置「从中断处继续」。
func TestLoadContinueKeepsHistory(t *testing.T) {
	store := openAgentStore(t)
	thread, agent := seedContinueFixture(t, store, "run-continue", systemdb.AgentRunFailed, "llm_timeout", true)
	s := NewService(Config{}, FromStore(store), nil, nil)
	src, err := s.loadContinue(context.Background(), "testprj1", thread.ID, "run-continue")
	if err != nil {
		t.Fatalf("loadContinue: %v", err)
	}
	if src == nil || len(src.Msgs) != 2 {
		t.Fatalf("src=%+v", src)
	}
	inst := continueInstruction(src)
	for _, want := range []string{"从中断处继续", "已完成第一步", "list_databases", "不要重复"} {
		if !strings.Contains(inst, want) {
			t.Fatalf("instruction missing %q:\n%s", want, inst)
		}
	}
	// 续跑历史保留目标 run 的 assistant 消息（重试则剔除）。
	msgs, err := store.ListAgentMessages(context.Background(), "testprj1", thread.ID, 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("msgs=%d err=%v", len(msgs), err)
	}
	hist, err := s.historyForRun(context.Background(), "testprj1", thread.ID, msgs[0], "run-continue", historyModeContinue)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 1 || hist[0].Role != "assistant" {
		t.Fatalf("continue history=%+v", hist)
	}
	retryHist, err := s.historyForRun(context.Background(), "testprj1", thread.ID, msgs[0], "run-continue", historyModeRetry)
	if err != nil || len(retryHist) != 0 {
		t.Fatalf("retry history=%+v err=%v", retryHist, err)
	}
	_ = agent
}

// 续跑校验：一次性错误、非本会话、运行中都不允许续跑。
func TestLoadContinueRejects(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  string
		errCode string
		other   bool
	}{
		{"auth-not-continuable", systemdb.AgentRunFailed, "llm_auth_failed", false},
		{"model-not-allowed", systemdb.AgentRunFailed, "llm_model_not_allowed", false},
		{"still-running", systemdb.AgentRunRunning, "", false},
		{"other-thread", systemdb.AgentRunFailed, "llm_timeout", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openAgentStore(t)
			thread, _ := seedContinueFixture(t, store, "run-x", tc.status, tc.errCode, false)
			s := NewService(Config{}, FromStore(store), nil, nil)
			threadID := thread.ID
			if tc.other {
				threadID = "another-thread"
			}
			if _, err := s.loadContinue(context.Background(), "testprj1", threadID, "run-x"); !errors.Is(err, ErrInvalidContinue) {
				t.Fatalf("err=%v, want ErrInvalidContinue", err)
			}
		})
	}
	if _, err := NewService(Config{}, Ports{}, nil, nil).loadContinue(context.Background(), "p", "t", ""); err != nil {
		t.Fatalf("empty id must be a no-op: %v", err)
	}
}

// 续跑与重试互斥。
func TestStartDirectRunRejectsBothFlags(t *testing.T) {
	store := openAgentStore(t)
	thread, _ := seedContinueFixture(t, store, "run-both", systemdb.AgentRunFailed, "llm_timeout", false)
	s := NewService(Config{}, FromStore(store), nil, nil)
	_, err := s.StartDirectRun(context.Background(), DirectRunInput{
		ProjectID: "testprj1", Thread: thread, RetryOfRunID: "run-both", ContinueOfRunID: "run-both",
	})
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("err=%v", err)
	}
}

// 调用方语言必须原样（已归一）进入 RunContext，供提示词组装；未声明时为空。
func TestRunContextCarriesLocale(t *testing.T) {
	store := openAgentStore(t)
	agentID := seedProject(t, store)
	for _, tc := range []struct{ name, in, want string }{
		{"zh", "zh-CN", "zh-CN"},
		{"en", "en-US", "en-US"},
		{"unknown stays empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			thread, err := store.CreateAgentThread(ctx, systemdb.AgentThread{ProjectID: "testprj1", Title: "locale", AgentID: agentID})
			if err != nil {
				t.Fatal(err)
			}
			provider := &runGuardrailsCapture{}
			rt := &cloudagent.Runtime{RunTimeout: time.Minute, Provider: provider, Executor: chatExecutor{chat: groupRunnerChat{}}}
			s := NewServiceWithStore(Config{LLMConfigured: true}, store, rt, nil)
			d, err := s.StartDirectRun(ctx, DirectRunInput{
				ProjectID: "testprj1", Thread: thread, Principal: auth.Principal{UserID: "u1"}, Content: "work", Locale: tc.in,
			})
			if err != nil {
				t.Fatal(err)
			}
			if out := s.ExecuteRun(nil, d, nil); out.RunErr != nil || out.PersistErr != nil {
				t.Fatalf("run outcome = %+v", out)
			}
			if provider.locale != tc.want {
				t.Fatalf("RunContext.Locale = %q, want %q", provider.locale, tc.want)
			}
		})
	}
}
