// 文件说明：group_test.go — 群模式的 ACP 接线与再规划判定的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/group_test.go
//	         │
//	         ▼
//	[下游] gocloudagent/acp、gocloudagent/group、gocloudagent/plan
//	[同包] group_runner.go, fake_agent_test.go
//
// 主要符号
//
//	func TestGroupRunnerRunsMemberTaskThroughACP(t *testing.T)
//	func TestGroupRunnerInjectsPlanMCPServer(t *testing.T)
//	func TestGroupRunnerDetectsReplanRequest(t *testing.T)
//	func TestGroupMembersImplementsPorts(t *testing.T)

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// fakeAgentCommand 返回测试二进制路径（被当作脚本化 ACP Agent 拉起）。
func fakeAgentCommand(t *testing.T) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	return bin
}

// newTestGroupRunner 构造一个指向假 Agent 的群 Runner。
func newTestGroupRunner(t *testing.T, script string) *groupRunner {
	t.Helper()
	work := t.TempDir()
	cfg := Config{
		BaseURL:   "https://example.invalid/v1",
		APIKey:    "sk-test-0123456789abcdef",
		Model:     "test-model",
		Command:   fakeAgentCommand(t),
		Workspace: work,
	}
	g := GroupConfig{
		Name:    "demo",
		Members: []GroupMember{{ID: "assistant", Instruction: "You are the assistant."}},
	}
	runner := newGroupRunner(cfg, []string{"PATH=" + os.Getenv("PATH")}, g, filepath.Join(work, "plan"))
	runner.withExtraEnv([]string{
		fakeAgentEnv + "=1",
		fakeScriptEnv + "=" + script,
		fakeTargetEnv + "=assistant",
	})
	return runner
}

// TestGroupRunnerRunsMemberTaskThroughACP 断言成员任务真的经 acp.Runner 跑完。
func TestGroupRunnerRunsMemberTaskThroughACP(t *testing.T) {
	runner := newTestGroupRunner(t, "basic")
	res, err := runner.RunTask(context.Background(), group.TaskInput{
		AgentID: "assistant",
		Message: "do the work",
	}, nil)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if res.Failed {
		t.Fatalf("RunTask failed: %+v", res)
	}
	if !strings.Contains(res.Content, "hello") || !strings.Contains(res.Content, "world") {
		t.Fatalf("content = %q, want the streamed assistant text", res.Content)
	}
	if res.RunID == "" {
		t.Fatalf("RunID is empty, want the ACP session id")
	}
	if res.NeedReplan {
		t.Fatalf("NeedReplan = true, want false for a normal turn")
	}
}

// TestGroupRunnerInjectsPlanMCPServer 断言规划工具组被注入成员的 MCP Servers。
func TestGroupRunnerInjectsPlanMCPServer(t *testing.T) {
	runner := newTestGroupRunner(t, "mcp")
	res, err := runner.RunTask(context.Background(), group.TaskInput{
		AgentID: "assistant",
		Message: "list the tools",
	}, nil)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if !strings.Contains(res.Content, "mcp:"+planMCPName) {
		t.Fatalf("content = %q, want the injected plan MCP server", res.Content)
	}
}

// TestGroupRunnerDetectsReplanRequest 断言 plan(action=replan) 会被捕获。
func TestGroupRunnerDetectsReplanRequest(t *testing.T) {
	runner := newTestGroupRunner(t, "replan")
	res, err := runner.RunTask(context.Background(), group.TaskInput{
		AgentID: "assistant",
		Message: "replan it",
	}, nil)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if !res.NeedReplan {
		t.Fatalf("NeedReplan = false, want true after plan(action=replan); content=%q", res.Content)
	}
	if strings.Contains(res.Content, "call error") || strings.Contains(res.Content, "connect error") {
		t.Fatalf("plan tool call failed: %q", res.Content)
	}
}

// TestGroupMembersImplementsPorts 覆盖 group.Members 端口实现。
func TestGroupMembersImplementsPorts(t *testing.T) {
	members := newGroupMembers(map[string]GroupConfig{
		"demo": {
			Name:           "demo",
			ConfirmPolicy:  plan.ConfirmAuto,
			FallbackMember: "assistant",
			Members:        []GroupMember{{ID: "assistant"}, {ID: "reviewer"}},
		},
	})
	g, err := members.Group(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	if len(g.MemberIDs) != 2 || g.MemberIDs[0] != "assistant" {
		t.Fatalf("member ids = %v, want [assistant reviewer]", g.MemberIDs)
	}
	if g.Policy.FallbackAgent != "assistant" {
		t.Fatalf("fallback = %q, want assistant", g.Policy.FallbackAgent)
	}
	cands, err := members.Candidates(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	if len(cands) != 2 || cands[1].ID != "reviewer" {
		t.Fatalf("candidates = %+v, want both members", cands)
	}
	if _, err := members.Group(context.Background(), "missing"); err == nil {
		t.Fatalf("Group(missing) = nil error, want failure")
	}
}
