// 文件说明：agent_insights_test.go — internal/api/agenthttp 的单元测试（TestAgentInsightsPrunedSchema）
//
// 用法
//
//	go test ./internal/api/agenthttp -run 'TestAgentInsightsPrunedSchema'
//
// 调用架构
//
//	[上游] internal/api
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agenthttp/agent_insights_test.go
//	         │ 依赖
//	         ▼
//	[下游] internal/systemdb, internal/testutil/fakellm
//	[同包] fleet_handler.go, agent_dto.go
//
// 主要符号
//
//	TestAgentInsightsPrunedSchema(t *testing.T)

package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/testutil/fakellm"
)

// TestAgentInsightsPrunedSchema 验证 /agents/insights 只保留仍在消费的聚合字段与按助手消耗，
// 已清理的 queue 与每助手明细字段（runs / active / prompt_tokens / completion_tokens /
// cached_tokens / reasoning_tokens / avg_duration_ms）不再返回。
func TestAgentInsightsPrunedSchema(t *testing.T) {
	hs := newAgentHarness(t, nil, fakellm.Script{})
	ctx := context.Background()
	agent, err := hs.store.CreateCloudAgent(ctx, systemdb.CloudAgent{
		ProjectID: "testprj1", Name: "Database", BuiltinKey: "database", Module: "database",
	})
	if err != nil {
		t.Fatal(err)
	}
	threadID := hs.createThread(t)
	now := time.Now().UTC()
	if _, err := hs.store.CreateAgentRun(ctx, systemdb.AgentRun{
		ThreadID: threadID, ProjectID: "testprj1", AgentID: agent.ID,
		Status: systemdb.AgentRunCompleted, StartedAt: now, FinishedAt: now,
		PromptTokens: 60, CompletionTokens: 40,
	}); err != nil {
		t.Fatal(err)
	}

	rec := hs.req(http.MethodGet, "/agents/insights?period=7d", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("insights: %d %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if _, hasQueue := payload["queue"]; hasQueue {
		t.Fatalf("insights response must not include queue: %s", rec.Body.String())
	}
	for _, key := range []string{"period", "stats", "agent_count", "tokens", "success_rate", "agents"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing key %s in %s", key, rec.Body.String())
		}
	}
	agents, ok := payload["agents"].([]any)
	if !ok || len(agents) == 0 {
		t.Fatalf("expected non-empty agents list: %s", rec.Body.String())
	}
	first, ok := agents[0].(map[string]any)
	if !ok {
		t.Fatalf("invalid agent item: %#v", agents[0])
	}
	for _, dropped := range []string{"runs", "active", "prompt_tokens", "completion_tokens", "cached_tokens", "reasoning_tokens", "avg_duration_ms"} {
		if _, exists := first[dropped]; exists {
			t.Fatalf("agent insight must not include %s: %v", dropped, first)
		}
	}
	if _, ok := first["total_tokens"]; !ok {
		t.Fatalf("agent insight must keep total_tokens: %v", first)
	}
}
