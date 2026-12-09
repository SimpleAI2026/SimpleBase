// 文件说明：fence_test.go — group 包 Plan 栅栏的规则短路测试
//
// 用法
//
//	go test ./gocloudagent/group -run 'TestFenceRuleShortcut'
//
// 调用架构
//
//	[上游] Engine.Submit / replan（栅栏入口）
//	         │ 同包调用
//	         ▼
//	[本文件] gocloudagent/group/fence_test.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/plan
//
// 主要符号
//
//	countingChat（记录规划模型调用次数的 ChatClient）
//	TestFenceRuleShortcut(t *testing.T)
//	TestFenceComplexRequestUsesPlanner(t *testing.T)

package group

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// countingChat 统计规划模型被调用的次数，并固定返回一个有效决策。
type countingChat struct {
	mu    sync.Mutex
	calls int
}

func (c *countingChat) Chat(context.Context, string, agentcore.ChatRequest) (agentcore.ChatResponse, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	raw, _ := json.Marshal(plan.Decision{
		Action: plan.ActionCreate, Goal: "goal", Complexity: plan.ComplexitySimple,
		Dispatches: []plan.Dispatch{{Ref: "d1", TargetKind: plan.TargetAgent, TargetID: "a", Message: "work"}},
	})
	return agentcore.ChatResponse{ToolCalls: []agentcore.ChatToolCall{{Name: plan.ToolPlan, Arguments: string(raw)}}}, nil
}

func (c *countingChat) Stream(context.Context, string, agentcore.ChatRequest) (agentcore.TokenStream, error) {
	return nil, fmt.Errorf("stream not implemented")
}

func (c *countingChat) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// 规则短路必须覆盖高置信的简单请求，且不产生规划模型调用。
func TestFenceRuleShortcut(t *testing.T) {
	for _, tc := range []struct {
		name    string
		group   Group
		in      TurnInput
		wantID  string
		wantIDs []string
	}{
		{
			name:   "single-member",
			group:  Group{ID: "g", MemberIDs: []string{"a"}},
			in:     TurnInput{UserText: "你好"},
			wantID: "a",
		},
		{
			name:   "single-mention",
			group:  Group{ID: "g", MemberIDs: []string{"a", "b", "c"}, Policy: Policy{FallbackAgent: "b"}},
			in:     TurnInput{UserText: "查一下这个", Mentions: []string{"c"}},
			wantID: "c",
		},
		{
			name:   "short-business-request-still-plans",
			group:  Group{ID: "g", MemberIDs: []string{"a", "b"}, Policy: Policy{FallbackAgent: "b"}},
			in:     TurnInput{UserText: "列一下有哪些数据库"},
			wantID: "",
		},
		{
			name:   "greeting-with-fallback",
			group:  Group{ID: "g", MemberIDs: []string{"a", "b"}, Policy: Policy{FallbackAgent: "a"}},
			in:     TurnInput{UserText: "你好"},
			wantID: "a",
		},
		{
			name:    "single-human-mention",
			group:   Group{ID: "g", MemberIDs: []string{"a", "b"}, HumanID: "user:u1", HumanName: "U"},
			in:      TurnInput{UserText: "确认一下", MentionedHuman: true},
			wantIDs: []string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			llm := &countingChat{}
			f := &fence{planner: &plan.Planner{LLM: llm}}
			cands := make([]plan.Candidate, 0, len(tc.group.MemberIDs))
			for _, id := range tc.group.MemberIDs {
				cands = append(cands, plan.Candidate{ID: id, Name: id})
			}
			res, err := f.decide(context.Background(), tc.in, tc.group, cands)
			if err != nil {
				t.Fatalf("decide: %v", err)
			}
			if tc.name == "single-human-mention" {
				if len(res.decision.Dispatches) != 1 || res.decision.Dispatches[0].TargetKind != plan.TargetHuman {
					t.Fatalf("human dispatch=%+v", res.decision.Dispatches)
				}
				return
			}
			if tc.wantID == "" {
				// 业务短语无法用规则选人：必须交给规划模型。
				if res.rule || llm.count() != 1 {
					t.Fatalf("expected planner path, rule=%v calls=%d", res.rule, llm.count())
				}
				return
			}
			if !res.rule || res.decision.Source != plan.SourceRule {
				t.Fatalf("expected rule decision, got rule=%v source=%q", res.rule, res.decision.Source)
			}
			if llm.count() != 0 {
				t.Fatalf("planner must not be called for simple request, calls=%d", llm.count())
			}
			if len(res.decision.Dispatches) != 1 || res.decision.Dispatches[0].TargetID != tc.wantID {
				t.Fatalf("dispatch=%+v want %s", res.decision.Dispatches, tc.wantID)
			}
		})
	}
}

// 多步请求仍然交给规划模型：规则不能替代依赖图。
func TestFenceComplexRequestUsesPlanner(t *testing.T) {
	llm := &countingChat{}
	f := &fence{planner: &plan.Planner{LLM: llm}}
	g := Group{ID: "g", MemberIDs: []string{"a", "b"}, Policy: Policy{FallbackAgent: "a"}}
	res, err := f.decide(context.Background(), TurnInput{
		UserText: "先查订单表，然后把结果汇总成报表，最后核对对象存储里的导出文件",
	}, g, []plan.Candidate{{ID: "a"}, {ID: "b"}})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if res.rule {
		t.Fatal("multi-step request must not be rule-shortcut")
	}
	if llm.count() != 1 {
		t.Fatalf("planner calls=%d, want 1", llm.count())
	}
}

// 短业务请求没有兜底助手：仍然走规划模型（规则没有成员职责信息）。
func TestFenceShortRequestWithoutFallbackUsesPlanner(t *testing.T) {
	llm := &countingChat{}
	f := &fence{planner: &plan.Planner{LLM: llm}}
	g := Group{ID: "g", MemberIDs: []string{"a", "b"}}
	res, err := f.decide(context.Background(), TurnInput{UserText: "列一下有哪些数据库"}, g, []plan.Candidate{{ID: "a"}, {ID: "b"}})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if res.rule || llm.count() != 1 {
		t.Fatalf("expected planner path, rule=%v calls=%d", res.rule, llm.count())
	}
}
