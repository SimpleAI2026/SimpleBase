// 文件说明：repl.go — 单助手交互式 REPL（每轮经 acp.Runner 驱动本地 codex-acp）
//
// 用法
//
//	c, err := openConversation(ctx, opts, cfg, "")   // 新会话
//	c, err = openConversation(ctx, opts, cfg, "id")    // 恢复会话
//	c.prompt(ctx, "你好", renderer)                    // 跑一轮
//
// 调用架构
//
//	[上游] gocloudagent/cli（command.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/repl.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（唯一执行内核）、gocloudagent/plan（本地 MCP 工具组）
//	[同包] command.go, acp.go, plan_mcp.go, session.go
//
// 主要符号
//
//	type conversation struct{…}
//	type replOptions struct{…}
//	func openConversation(ctx context.Context, opts replOptions, cfg Config, sessionID string) (*conversation, error)
//	func (c *conversation) prompt(ctx context.Context, text string, r *renderer)
//	func (c *conversation) Close()
//	func runREPL(ctx context.Context, opts replOptions, cfg Config) int
//
// REPL 指令：/help /new /resume [id] /sessions /status /exit。

package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/plan"
)

// replOptions 是 REPL 与 headless 共用的运行参数。
type replOptions struct {
	// Env 是宿主进程环境。
	Env []string
	// Config 是 CLI 配置。
	Config Config
	// Stdout / Stderr 是输出流。
	Stdout io.Writer
	// Stderr 是诊断输出流。
	Stderr io.Writer
	// Stdin 是输入流。
	Stdin io.Reader
	// JSON 为真时以 JSONL 输出事件。
	JSON bool
	// SessionID 非空时恢复该会话。
	SessionID string
	// ExtraEnv 是额外注入子进程的环境（测试用脚本化 fake agent）。
	ExtraEnv []string
}

// conversation 是一个本地会话：会话文件 + 一个 ACP 会话。
type conversation struct {
	session *Session
	acp     *acpSession
	planSrv *planServer
	workDir string
}

// Close 关闭 ACP 会话（会话文件保留）。
func (c *conversation) Close() {
	if c == nil {
		return
	}
	if c.acp != nil {
		_ = c.acp.Close()
		c.acp = nil
	}
	if c.planSrv != nil {
		_ = c.planSrv.Close()
		c.planSrv = nil
	}
}

// openConversation 打开（或新建）一个会话并连上 codex-acp。
func openConversation(ctx context.Context, opts replOptions, cfg Config, sessionID string) (*conversation, error) {
	var (
		sess *Session
		err  error
	)
	if strings.TrimSpace(sessionID) != "" {
		path, ferr := FindSession(opts.Env, sessionID)
		if ferr != nil {
			return nil, ferr
		}
		sess, err = OpenSession(path)
		if err != nil {
			return nil, err
		}
	} else {
		sess, err = NewSession(opts.Env, cfg, workspaceDir(cfg))
		if err != nil {
			return nil, err
		}
	}
	conv := &conversation{session: sess, workDir: workspaceOf(sess, cfg)}
	if err := conv.start(ctx, opts, cfg); err != nil {
		return nil, err
	}
	return conv, nil
}

// start 建立 ACP 会话（并注入本地规划工具组与外部 MCP Server）。
func (c *conversation) start(ctx context.Context, opts replOptions, cfg Config) error {
	servers, err := externalMCPServers(cfg, opts.Env)
	if err != nil {
		return err
	}
	var planSrv *planServer
	if cfg.PlanToolsEnabled() {
		// 规划记录落在会话目录下（planning-with-files 布局）。
		planDir := filepath.Join(HomeDir(opts.Env), "sessions", c.session.ID, "plan")
		tools := &plan.Tools{Store: &plan.FileStore{Dir: planDir}}
		planSrv, err = startPlanServer(tools)
		if err != nil {
			return err
		}
		servers = append(servers, planSrv.MCPServer())
		c.planSrv = planSrv
	}
	c.acp = newACPSession(acpOptions{
		Config:     cfg,
		WorkDir:    c.workDir,
		ProcessEnv: opts.Env,
		Env:        opts.ExtraEnv,
		MCPServers: servers,
		ResumeID:   c.session.ACPSessionID(),
		OnStderr:   func(line string) { fmt.Fprintf(opts.Stderr, "[agent] %s\n", agentcore.RedactSecrets(line)) },
	})
	if err := c.acp.Start(ctx); err != nil {
		if planSrv != nil {
			_ = planSrv.Close()
			c.planSrv = nil
		}
		return err
	}
	// 记录 ACP 会话 id，/resume 用它恢复对话。
	_ = c.session.AppendACPSessionID(c.acp.SessionID())
	return nil
}

// prompt 跑一轮：用户消息进会话文件，事件边渲染边落盘。
func (c *conversation) prompt(ctx context.Context, text string, r *renderer) {
	if c.acp == nil {
		return
	}
	_ = c.session.AppendMessage("user", agentcore.RedactSecrets(text))
	var sb strings.Builder
	emit := func(ev acp.Event) {
		switch ev.Type {
		case acp.EventToken:
			sb.WriteString(ev.Content)
		case acp.EventToolCall:
			_ = c.session.AppendToolCall(ev.CallID, ev.Name, agentcore.RedactSecrets(ev.Arguments))
		case acp.EventToolResult:
			_ = c.session.AppendToolResult(ev.CallID, ev.Name, agentcore.RedactSecrets(ev.Content), ev.IsError)
		}
		r.Event(ev)
	}
	res, err := c.acp.Prompt(ctx, text, emit)
	if err != nil {
		fmt.Fprintf(optsStderr(r), "gocloudagent: %v\n", err)
		return
	}
	content := res.Text
	if strings.TrimSpace(content) == "" {
		content = sb.String()
	}
	_ = c.session.AppendMessage("assistant", agentcore.RedactSecrets(content))
}

// runREPL 跑交互式循环。
func runREPL(ctx context.Context, opts replOptions, cfg Config) int {
	conv, err := openConversation(ctx, opts, cfg, opts.SessionID)
	if err != nil {
		fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
		return exitError
	}
	defer conv.Close()

	renderer := newRenderer(opts.Stdout, opts.Stderr, opts.JSON)
	if !opts.JSON {
		fmt.Fprintf(opts.Stdout, "gocloudagent (codex-acp) · session %s · /help for commands\n", conv.session.ID)
	}
	reader := bufio.NewReader(opts.Stdin)
	for {
		if !opts.JSON {
			fmt.Fprint(opts.Stdout, "> ")
		}
		line, err := reader.ReadString('\n')
		text := strings.TrimSpace(line)
		if err != nil && text == "" {
			break
		}
		if text != "" {
			if strings.HasPrefix(text, "/") {
				next, quit := handleSlash(ctx, opts, cfg, conv, text)
				if quit {
					return exitOK
				}
				if next != nil {
					conv.Close()
					conv = next
				}
			} else {
				conv.prompt(ctx, text, renderer)
				renderer.Finish()
			}
		}
		if err != nil {
			break
		}
	}
	renderer.Finish()
	return exitOK
}

// handleSlash 处理 REPL 指令；返回新会话（/new、/resume）与是否退出。
func handleSlash(ctx context.Context, opts replOptions, cfg Config, conv *conversation, line string) (*conversation, bool) {
	fields := strings.Fields(line)
	cmd := strings.ToLower(fields[0])
	arg := ""
	if len(fields) > 1 {
		arg = strings.TrimSpace(strings.Join(fields[1:], " "))
	}
	switch cmd {
	case "/help", "/?":
		printREPLHelp(opts.Stdout)
	case "/exit", "/quit":
		return nil, true
	case "/status":
		fmt.Fprintf(opts.Stdout, "session: %s\nmodel: %s\nworkspace: %s\nacp session: %s\n",
			conv.session.ID, cfg.Model, conv.workDir, conv.acp.SessionID())
	case "/sessions":
		sessions, err := ListSessions(opts.Env)
		if err != nil {
			fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
			break
		}
		for _, s := range sessions {
			fmt.Fprintf(opts.Stdout, "%s  %s  %s\n", s.ID, s.CreatedAt.Format("2006-01-02 15:04"), s.Model)
		}
	case "/new":
		next, err := openConversation(ctx, opts, cfg, "")
		if err != nil {
			fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
			break
		}
		fmt.Fprintf(opts.Stdout, "new session: %s\n", next.session.ID)
		return next, false
	case "/resume":
		id := arg
		if id == "" {
			sessions, err := ListSessions(opts.Env)
			if err != nil {
				fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
				break
			}
			for _, s := range sessions {
				fmt.Fprintf(opts.Stdout, "%s  %s  %s\n", s.ID, s.CreatedAt.Format("2006-01-02 15:04"), s.Model)
			}
			fmt.Fprintln(opts.Stdout, "usage: /resume <session-id>")
			break
		}
		next, err := openConversation(ctx, opts, cfg, id)
		if err != nil {
			fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
			break
		}
		fmt.Fprintf(opts.Stdout, "resumed session: %s\n", next.session.ID)
		return next, false
	default:
		fmt.Fprintf(opts.Stderr, "unknown command: %s (try /help)\n", cmd)
	}
	return nil, false
}

// printREPLHelp 打印 REPL 指令说明。
func printREPLHelp(w io.Writer) {
	fmt.Fprint(w, `commands:
  /help              show this help
  /status            show the current session
  /sessions          list local sessions
  /new               start a new session
  /resume <id>       resume an existing session
  /exit              leave the REPL

Anything else is sent to the agent as a message.
`)
}

// workspaceDir 返回本次会话的工作目录（配置优先，否则进程当前目录）。
func workspaceDir(cfg Config) string {
	if w := strings.TrimSpace(cfg.Workspace); w != "" {
		return w
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

// workspaceOf 返回会话的工作目录（会话记录优先，其次配置，最后当前目录）。
func workspaceOf(sess *Session, cfg Config) string {
	if sess != nil && strings.TrimSpace(sess.Meta.Cwd) != "" {
		return sess.Meta.Cwd
	}
	return workspaceDir(cfg)
}

// optsStderr 返回渲染器的诊断流（REPL 内部提示用）。
func optsStderr(r *renderer) io.Writer {
	if r == nil {
		return io.Discard
	}
	return r.errw
}
