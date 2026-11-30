// 文件说明：tags_test.go — 预置群默认值、项目成员解析与执行候选测试
//
// 用法
//
//	go test ./internal/agentrun -run 'TestBuiltinAgentTag|TestResolveAgentTag|TestWorkspaceCandidates'
//
// 调用架构
//
//	[上游] go test
//	         │ 同包测试
//	         ▼
//	[本文件] internal/agentrun/tags_test.go
//	         │ 调用
//	         ▼
//	[下游] internal/agentrun、internal/systemdb
//
// 主要符号
//
//	TestBuiltinAgentTagDefaults(t *testing.T)

package agentrun

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

func TestBuiltinAgentTagDefaults(t *testing.T) {
	defaults := BuiltinAgentTagDefaults()
	tests := []struct {
		name         string
		tagID        string
		wantAgents   []string
		wantPrompts  []string
		wantRouting  []string
		denyHumans   bool
		wantFallback string
	}{
		{
			name: "alerts", tagID: systemdb.AgentTagAlerts,
			wantAgents:   []string{"logs", "general"},
			wantPrompts:  []string{"alerts-p1", "alerts-p2", "alerts-p3"},
			wantRouting:  []string{"优先交给日志助手", "只有跨模块影响分析或处置汇总时才交给通用助手", "不要同时分派两个助手"},
			wantFallback: "general",
		},
		{
			name: "stats", tagID: systemdb.AgentTagStats,
			wantAgents:   []string{"database", "kv", "s3", "general"},
			wantPrompts:  []string{"stats-p1", "stats-p2", "stats-p3"},
			wantRouting:  []string{"KV 统计交给 KV 助手", "对象存储统计交给 S3 助手", "跨数据源汇总才交给通用助手"},
			wantFallback: "general",
		},
		{
			name: "scheduled", tagID: systemdb.AgentTagScheduled,
			wantAgents:   []string{"cron", "general"},
			wantPrompts:  []string{"sched-p1", "sched-p2", "sched-p3"},
			wantRouting:  []string{"优先交给定时任务助手", "跨模块摘要才交给通用助手", "不要生成人工任务"},
			denyHumans:   true,
			wantFallback: "general",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaults[tt.tagID]
			if !reflect.DeepEqual(cfg.AgentIDs, tt.wantAgents) {
				t.Fatalf("agents = %v, want %v", cfg.AgentIDs, tt.wantAgents)
			}
			promptIDs := make([]string, 0, len(cfg.Prompts))
			for _, prompt := range cfg.Prompts {
				promptIDs = append(promptIDs, prompt.ID)
				if strings.TrimSpace(prompt.Title) == "" || strings.TrimSpace(prompt.Content) == "" {
					t.Fatalf("empty prompt: %+v", prompt)
				}
			}
			if !reflect.DeepEqual(promptIDs, tt.wantPrompts) {
				t.Fatalf("prompts = %v, want %v", promptIDs, tt.wantPrompts)
			}
			for _, part := range tt.wantRouting {
				if !strings.Contains(cfg.RoutingPrompt, part) {
					t.Errorf("routing prompt %q missing %q", cfg.RoutingPrompt, part)
				}
			}
			if cfg.FallbackAgentID != tt.wantFallback {
				t.Errorf("fallback = %q, want %q", cfg.FallbackAgentID, tt.wantFallback)
			}
			if got := cfg.HumanPolicy == systemdb.HumanPolicyDisabled; got != tt.denyHumans {
				t.Errorf("human disabled = %v, want %v", got, tt.denyHumans)
			}
		})
	}

	scheduled := defaults[systemdb.AgentTagScheduled].Prompts
	if !strings.Contains(scheduled[0].Title, "创建") || !strings.Contains(scheduled[1].Title, "当前定时任务") || !strings.Contains(scheduled[2].Title, "运行记录") {
		t.Fatalf("scheduled prompts must cover create/list/runs: %+v", scheduled)
	}

	agents := []systemdb.CloudAgent{
		{ID: "agent-general", BuiltinKey: "general"},
		{ID: "agent-database", BuiltinKey: "database"},
	}
	general := GeneralAgentTag("project", agents)
	if !reflect.DeepEqual(general.Config.AgentIDs, []string{"agent-general", "agent-database"}) {
		t.Fatalf("general agents = %v", general.Config.AgentIDs)
	}
	if general.Config.FallbackAgentID != "agent-general" {
		t.Fatalf("general fallback = %q", general.Config.FallbackAgentID)
	}
}

func TestResolveAgentTagDefaultsAndCandidates(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	const projectID = "tag-defaults"
	seedTagTestAgents(t, store, projectID, true, true)
	svc := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	agents := tagTestAgentsByKey(t, store, projectID)
	tests := []struct {
		tagID    string
		wantKeys []string
	}{
		{tagID: systemdb.AgentTagAlerts, wantKeys: []string{"logs", "general"}},
		{tagID: systemdb.AgentTagStats, wantKeys: []string{"database", "kv", "s3", "general"}},
		{tagID: systemdb.AgentTagScheduled, wantKeys: []string{"cron", "general"}},
	}
	for _, tt := range tests {
		t.Run(tt.tagID, func(t *testing.T) {
			tag, err := svc.ResolveAgentTag(ctx, projectID, tt.tagID)
			if err != nil {
				t.Fatal(err)
			}
			want := tagTestIDs(agents, tt.wantKeys)
			if !reflect.DeepEqual(tag.Config.AgentIDs, want) {
				t.Fatalf("agents = %v, want %v", tag.Config.AgentIDs, want)
			}
			if tag.Config.FallbackAgentID != agents["general"].ID {
				t.Fatalf("fallback = %q, want %q", tag.Config.FallbackAgentID, agents["general"].ID)
			}
			candidates, err := svc.workspaceCandidates(ctx, projectID, tt.tagID)
			if err != nil {
				t.Fatal(err)
			}
			if got := cloudAgentIDs(candidates); !reflect.DeepEqual(got, want) {
				t.Fatalf("candidates = %v, want %v", got, want)
			}
			for _, id := range tag.Config.AgentIDs {
				if _, ok := agents[id]; ok {
					t.Fatalf("unresolved builtin key %q in %v", id, tag.Config.AgentIDs)
				}
			}
		})
	}

	all, err := store.ListCloudAgents(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	general, err := svc.ResolveAgentTag(ctx, projectID, systemdb.AgentTagGeneral)
	if err != nil {
		t.Fatal(err)
	}
	if want := cloudAgentIDs(all); !reflect.DeepEqual(general.Config.AgentIDs, want) {
		t.Fatalf("general agents = %v, want %v", general.Config.AgentIDs, want)
	}
	if general.Config.FallbackAgentID != agents["general"].ID {
		t.Fatalf("general fallback = %q", general.Config.FallbackAgentID)
	}
	rows, err := store.ListAgentTagRows(ctx, projectID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("default resolution wrote rows: rows=%d err=%v", len(rows), err)
	}
}

func TestResolveAgentTagProjectIsolation(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	for _, projectID := range []string{"tag-project-a", "tag-project-b"} {
		seedTagTestAgents(t, store, projectID, true, true)
	}
	svc := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	first, err := svc.ResolveAgentTag(ctx, "tag-project-a", systemdb.AgentTagAlerts)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.ResolveAgentTag(ctx, "tag-project-b", systemdb.AgentTagAlerts)
	if err != nil {
		t.Fatal(err)
	}
	firstAgents := tagTestAgentsByKey(t, store, "tag-project-a")
	secondAgents := tagTestAgentsByKey(t, store, "tag-project-b")
	if want := tagTestIDs(firstAgents, []string{"logs", "general"}); !reflect.DeepEqual(first.Config.AgentIDs, want) {
		t.Fatalf("first agents = %v, want %v", first.Config.AgentIDs, want)
	}
	if want := tagTestIDs(secondAgents, []string{"logs", "general"}); !reflect.DeepEqual(second.Config.AgentIDs, want) {
		t.Fatalf("second agents = %v, want %v", second.Config.AgentIDs, want)
	}
	for _, id := range first.Config.AgentIDs {
		for _, other := range second.Config.AgentIDs {
			if id == other {
				t.Fatalf("agent %q leaked across projects", id)
			}
		}
	}
}

func TestResolveAgentTagFiltersUnavailableAgents(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	const projectID = "tag-unavailable"
	seedTagTestAgents(t, store, projectID, true, true)
	agents := tagTestAgentsByKey(t, store, projectID)
	limited := NewServiceWithStore(Config{}, store, nil, nil)
	stats, err := limited.ResolveAgentTag(ctx, projectID, systemdb.AgentTagStats)
	if err != nil {
		t.Fatal(err)
	}
	if want := tagTestIDs(agents, []string{"database", "s3", "general"}); !reflect.DeepEqual(stats.Config.AgentIDs, want) {
		t.Fatalf("stats without CLI = %v, want %v", stats.Config.AgentIDs, want)
	}
	scheduled, err := limited.ResolveAgentTag(ctx, projectID, systemdb.AgentTagScheduled)
	if err != nil {
		t.Fatal(err)
	}
	if want := tagTestIDs(agents, []string{"general"}); !reflect.DeepEqual(scheduled.Config.AgentIDs, want) {
		t.Fatalf("scheduled without CLI = %v, want %v", scheduled.Config.AgentIDs, want)
	}
	all, err := store.ListCloudAgents(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	wantGeneral := make([]string, 0, len(all))
	for _, agent := range all {
		if workspaceAgentAvailable(limited.cfg, agent) {
			wantGeneral = append(wantGeneral, agent.ID)
		}
	}
	general, err := limited.ResolveAgentTag(ctx, projectID, systemdb.AgentTagGeneral)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(general.Config.AgentIDs, wantGeneral) {
		t.Fatalf("general with limited capabilities = %v, want %v", general.Config.AgentIDs, wantGeneral)
	}

	if err := store.ArchiveCloudAgent(ctx, projectID, agents["logs"].ID); err != nil {
		t.Fatal(err)
	}
	full := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	alerts, err := full.ResolveAgentTag(ctx, projectID, systemdb.AgentTagAlerts)
	if err != nil {
		t.Fatal(err)
	}
	if want := tagTestIDs(agents, []string{"general"}); !reflect.DeepEqual(alerts.Config.AgentIDs, want) {
		t.Fatalf("alerts without logs = %v, want %v", alerts.Config.AgentIDs, want)
	}
	candidates, err := full.workspaceCandidates(ctx, projectID, systemdb.AgentTagAlerts)
	if err != nil {
		t.Fatal(err)
	}
	if got := cloudAgentIDs(candidates); !reflect.DeepEqual(got, alerts.Config.AgentIDs) {
		t.Fatalf("candidates = %v, tag = %v", got, alerts.Config.AgentIDs)
	}
}

func TestResolveAgentTagKeepsPersistedOverride(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	const projectID = "tag-override"
	seedTagTestAgents(t, store, projectID, true, true)
	agents := tagTestAgentsByKey(t, store, projectID)
	cfg := systemdb.AgentTagConfig{
		AgentIDs:        []string{agents["database"].ID},
		Prompts:         []systemdb.AgentTagPrompt{{ID: "custom", Title: "Custom", Content: "Keep this prompt"}},
		RoutingPrompt:   "keep custom routing",
		FallbackAgentID: agents["database"].ID,
		HumanPolicy:     systemdb.HumanPolicyDisabled,
		SchemaVersion:   2,
	}
	if _, err := store.UpsertBuiltinAgentTag(ctx, projectID, systemdb.AgentTagStats, "统计", cfg, 0); err != nil {
		t.Fatal(err)
	}
	svc := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	for i := 0; i < 2; i++ {
		tag, err := svc.ResolveAgentTag(ctx, projectID, systemdb.AgentTagStats)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(tag.Config, cfg) || tag.Version != 1 || !tag.Persisted {
			t.Fatalf("override changed: tag=%+v, want config=%+v", tag, cfg)
		}
	}
	rows, err := store.ListAgentTagRows(ctx, projectID)
	if err != nil || len(rows) != 1 || rows[0].Version != 1 {
		t.Fatalf("override rows = %+v, err=%v", rows, err)
	}
}

func TestWorkspaceCandidatesFallbackWithoutRouter(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	const projectID = "tag-fallback"
	seedTagTestAgents(t, store, projectID, true, true)
	agents := tagTestAgentsByKey(t, store, projectID)
	svc := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	thread := newTagTestThread(t, store, projectID, systemdb.AgentTagStats)
	runner := &tagTestRunner{content: "fallback completed with tool evidence"}
	engine, err := group.NewEngine(nil, runner,
		&collabGroupStore{store: store, projectID: projectID, claimTurn: svc.claimTurn},
		&collabGroupMembers{svc: svc, projectID: projectID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.RunHeadless(ctx, group.TurnInput{
		ThreadID: thread.ID, GroupID: systemdb.AgentTagStats,
		Initiator: "user:test", UserText: "统计对象文件",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != group.TurnCompleted || result.Content != runner.content {
		t.Fatalf("result = %+v", result)
	}
	if got := runner.agents(); !reflect.DeepEqual(got, []string{agents["general"].ID}) {
		t.Fatalf("fallback agents = %v, want %q", got, agents["general"].ID)
	}
	tasks, err := store.ListAgentTasks(ctx, projectID, result.TurnID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].TargetID != agents["general"].ID || tasks[0].Status != group.TaskCompleted {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestWorkspaceCandidatesRoutingFailedWithoutFallback(t *testing.T) {
	ctx := context.Background()
	store := openAgentStore(t)
	const projectID = "tag-no-candidates"
	svc := NewServiceWithStore(Config{SkillsCLI: true, Sandbox: true}, store, nil, nil)
	thread := newTagTestThread(t, store, projectID, systemdb.AgentTagStats)
	runner := &tagTestRunner{content: "must not run"}
	engine, err := group.NewEngine(nil, runner,
		&collabGroupStore{store: store, projectID: projectID, claimTurn: svc.claimTurn},
		&collabGroupMembers{svc: svc, projectID: projectID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.RunHeadless(ctx, group.TurnInput{
		ThreadID: thread.ID, GroupID: systemdb.AgentTagStats,
		Initiator: "user:test", UserText: "统计对象文件",
	})
	if !errors.Is(err, group.ErrRoutingFailed) {
		t.Fatalf("error = %v, want routing_failed", err)
	}
	if got := runner.agents(); len(got) != 0 {
		t.Fatalf("runner called for %v", got)
	}
	turns, err := store.ListAgentTurns(ctx, projectID, thread.ID, 1)
	if err != nil || len(turns) != 1 {
		t.Fatalf("turns = %+v, err=%v", turns, err)
	}
	if turns[0].Status != group.TurnFailed || !strings.Contains(turns[0].ErrorCode, "routing_failed") {
		t.Fatalf("turn = %+v", turns[0])
	}
	messages, err := store.ListAgentMessages(ctx, projectID, thread.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.Role == "assistant" {
			t.Fatalf("unexpected assistant success message: %+v", message)
		}
	}
}

type tagTestRunner struct {
	mu       sync.Mutex
	agentIDs []string
	content  string
}

func (r *tagTestRunner) RunTask(_ context.Context, in group.TaskInput, _ func(group.Event)) (group.TaskResult, error) {
	r.mu.Lock()
	r.agentIDs = append(r.agentIDs, in.AgentID)
	r.mu.Unlock()
	return group.TaskResult{Content: r.content}, nil
}

func (r *tagTestRunner) agents() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.agentIDs...)
}

func newTagTestThread(t *testing.T, store *systemdb.Store, projectID, tagID string) systemdb.AgentThread {
	t.Helper()
	ctx := context.Background()
	thread, err := store.CreateAgentThreadWithWorkspace(ctx, systemdb.AgentThread{
		ProjectID: projectID, Title: "tag test", CreatedBy: "user:test",
	}, systemdb.AgentThreadWorkspace{
		TagID: tagID, DispatchMode: systemdb.DispatchCollaborative, Source: systemdb.ThreadSourceWorkspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAgentThreadCollab(ctx, systemdb.AgentThreadCollab{
		ProjectID: projectID, ThreadID: thread.ID, TagID: tagID, ThreadKind: systemdb.ThreadKindStatistics,
	}); err != nil {
		t.Fatal(err)
	}
	return thread
}

func seedTagTestAgents(t *testing.T, store *systemdb.Store, projectID string, sandbox, skillsCLI bool) {
	t.Helper()
	if err := store.SeedDefaultCloudAgentsWithCapabilities(context.Background(), projectID, sandbox, skillsCLI); err != nil {
		t.Fatal(err)
	}
}

func tagTestAgentsByKey(t *testing.T, store *systemdb.Store, projectID string) map[string]systemdb.CloudAgent {
	t.Helper()
	agents, err := store.ListCloudAgents(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]systemdb.CloudAgent, len(agents))
	for _, agent := range agents {
		out[agent.BuiltinKey] = agent
	}
	return out
}

func tagTestIDs(agents map[string]systemdb.CloudAgent, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, agents[key].ID)
	}
	return out
}

func cloudAgentIDs(agents []systemdb.CloudAgent) []string {
	out := make([]string, 0, len(agents))
	for _, agent := range agents {
		out = append(out, agent.ID)
	}
	return out
}
