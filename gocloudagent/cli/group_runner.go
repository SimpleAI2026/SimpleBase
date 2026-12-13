// 文件说明：group_runner.go — group.Runner 的本地实现：每个成员任务经 acp.Runner 跑
//
// 用法
//
//	runner := newGroupRunner(cfg, env, g, planDir)
//	res, err := runner.RunTask(ctx, in, emit)   // emit 收 group.Event
//
// 调用架构
//
//	[上游] gocloudagent/cli（group_cmd.go）、gocloudagent/group（执行循环）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/group_runner.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（唯一执行内核）、gocloudagent/group、gocloudagent/plan
//	[同包] acp.go, plan_mcp.go, group_config.go
//
// 主要符号
//
//	type groupRunner struct{…}
//	type replanSignal struct{…}
//	func newGroupRunner(cfg Config, env []string, g GroupConfig, planDir string) *groupRunner
//	func (r *groupRunner) RunTask(ctx context.Context, in group.TaskInput, emit func(group.Event)) (group.TaskResult, error)
//	func (s *replanSignal) sessionRequestsReplan() bool
//
// 关键接线：规划工具组经本地 MCP（plan_mcp.go）注入成员的 MCP Servers；
// 成员调用 plan(action=replan) 时由 replanSignal 捕获，翻译成
// group.TaskResult.NeedReplan，交回引擎回到栅栏。

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// groupRunner 是 group.Runner 的本地实现。
type groupRunner struct {
	cfg     Config
	env     []string
	group   GroupConfig
	planDir string
	// external 是外部 MCP Server（与本地规划工具组一起注入）。
	external []acp.MCPServer
	// extraEnv 是额外注入子进程的环境（测试用脚本化 fake agent）。
	extraEnv []string
}

// newGroupRunner 构造群 Runner。
func newGroupRunner(cfg Config, env []string, g GroupConfig, planDir string) *groupRunner {
	return &groupRunner{cfg: cfg, env: env, group: g, planDir: planDir}
}

// withExternalServers 设置外部 MCP Server。
func (r *groupRunner) withExternalServers(servers []acp.MCPServer) *groupRunner {
	r.external = servers
	return r
}

// withExtraEnv 设置额外注入子进程的环境。
func (r *groupRunner) withExtraEnv(env []string) *groupRunner {
	r.extraEnv = env
	return r
}

// RunTask 执行一个成员任务：起一个 ACP 会话跑 codex-acp，把事件转成群事件。
func (r *groupRunner) RunTask(ctx context.Context, in group.TaskInput, emit func(group.Event)) (group.TaskResult, error) {
	member, ok := r.group.memberOf(in.AgentID)
	if !ok {
		return group.TaskResult{Failed: true, ErrorCode: "agent_not_in_tag"},
			fmt.Errorf("cli: member %q is not in group %q", in.AgentID, r.group.Name)
	}
	signal := &replanSignal{}
	constraints := r.group.constraints()
	tools := &plan.Tools{
		Store:       &plan.FileStore{Dir: r.planDir},
		Constraints: func() (plan.Constraints, bool) { return constraints, true },
		OnDecision:  signal.observe,
	}
	planSrv, err := startPlanServer(tools)
	if err != nil {
		return group.TaskResult{Failed: true, ErrorCode: "plan_mcp_unavailable"}, err
	}
	defer planSrv.Close()

	servers := append([]acp.MCPServer{planSrv.MCPServer()}, r.external...)
	sess := newACPSession(acpOptions{
		Config:       r.cfg,
		WorkDir:      r.workDir(),
		ProcessEnv:   r.env,
		Env:          r.extraEnv,
		MCPServers:   servers,
		Instructions: member.Instruction,
		Model:        member.Model,
	})
	if err := sess.Start(ctx); err != nil {
		return group.TaskResult{Failed: true, ErrorCode: "acp_unavailable"}, err
	}
	defer sess.Close()
	if in.OnRunID != nil {
		in.OnRunID(sess.SessionID())
	}

	message := in.Message
	if strings.TrimSpace(in.Context) != "" {
		message = in.Context + "\n\n" + in.Message
	}
	var sb strings.Builder
	emitFn := func(ev acp.Event) {
		switch ev.Type {
		case acp.EventToken:
			sb.WriteString(ev.Content)
			emitGroupProgress(emit, in.AgentID, sb.String())
		case acp.EventToolCall:
			emitGroupProgress(emit, in.AgentID, sb.String()+"\n["+ev.Name+"] "+compactArgs(ev.Arguments))
		case acp.EventToolResult:
			emitGroupProgress(emit, in.AgentID, sb.String()+"\n["+ev.Name+"] "+oneLine(ev.Content))
		}
	}
	res, err := sess.Prompt(ctx, message, emitFn)
	result := group.TaskResult{Content: res.Text, RunID: sess.SessionID()}
	if strings.TrimSpace(result.Content) == "" {
		result.Content = sb.String()
	}
	if signal.sessionRequestsReplan() {
		result.NeedReplan = true
	}
	if err != nil {
		result.Failed = true
		result.ErrorCode = "run_failed"
		return result, err
	}
	return result, nil
}

// workDir 返回群任务的工作目录（配置里的 workspace 或进程当前目录）。
func (r *groupRunner) workDir() string {
	if w := strings.TrimSpace(r.cfg.Workspace); w != "" {
		return w
	}
	if cwd, err := filepath.Abs("."); err == nil {
		return cwd
	}
	return "."
}

// emitGroupProgress 发一条群进度帧（成员助手正文）。
func emitGroupProgress(emit func(group.Event), agentID, content string) {
	if emit == nil {
		return
	}
	data, err := json.Marshal(map[string]any{"content": content})
	if err != nil {
		return
	}
	emit(group.Event{Type: group.EventProgress, AgentID: agentID, Data: data})
}

// replanSignal 记录成员会话是否请求再规划。
type replanSignal struct {
	mu        sync.Mutex
	requested bool
	decision  plan.Decision
}

// observe 记录一次规划决策；action=replan 即视为请求再规划。
func (s *replanSignal) observe(_ context.Context, d plan.Decision) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decision = d
	if d.Action == plan.ActionReplan {
		s.requested = true
	}
}

// sessionRequestsReplan 报告本次成员会话是否请求再规划。
func (s *replanSignal) sessionRequestsReplan() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requested
}
