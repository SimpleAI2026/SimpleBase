// 文件说明：group_cmd.go — `gocloudagent group` 子命令：列群、看群、建群、跑一轮群消息
//
// 用法
//
//	gocloudagent group list
//	gocloudagent group show <name>
//	gocloudagent group new <name>
//	gocloudagent group run <name> "消息"
//
// 调用架构
//
//	[上游] gocloudagent/cli（command.go 子命令分发表）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/group_cmd.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/group（引擎）、gocloudagent/plan（规划器）
//	[同包] group_config.go, group_runner.go, group_store.go, chatclient.go
//
// 主要符号
//
//	func cmdGroup(env []string, args []string, stdout, stderr *os.File) int
//	func runGroupTurn(ctx context.Context, env []string, cfg Config, name, message string, stdout, stderr *os.File) int
//
// 执行链：group.Engine（栅栏 → 分工 → 调度）→ groupRunner（每个成员任务经
// acp.Runner 跑）→ 本地规划工具组（经本地 MCP 注入）。

package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// cmdGroup 处理 group 子命令。
func cmdGroup(env []string, args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		printGroupUsage(stdout)
		return exitOK
	}
	switch args[0] {
	case "list":
		return groupList(env, stdout, stderr)
	case "show":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: gocloudagent group show <name>")
			return exitUsage
		}
		return groupShow(env, args[1], stdout, stderr)
	case "new":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: gocloudagent group new <name>")
			return exitUsage
		}
		return groupNew(env, args[1], stdout, stderr)
	case "run":
		if len(args) < 3 {
			fmt.Fprintln(stderr, "usage: gocloudagent group run <name> \"message\"")
			return exitUsage
		}
		return groupRun(env, args[1], strings.Join(args[2:], " "), stdout, stderr)
	case "help", "-h", "--help":
		printGroupUsage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown group subcommand: %s\n", args[0])
		printGroupUsage(stderr)
		return exitUsage
	}
}

// groupList 列出全部群。
func groupList(env []string, stdout, stderr *os.File) int {
	groups, err := ListGroups(env)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	if len(groups) == 0 {
		fmt.Fprintln(stdout, "no groups yet; create one with: gocloudagent group new <name>")
		return exitOK
	}
	for _, g := range groups {
		fmt.Fprintf(stdout, "%-20s members=%d confirm=%s fallback=%s\n",
			g.Name, len(g.Members), orDefault(g.ConfirmPolicy, plan.ConfirmAuto), orDefault(g.FallbackMember, "-"))
	}
	return exitOK
}

// groupShow 打印一个群的成员与策略。
func groupShow(env []string, name string, stdout, stderr *os.File) int {
	g, err := LoadGroup(env, name)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "group: %s\n", g.Name)
	fmt.Fprintf(stdout, "confirm policy: %s\n", orDefault(g.ConfirmPolicy, plan.ConfirmAuto))
	fmt.Fprintf(stdout, "fallback member: %s\n", orDefault(g.FallbackMember, "-"))
	if g.RoutingPrompt != "" {
		fmt.Fprintf(stdout, "routing prompt: %s\n", g.RoutingPrompt)
	}
	fmt.Fprintln(stdout, "members:")
	for _, m := range g.Members {
		fmt.Fprintf(stdout, "  - %s: %s\n", m.ID, m.Instruction)
	}
	return exitOK
}

// groupNew 创建一个单成员样例群（不覆盖已有文件）。
func groupNew(env []string, name string, stdout, stderr *os.File) int {
	name = strings.TrimSpace(name)
	if name == "" {
		fmt.Fprintln(stderr, "group name must not be empty")
		return exitUsage
	}
	if _, err := LoadGroup(env, name); err == nil {
		fmt.Fprintf(stderr, "gocloudagent: group %q already exists\n", name)
		return exitError
	}
	g := GroupConfig{
		Name:           name,
		RoutingPrompt:  "先摸清结构再动笔；需要多步时按依赖顺序分工。",
		FallbackMember: "assistant",
		ConfirmPolicy:  plan.ConfirmAuto,
		Members: []GroupMember{{
			ID:          "assistant",
			Instruction: "You are a careful assistant. Finish what you are asked and report the result.",
		}},
	}
	path, err := SaveGroup(env, g)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "created %s\n", path)
	return exitOK
}

// groupRun 跑一轮群消息（headless）。
func groupRun(env []string, name, message string, stdout, stderr *os.File) int {
	cfg, err := LoadConfig(env)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	cfg = MergeEnv(cfg, env)
	if err := cfg.Validate(env); err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	return runGroupTurn(context.Background(), env, cfg, name, message, stdout, stderr)
}

// runGroupTurn 装配群引擎并跑一轮。
func runGroupTurn(ctx context.Context, env []string, cfg Config, name, message string, stdout, stderr *os.File) int {
	g, err := LoadGroup(env, name)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	store, err := openGroupStore(groupStatePath(env, name))
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	members := newGroupMembers(map[string]GroupConfig{name: g})
	runner := newGroupRunner(cfg, env, g, groupPlanDir(env, name))
	external, err := externalMCPServers(cfg, env)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	runner.withExternalServers(external)
	planner := &plan.Planner{
		LLM:   &chatClient{baseURL: cfg.BaseURL, apiKey: cfg.Secret(env), model: cfg.Model},
		Scope: "cli",
		Model: cfg.Model,
	}
	engine, err := group.NewEngine(planner, runner, store, members)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	res, err := engine.RunHeadless(ctx, group.TurnInput{
		ThreadID:      "cli-" + name,
		GroupID:       name,
		Initiator:     "user:cli",
		UserText:      message,
		RoutingPrompt: g.RoutingPrompt,
	})
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "turn %s: %s\n", res.TurnID, res.Status)
	if strings.TrimSpace(res.Content) != "" {
		fmt.Fprintln(stdout, res.Content)
	}
	if res.Status == group.TurnFailed {
		return exitError
	}
	return exitOK
}

// printGroupUsage 打印 group 子命令用法。
func printGroupUsage(w *os.File) {
	fmt.Fprint(w, `usage:
  gocloudagent group list            list local groups
  gocloudagent group show <name>     show members and policy
  gocloudagent group new <name>      create a single-member group
  gocloudagent group run <name> msg  run one headless group turn

Group definitions live in ~/.gocloudagent/groups/<name>.json.
Each member task runs through codex-acp; the plan / explore / reflect tools
are injected over a local in-process MCP server.
`)
}

// orDefault 返回非空值，否则给出兜底。
func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
