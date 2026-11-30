// 文件说明：builtin_tag_scenarios_e2e_test.go — 内置群默认分工、工具证据与持久化回复测试
//
// 用法
//
//	CGO_ENABLED=1 go test ./internal/api/agenthttp -run TestBuiltinTagScenarioReplies
//
// 调用架构
//
//	[上游] go test
//	         │ HTTP + fake LLM
//	         ▼
//	[本文件] internal/api/agenthttp/builtin_tag_scenarios_e2e_test.go
//	         │ 调用真实 handler / Runtime / 工具夹具
//	         ▼
//	[下游] internal/agentrun、internal/agentbridge、internal/systemdb
//
// 主要符号
//
//	TestBuiltinTagScenarioReplies(t *testing.T)

package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/testutil/fakellm"
)

type builtinScenarioStep struct {
	agentID     string
	instruction string
	toolName    string
	toolArgs    string
	reply       string
}

type builtinScenarioResult struct {
	turn     systemdb.AgentTurn
	tasks    []systemdb.AgentTask
	messages []messageDTO
}

func newBuiltinTagScenario(t *testing.T, tagID string) (*agentHarness, string, map[string]systemdb.CloudAgent) {
	t.Helper()
	h := newAgentHarnessWithConfig(t, agentrun.Config{SkillsCLI: true}, nil, fakellm.Script{
		NonStreamContent: "ok", Steps: []fakellm.Step{{Content: "ok", FinishReason: "stop"}},
	})
	if err := h.store.SeedDefaultCloudAgentsWithCapabilities(context.Background(), "testprj1", false, true); err != nil {
		t.Fatal(err)
	}
	list, err := h.store.ListCloudAgents(context.Background(), "testprj1")
	if err != nil {
		t.Fatal(err)
	}
	agents := make(map[string]systemdb.CloudAgent, len(list))
	for _, agent := range list {
		agents[agent.BuiltinKey] = agent
	}
	rec := h.req(http.MethodPost, "/agent-threads", map[string]any{
		"title": "内置群场景", "tag_id": tagID, "dispatch_mode": "collaborative", "source": "workspace",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create thread: %d %s", rec.Code, rec.Body.String())
	}
	var thread struct {
		ID         string `json:"id"`
		ThreadKind string `json:"thread_kind"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &thread); err != nil {
		t.Fatal(err)
	}
	return h, thread.ID, agents
}

func setBuiltinScenarioScripts(t *testing.T, h *agentHarness, prompt string, steps []builtinScenarioStep) {
	t.Helper()
	dispatches := make([]map[string]any, 0, len(steps))
	for i, step := range steps {
		dispatches = append(dispatches, map[string]any{
			"ref": "d" + string(rune('1'+i)), "target_kind": "agent", "target_id": step.agentID, "message": step.instruction,
		})
	}
	arguments, err := json.Marshal(map[string]any{
		"action": "create", "goal": prompt, "complexity": "simple", "dispatches": dispatches,
	})
	if err != nil {
		t.Fatal(err)
	}
	scripts := []fakellm.Script{{
		Seq: 1,
		NonStreamToolCalls: []fakellm.ToolCall{{
			ID: "plan-1", Name: "plan", Arguments: string(arguments),
		}},
	}}
	seq := 2
	for _, step := range steps {
		if step.toolName != "" {
			args := step.toolArgs
			if args == "" {
				args = "{}"
			}
			scripts = append(scripts, fakellm.Script{Seq: seq, Steps: []fakellm.Step{
				{ToolID: "call-1", ToolName: step.toolName, ToolArgs: args},
				{FinishReason: "tool_calls"},
			}})
			seq++
		}
		scripts = append(scripts, fakellm.Script{Seq: seq, Steps: []fakellm.Step{
			{Content: step.reply}, {FinishReason: "stop"},
		}})
		seq++
	}
	h.fake.Reset(scripts, fakellm.Script{
		NonStreamContent: "ok", Steps: []fakellm.Step{{Content: "ok", FinishReason: "stop"}},
	})
}

func runBuiltinTagScenario(t *testing.T, h *agentHarness, threadID, prompt string, steps []builtinScenarioStep) builtinScenarioResult {
	t.Helper()
	return runBuiltinTagScenarioWithMentions(t, h, threadID, prompt, steps, nil)
}

func runBuiltinTagScenarioWithMentions(t *testing.T, h *agentHarness, threadID, prompt string, steps []builtinScenarioStep, mentions []map[string]any) builtinScenarioResult {
	t.Helper()
	setBuiltinScenarioScripts(t, h, prompt, steps)
	h.createTurn(t, threadID, prompt, mentions, "scenario-user")
	pending, err := lastTurn(t, h, threadID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status == group.TurnAwaitingPlanConfirm {
		rec := h.reqAs(http.MethodPost, "/agent-turns/"+pending.ID+"/plan-confirmations", map[string]any{"approve": true}, userPrincipal("scenario-user"))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("approve plan: %d %s", rec.Code, rec.Body.String())
		}
	}
	turn := waitCollabTurnStatus(t, h, threadID, group.TurnCompleted)
	tasks, err := h.store.ListAgentTasks(context.Background(), "testprj1", turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != len(steps) {
		t.Fatalf("tasks = %+v, want %d", tasks, len(steps))
	}
	for i, step := range steps {
		if tasks[i].TargetID != step.agentID || tasks[i].TargetKind != systemdb.TaskTargetAgent || tasks[i].Status != systemdb.TaskStatusCompleted {
			t.Fatalf("task[%d] = %+v, want agent %q", i, tasks[i], step.agentID)
		}
		if tasks[i].RunID == "" {
			t.Fatalf("task[%d] has no run: %+v", i, tasks[i])
		}
	}
	rec := h.req(http.MethodGet, "/agent-threads/"+threadID+"/messages", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Messages []messageDTO `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for stepIndex, step := range steps {
		found := false
		for _, message := range body.Messages {
			if message.Role != "assistant" || message.AgentID != step.agentID {
				continue
			}
			if !strings.Contains(message.Content, step.reply) || message.RunStatus != systemdb.AgentRunCompleted || message.RunID != tasks[stepIndex].RunID {
				t.Fatalf("assistant message = %+v, want reply %q and run %q", message, step.reply, tasks[stepIndex].RunID)
			}
			if step.toolName != "" && !strings.Contains(string(message.ToolCalls), step.toolName) {
				t.Fatalf("tool cards %s missing %q", message.ToolCalls, step.toolName)
			}
			found = true
		}
		if !found {
			t.Fatalf("assistant reply for %q missing: %+v", step.agentID, body.Messages)
		}
	}
	return builtinScenarioResult{turn: turn, tasks: tasks, messages: body.Messages}
}

func builtinScenarioRequestText(request fakellm.Request) string {
	var b strings.Builder
	for _, message := range request.Messages {
		b.WriteString(message.Content.String())
		b.WriteByte('\n')
	}
	return b.String()
}

func TestBuiltinTagScenarioReplies(t *testing.T) {
	t.Run("Alerts", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagAlerts)
		prompt := "最近 1 小时错误日志按类型汇总"
		steps := []builtinScenarioStep{{
			agentID: agents["logs"].ID, instruction: "统计错误日志级别",
			toolName: "log_level_stats", reply: "最近 1 小时 error=3",
		}}
		runBuiltinTagScenario(t, h, threadID, prompt, steps)
		if h.logs.levelCalls < 1 {
			t.Fatalf("log level calls = %d", h.logs.levelCalls)
		}
		requests := h.fake.Requests()
		if len(requests) == 0 {
			t.Fatal("router request missing")
		}
		routerText := builtinScenarioRequestText(requests[0])
		for _, want := range []string{agents["logs"].ID, agents["general"].ID, "优先交给日志助手"} {
			if !strings.Contains(routerText, want) {
				t.Fatalf("router request missing %q", want)
			}
		}
	})

	t.Run("StatsTables", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		h.db.sqlResult = &agentbridge.SQLResult{
			Columns: []string{"table_name", "row_count"}, Rows: [][]any{{"orders", 30}}, RowCount: 1,
		}
		steps := []builtinScenarioStep{{
			agentID: agents["database"].ID, instruction: "统计 orders 表行数",
			toolName: "readonly_sql", toolArgs: `{"database_id":"d1","sql":"SELECT COUNT(*) AS row_count FROM orders"}`,
			reply: "orders 表共 30 行",
		}}
		runBuiltinTagScenario(t, h, threadID, "统计每张表行数", steps)
		if h.db.sqlCalls != 1 || !strings.Contains(h.db.lastSQL, "FROM orders") {
			t.Fatalf("SQL calls=%d statement=%q", h.db.sqlCalls, h.db.lastSQL)
		}
	})

	t.Run("StatsKV", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		steps := []builtinScenarioStep{{
			agentID: agents["kv"].ID, instruction: "读取 KV 键数量",
			toolName: "simplebase", toolArgs: `{"argv":["kv","list"]}`,
			reply: "KV 共 2 个键：demo、counter",
		}}
		runBuiltinTagScenario(t, h, threadID, "查看 KV 键数量与缓存统计", steps)
		calls := h.cli.callSnapshot()
		if len(calls) != 1 || !slices.Equal(calls[0], []string{"kv", "list"}) {
			t.Fatalf("CLI calls = %v", calls)
		}
	})

	t.Run("StatsObjects", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		steps := []builtinScenarioStep{{
			agentID: agents["s3"].ID, instruction: "统计 web 对象文件",
			toolName: "list_objects", toolArgs: `{"prefix":"web/"}`,
			reply: "html 1 个共 100 字节，json 1 个共 20 字节",
		}}
		result := runBuiltinTagScenario(t, h, threadID, "按扩展名统计对象数量和总大小", steps)
		if h.objects.calls < 1 || h.objects.lastPrefix != "web/" {
			t.Fatalf("object calls=%d prefix=%q", h.objects.calls, h.objects.lastPrefix)
		}
		for _, task := range result.tasks {
			if task.TargetID == agents["kv"].ID {
				t.Fatalf("object statistics routed to KV: %+v", result.tasks)
			}
		}
	})

	t.Run("Scheduled", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagScheduled)
		steps := []builtinScenarioStep{{
			agentID: agents["cron"].ID, instruction: "列出定时任务与最近运行",
			toolName: "simplebase", toolArgs: `{"argv":["cron","list"]}`,
			reply: "nightly 下次执行 2026-11-28T02:00:00Z，最近 run1 completed",
		}}
		result := runBuiltinTagScenario(t, h, threadID, "列出任务、下次执行和最近运行", steps)
		calls := h.cli.callSnapshot()
		if len(calls) != 1 || !slices.Equal(calls[0], []string{"cron", "list"}) {
			t.Fatalf("CLI calls = %v", calls)
		}
		for _, task := range result.tasks {
			if task.TargetKind == systemdb.TaskTargetHuman {
				t.Fatalf("scheduled group created human task: %+v", result.tasks)
			}
		}
	})

	t.Run("CrossDatabaseAndObjects", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		h.db.sqlResult = &agentbridge.SQLResult{
			Columns: []string{"table_name", "row_count"}, Rows: [][]any{{"orders", 30}}, RowCount: 1,
		}
		steps := []builtinScenarioStep{
			{
				agentID: agents["database"].ID, instruction: "统计订单行数",
				toolName: "readonly_sql", toolArgs: `{"database_id":"d1","sql":"SELECT COUNT(*) FROM orders"}`,
				reply: "orders 30 行",
			},
			{
				agentID: agents["s3"].ID, instruction: "统计对象文件",
				toolName: "list_objects", toolArgs: `{"prefix":"web/"}`,
				reply: "对象共 2 个，总大小 120 字节",
			},
			{
				agentID: agents["general"].ID, instruction: "汇总数据库与对象统计",
				reply: "汇总：orders 30 行，对象共 2 个",
			},
		}
		result := runBuiltinTagScenario(t, h, threadID, "汇总订单行数和对象文件数", steps)
		if len(result.tasks) != 3 || result.tasks[0].Status != systemdb.TaskStatusCompleted || result.tasks[1].Status != systemdb.TaskStatusCompleted {
			t.Fatalf("cross-source tasks lost results: %+v", result.tasks)
		}
	})

	t.Run("MentionLogsAndGeneral", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagAlerts)
		steps := []builtinScenarioStep{
			{
				agentID: agents["logs"].ID, instruction: "Logs 定位错误",
				toolName: "log_level_stats", reply: "Logs：error=3",
			},
			{
				agentID: agents["general"].ID, instruction: "通用助手给出处置建议",
				reply: "通用助手：优先排查 boom",
			},
		}
		mentions := []map[string]any{
			{"kind": "agent", "id": agents["logs"].ID},
			{"kind": "agent", "id": agents["general"].ID},
		}
		result := runBuiltinTagScenarioWithMentions(t, h, threadID, "定位错误并给出处置建议", steps, mentions)
		if len(result.tasks) != 2 || result.tasks[0].TargetID != agents["logs"].ID || result.tasks[1].TargetID != agents["general"].ID {
			t.Fatalf("mentioned targets replaced: %+v", result.tasks)
		}
	})

	t.Run("ToolError", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagAlerts)
		h.logs.searchErr = "fixture log backend down"
		steps := []builtinScenarioStep{{
			agentID: agents["logs"].ID, instruction: "查询错误日志并报告失败",
			toolName: "search_logs", toolArgs: `{"level":"error","limit":50}`,
			reply: "日志查询失败：fixture log backend down，无法给出错误数量",
		}}
		result := runBuiltinTagScenario(t, h, threadID, "查询错误日志", steps)
		requests := h.fake.Requests()
		finalRequest := builtinScenarioRequestText(requests[len(requests)-1])
		if !strings.Contains(finalRequest, "fixture log backend down") {
			t.Fatalf("tool error not returned to model: %s", finalRequest)
		}
		for _, message := range result.messages {
			if message.Role == "assistant" && strings.Contains(message.Content, "error 共 3 条") {
				t.Fatalf("tool error fabricated success: %+v", message)
			}
		}
	})

	t.Run("Fallback", func(t *testing.T) {
		h, threadID, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		h.fake.Reset([]fakellm.Script{
			{Seq: 1, NonStreamContent: "no plan"},
			{Seq: 2, NonStreamContent: "still no plan"},
			{Seq: 3, Steps: []fakellm.Step{
				{ToolID: "fallback-call", ToolName: "list_objects", ToolArgs: `{"prefix":"web/"}`},
				{FinishReason: "tool_calls"},
			}},
			{Seq: 4, Steps: []fakellm.Step{{Content: "兜底统计：2 个对象，共 120 字节"}, {FinishReason: "stop"}}},
		}, fakellm.Script{NonStreamContent: "ok", Steps: []fakellm.Step{{Content: "ok", FinishReason: "stop"}}})
		h.createTurn(t, threadID, "统计对象文件", nil, "scenario-user")
		turn := waitCollabTurnStatus(t, h, threadID, systemdb.TurnStatusCompleted)
		if !strings.Contains(turn.RouteJSON, `"source":"rule"`) {
			t.Fatalf("fallback did not use rule decision: %+v", turn)
		}
		tasks, err := h.store.ListAgentTasks(context.Background(), "testprj1", turn.ID)
		if err != nil || len(tasks) != 1 || tasks[0].TargetID != agents["general"].ID || tasks[0].TargetID == "general" {
			t.Fatalf("fallback tasks = %+v, err=%v", tasks, err)
		}
		messages, err := h.store.ListAgentMessages(context.Background(), "testprj1", threadID, 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, message := range messages {
			if message.Role == "assistant" && message.AgentID == agents["general"].ID && strings.Contains(message.Content, "2 个对象") {
				found = true
			}
		}
		if !found || h.objects.lastPrefix != "web/" {
			t.Fatalf("fallback evidence missing: found=%v prefix=%q messages=%+v", found, h.objects.lastPrefix, messages)
		}
	})

	t.Run("NoCandidate", func(t *testing.T) {
		h := newAgentHarness(t, nil, fakellm.Script{NonStreamContent: "ok", Steps: []fakellm.Step{{Content: "ok", FinishReason: "stop"}}})
		rec := h.req(http.MethodPost, "/agent-threads", map[string]any{
			"title": "空候选", "tag_id": systemdb.AgentTagStats, "dispatch_mode": "collaborative",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create thread: %d %s", rec.Code, rec.Body.String())
		}
		var thread struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &thread); err != nil {
			t.Fatal(err)
		}
		rec = h.req(http.MethodPost, "/agent-threads/"+thread.ID+"/turns", map[string]any{
			"content": "统计对象文件", "stream": false,
		})
		if rec.Code == http.StatusOK || rec.Code == http.StatusAccepted {
			t.Fatalf("empty candidates unexpectedly accepted: %d %s", rec.Code, rec.Body.String())
		}
		turn, err := lastTurn(t, h, thread.ID)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Status != systemdb.TurnStatusFailed || !strings.Contains(turn.ErrorCode, "routing_failed") {
			t.Fatalf("turn = %+v", turn)
		}
		messages, err := h.store.ListAgentMessages(context.Background(), "testprj1", thread.ID, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range messages {
			if message.Role == "assistant" {
				t.Fatalf("empty candidates produced assistant reply: %+v", message)
			}
		}
	})

	t.Run("StatsKVWithoutCLI", func(t *testing.T) {
		h := newAgentHarness(t, nil, fakellm.Script{
			NonStreamContent: "ok", Steps: []fakellm.Step{{Content: "ok", FinishReason: "stop"}},
		})
		if err := h.store.SeedDefaultCloudAgents(context.Background(), "testprj1"); err != nil {
			t.Fatal(err)
		}
		agents := make(map[string]systemdb.CloudAgent)
		list, err := h.store.ListCloudAgents(context.Background(), "testprj1")
		if err != nil {
			t.Fatal(err)
		}
		for _, agent := range list {
			agents[agent.BuiltinKey] = agent
		}
		rec := h.req(http.MethodPost, "/agent-threads", map[string]any{
			"title": "无 CLI 统计", "tag_id": systemdb.AgentTagStats, "dispatch_mode": "collaborative",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create thread: %d %s", rec.Code, rec.Body.String())
		}
		var thread struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &thread); err != nil {
			t.Fatal(err)
		}
		steps := []builtinScenarioStep{{
			agentID: agents["general"].ID, instruction: "说明 KV 能力状态",
			reply: "KV CLI 不可用，无法读取键数量",
		}}
		result := runBuiltinTagScenario(t, h, thread.ID, "查看 KV 键数量与缓存统计", steps)
		if len(h.cli.callSnapshot()) != 0 {
			t.Fatalf("CLI unexpectedly called: %v", h.cli.callSnapshot())
		}
		for _, message := range result.messages {
			if message.Role == "assistant" && strings.Contains(message.Content, "共 2 个键") {
				t.Fatalf("fabricated KV result: %+v", message)
			}
		}
	})
}

func TestGroupEventBuiltinTagReplies(t *testing.T) {
	t.Run("AlertsAndIdempotency", func(t *testing.T) {
		h, _, agents := newBuiltinTagScenario(t, systemdb.AgentTagAlerts)
		prompt := "分析固定错误告警"
		steps := []builtinScenarioStep{{
			agentID: agents["logs"].ID, instruction: "查询告警错误日志",
			toolName: "search_logs", toolArgs: `{"level":"error","limit":50}`,
			reply: "告警对应 boom，error 共 3 条",
		}}
		before, err := h.store.ListAgentThreads(context.Background(), "testprj1", "", 50)
		if err != nil {
			t.Fatal(err)
		}
		first := runBuiltinTagGroupEvent(t, h, systemdb.AgentTagAlerts, "alarm-fixed-1", prompt, steps)
		if h.logs.calls != 1 || h.logs.lastLevel != "error" || h.logs.lastLimit != 50 {
			t.Fatalf("log search calls=%d level=%q limit=%d", h.logs.calls, h.logs.lastLevel, h.logs.lastLimit)
		}
		collab, err := h.store.GetAgentThreadCollab(context.Background(), "testprj1", first.ThreadID)
		if err != nil || collab.ThreadKind != systemdb.ThreadKindAlert {
			t.Fatalf("collab = %+v, err=%v", collab, err)
		}
		requestCount := h.fake.RequestCount()
		rec := h.req(http.MethodPost, "/agent-tags/"+systemdb.AgentTagAlerts+"/events", map[string]any{
			"external_id": "alarm-fixed-1", "prompt": prompt,
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("duplicate event: %d %s", rec.Code, rec.Body.String())
		}
		var replay turnDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
			t.Fatal(err)
		}
		if replay.ID != first.ID || replay.ThreadID != first.ThreadID {
			t.Fatalf("duplicate returned a different turn: first=%+v replay=%+v", first, replay)
		}
		after, err := h.store.ListAgentThreads(context.Background(), "testprj1", "", 50)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before)+1 || h.fake.RequestCount() != requestCount {
			t.Fatalf("duplicate created work: threads %d -> %d, requests %d -> %d", len(before), len(after), requestCount, h.fake.RequestCount())
		}
	})

	t.Run("StatsObjects", func(t *testing.T) {
		h, _, agents := newBuiltinTagScenario(t, systemdb.AgentTagStats)
		steps := []builtinScenarioStep{{
			agentID: agents["s3"].ID, instruction: "统计事件对象文件",
			toolName: "list_objects", toolArgs: `{"prefix":"web/"}`,
			reply: "事件统计：2 个对象，共 120 字节",
		}}
		turn := runBuiltinTagGroupEvent(t, h, systemdb.AgentTagStats, "stats-fixed-1", "统计对象文件", steps)
		collab, err := h.store.GetAgentThreadCollab(context.Background(), "testprj1", turn.ThreadID)
		if err != nil || collab.ThreadKind != systemdb.ThreadKindStatistics {
			t.Fatalf("collab = %+v, err=%v", collab, err)
		}
		if h.objects.lastPrefix != "web/" {
			t.Fatalf("object prefix = %q", h.objects.lastPrefix)
		}
	})
}

func TestGroupCronBuiltinScheduledReadOnly(t *testing.T) {
	t.Run("ReadQuery", func(t *testing.T) {
		h, _, agents := newBuiltinTagScenario(t, systemdb.AgentTagScheduled)
		prompt := "生成今日定时任务摘要"
		steps := []builtinScenarioStep{{
			agentID: agents["cron"].ID, instruction: "读取定时任务与运行记录",
			toolName: "simplebase", toolArgs: `{"argv":["cron","list"]}`,
			reply: "今日摘要：nightly 下次执行 2026-11-28T02:00:00Z，run1 completed",
		}}
		result := runBuiltinTagGroupCron(t, h, "builtin-scheduled-read", prompt, steps)
		tasks, err := h.store.ListAgentTasks(context.Background(), "testprj1", result.TurnID)
		if err != nil || len(tasks) != 1 || tasks[0].TargetID != agents["cron"].ID {
			t.Fatalf("tasks = %+v, err=%v", tasks, err)
		}
		for _, task := range tasks {
			if task.TargetKind == systemdb.TaskTargetHuman {
				t.Fatalf("human task created: %+v", task)
			}
		}
		calls := h.cli.callSnapshot()
		if len(calls) != 1 || !slices.Equal(calls[0], []string{"cron", "list"}) {
			t.Fatalf("read-only CLI calls = %v", calls)
		}
		messages, err := h.store.ListAgentMessages(context.Background(), "testprj1", result.ThreadID, 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, message := range messages {
			if message.Role == "assistant" && strings.Contains(message.Content, steps[0].reply) {
				found = true
			}
		}
		if !found {
			t.Fatalf("scheduled reply missing: %+v", messages)
		}
	})

	t.Run("WriteRejected", func(t *testing.T) {
		h, _, agents := newBuiltinTagScenario(t, systemdb.AgentTagScheduled)
		argv := []string{"cron", "create", "--name", "forbidden", "--schedule-kind", "interval", "--interval-seconds", "300", "--func-file", "hello", "--func-export", "Hello"}
		toolArgs, err := json.Marshal(map[string]any{"argv": argv})
		if err != nil {
			t.Fatal(err)
		}
		steps := []builtinScenarioStep{{
			agentID: agents["cron"].ID, instruction: "尝试创建定时任务",
			toolName: "simplebase", toolArgs: string(toolArgs),
			reply: "创建被拒绝：write_not_allowed，未创建任务",
		}}
		result := runBuiltinTagGroupCron(t, h, "builtin-scheduled-write", "创建禁止的定时任务", steps)
		if calls := h.cli.callSnapshot(); len(calls) != 0 {
			t.Fatalf("write command reached CLI: %v", calls)
		}
		requests := h.fake.Requests()
		if len(requests) < 3 {
			t.Fatalf("requests = %d", len(requests))
		}
		finalRequest := builtinScenarioRequestText(requests[len(requests)-1])
		if !strings.Contains(finalRequest, "write_not_allowed") || !strings.Contains(finalRequest, "只读") {
			t.Fatalf("write rejection not returned to model: %s", finalRequest)
		}
		messages, err := h.store.ListAgentMessages(context.Background(), "testprj1", result.ThreadID, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range messages {
			if message.Role == "assistant" && strings.Contains(message.Content, "已创建任务") {
				t.Fatalf("write claimed success: %+v", message)
			}
		}
	})
}

func runBuiltinTagGroupCron(t *testing.T, h *agentHarness, jobID, prompt string, steps []builtinScenarioStep) agentbridge.GroupCronResult {
	t.Helper()
	setBuiltinScenarioScripts(t, h, prompt, steps)
	result, err := h.agentRun.RunGroupCronWithKey(context.Background(), "testprj1", jobID, "fire-"+jobID, agentbridge.GroupCronBinding{
		TagID: systemdb.AgentTagScheduled, ThreadPolicy: systemdb.GroupCronNewThreadPerFire,
		ThreadKind: systemdb.ThreadKindScheduled, Prompt: prompt,
	})
	if err != nil {
		t.Fatalf("group cron: %v", err)
	}
	if result.TurnID == "" || result.ThreadID == "" || result.Response != "turn completed" {
		t.Fatalf("group cron result = %+v", result)
	}
	return result
}

func runBuiltinTagGroupEvent(t *testing.T, h *agentHarness, tagID, externalID, prompt string, steps []builtinScenarioStep) turnDTO {
	t.Helper()
	setBuiltinScenarioScripts(t, h, prompt, steps)
	rec := h.req(http.MethodPost, "/agent-tags/"+tagID+"/events", map[string]any{
		"external_id": externalID, "prompt": prompt,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("group event: %d %s", rec.Code, rec.Body.String())
	}
	var turn turnDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &turn); err != nil {
		t.Fatal(err)
	}
	if turn.Status != systemdb.TurnStatusCompleted {
		t.Fatalf("turn = %+v", turn)
	}
	tasks, err := h.store.ListAgentTasks(context.Background(), "testprj1", turn.ID)
	if err != nil || len(tasks) != len(steps) {
		t.Fatalf("tasks = %+v, err=%v", tasks, err)
	}
	for i, step := range steps {
		if tasks[i].TargetID != step.agentID || tasks[i].Status != systemdb.TaskStatusCompleted || tasks[i].TargetKind == systemdb.TaskTargetHuman {
			t.Fatalf("task[%d] = %+v", i, tasks[i])
		}
	}
	rec = h.req(http.MethodGet, "/agent-threads/"+turn.ThreadID+"/messages", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Messages []messageDTO `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		found := false
		for _, message := range body.Messages {
			if message.Role == "assistant" && message.AgentID == step.agentID && strings.Contains(message.Content, step.reply) {
				found = true
			}
		}
		if !found {
			t.Fatalf("event reply %q missing: %+v", step.reply, body.Messages)
		}
	}
	return turn
}
