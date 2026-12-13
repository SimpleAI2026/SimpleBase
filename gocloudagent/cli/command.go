// 文件说明：command.go — 命令行入口：子命令分发表、参数解析与 headless / REPL 两条主路径
//
// 用法
//
//	code := RunCommand(env, args, stdout, stderr)   // 返回进程退出码
//	SetVersion("v1.2.3")                            // 注入版本号
//
// 调用架构
//
//	[上游] gocloudagent（RunCLI 门面）、gocloudagent/cmd
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/command.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（执行内核）、gocloudagent/mcp（出站守卫）
//	[同包] repl.go, config.go, session.go, group_cmd.go
//	[关键引用] RunCommand() ← cli_entry.go
//
// 主要符号
//
//	type Options struct{…}
//	type commandHandler func(env []string, args []string, stdout, stderr *os.File) int
//	func RunCommand(env []string, args []string, stdout, stderr *os.File) int
//	func SetVersion(v string)
//	func Run(opts Options) int
//
// 命令面刻意克制：run / resume / sessions / config / mcp / group。

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
)

// 退出码。
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// version 是 CLI 版本号（由 cmd 通过 -ldflags 注入）。
var version = "dev"

// SetVersion 注入版本号。
func SetVersion(v string) {
	if strings.TrimSpace(v) != "" {
		version = v
	}
}

// Options 是一次运行的参数。
type Options struct {
	// Env 是宿主进程环境。
	Env []string
	// Stdout / Stderr 是输出流。
	Stdout *os.File
	// Stderr 是诊断输出流。
	Stderr *os.File
	// Prompt 是一次性提示词。
	Prompt string
	// Headless 为真时只跑一轮就退出。
	Headless bool
	// JSON 为真时以 JSONL 输出事件。
	JSON bool
	// SessionID 非空时恢复该会话。
	SessionID string
	// Cwd 覆盖工作目录。
	Cwd string
	// ExtraEnv 是额外注入子进程的环境（测试用脚本化 fake agent）。
	ExtraEnv []string
}

// commandHandler 是一个子命令处理器。
type commandHandler func(env []string, args []string, stdout, stderr *os.File) int

// commandHandlers 是子命令分发表。
var commandHandlers = map[string]commandHandler{
	"run":      cmdRun,
	"resume":   cmdResume,
	"sessions": cmdSessions,
	"config":   cmdConfig,
	"mcp":      cmdMCP,
	"group":    cmdGroup,
}

// RunCommand 处理子命令分派，返回退出码。
func RunCommand(env []string, args []string, stdout, stderr *os.File) int {
	opts := Options{Env: env, Stdout: stdout, Stderr: stderr}
	if len(args) == 0 {
		return Run(opts)
	}
	if handler, ok := commandHandlers[args[0]]; ok {
		return handler(env, args[1:], stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return exitOK
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version)
		return exitOK
	default:
		// 无子命令时把参数当 prompt（`gocloudagent "查一下…"`）。
		if strings.HasPrefix(args[0], "-") {
			return Run(parseFlags(opts, args))
		}
		opts.Headless = true
		opts.Prompt = strings.Join(args, " ")
		return Run(opts)
	}
}

// parseFlags 解析 `gocloudagent [-p prompt] [--json] [--cwd dir] [--session id]`。
func parseFlags(opts Options, args []string) Options {
	skip := map[int]bool{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-p", "--print", "--prompt":
			if i+1 < len(args) {
				i++
				skip[i-1], skip[i] = true, true
				opts.Prompt = args[i]
				opts.Headless = true
			}
		case "--json":
			opts.JSON = true
		case "--session", "-s":
			if i+1 < len(args) {
				i++
				skip[i-1], skip[i] = true, true
				opts.SessionID = args[i]
			}
		case "--cwd":
			if i+1 < len(args) {
				i++
				skip[i-1], skip[i] = true, true
				opts.Cwd = args[i]
			}
		}
	}
	var rest []string
	for i, a := range args {
		if skip[i] || strings.HasPrefix(a, "-") {
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) > 0 {
		opts.Prompt = strings.TrimSpace(opts.Prompt + " " + strings.Join(rest, " "))
		opts.Headless = true
	}
	return opts
}

// cmdRun 处理 `gocloudagent run [flags] "prompt"`。
func cmdRun(env []string, args []string, stdout, stderr *os.File) int {
	opts := Options{Env: env, Stdout: stdout, Stderr: stderr, Headless: true}
	opts = parseFlags(opts, args)
	return Run(opts)
}

// cmdResume 处理 `gocloudagent resume <id> [prompt]`。
func cmdResume(env []string, args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: gocloudagent resume <session-id> [prompt]")
		return exitUsage
	}
	opts := Options{Env: env, Stdout: stdout, Stderr: stderr, SessionID: args[0]}
	opts = parseFlags(opts, args[1:])
	if opts.Prompt != "" {
		opts.Headless = true
	}
	return Run(opts)
}

// Run 装载配置并按需跑一轮（headless）或进入 REPL。
func Run(opts Options) int {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	cfg, err := LoadConfig(opts.Env)
	if err != nil {
		fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
		return exitError
	}
	cfg = MergeEnv(cfg, opts.Env)
	if strings.TrimSpace(opts.Cwd) != "" {
		cfg.Workspace = opts.Cwd
	}
	if err := cfg.Validate(opts.Env); err != nil {
		fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
		return exitError
	}
	replOpts := replOptions{
		Env:       opts.Env,
		Config:    cfg,
		Stdout:    opts.Stdout,
		Stderr:    opts.Stderr,
		Stdin:     os.Stdin,
		JSON:      opts.JSON,
		SessionID: opts.SessionID,
		ExtraEnv:  opts.ExtraEnv,
	}
	ctx := context.Background()
	if opts.Headless {
		return runHeadless(ctx, replOpts, cfg, opts.Prompt)
	}
	return runREPL(ctx, replOpts, cfg)
}

// runHeadless 跑一轮就退出（--json 时输出 JSONL 事件）。
func runHeadless(ctx context.Context, opts replOptions, cfg Config, prompt string) int {
	if strings.TrimSpace(prompt) == "" {
		fmt.Fprintln(opts.Stderr, "gocloudagent: empty prompt")
		return exitUsage
	}
	conv, err := openConversation(ctx, opts, cfg, opts.SessionID)
	if err != nil {
		fmt.Fprintln(opts.Stderr, "gocloudagent:", err)
		return exitError
	}
	defer conv.Close()
	renderer := newRenderer(opts.Stdout, opts.Stderr, opts.JSON)
	conv.prompt(ctx, prompt, renderer)
	renderer.Finish()
	return exitOK
}

// cmdSessions 处理 `gocloudagent sessions [list|show|rm]`。
func cmdSessions(env []string, args []string, stdout, stderr *os.File) int {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "list":
		sessions, err := ListSessions(env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		if len(sessions) == 0 {
			fmt.Fprintln(stdout, "no sessions yet")
			return exitOK
		}
		for _, s := range sessions {
			fmt.Fprintf(stdout, "%s  %s  model=%s  cwd=%s\n", s.ID, s.CreatedAt.Format("2006-01-02 15:04"), s.Model, s.Cwd)
		}
		return exitOK
	case "show":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: gocloudagent sessions show <session-id>")
			return exitUsage
		}
		path, err := FindSession(env, args[1])
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		sess, err := OpenSession(path)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		for _, e := range sess.Lines {
			fmt.Fprintf(stdout, "%s\t%s\t%s\n", e.Type, e.Role, oneLine(e.Content))
		}
		return exitOK
	case "rm":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: gocloudagent sessions rm <session-id>")
			return exitUsage
		}
		path, err := FindSession(env, args[1])
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		if err := RemoveSession(path); err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		fmt.Fprintf(stdout, "removed %s\n", path)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown sessions subcommand: %s\n", sub)
		return exitUsage
	}
}

// cmdConfig 处理 `gocloudagent config [show|get|set|path]`。
func cmdConfig(env []string, args []string, stdout, stderr *os.File) int {
	sub := "show"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "path":
		fmt.Fprintln(stdout, configPath(env))
		return exitOK
	case "show":
		cfg, err := LoadConfig(env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		cfg = MergeEnv(cfg, env).masked()
		b, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		fmt.Fprintln(stdout, string(b))
		return exitOK
	case "get":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: gocloudagent config get <key>")
			return exitUsage
		}
		cfg, err := LoadConfig(env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		value, ok := configGet(cfg, args[1])
		if !ok {
			fmt.Fprintf(stderr, "gocloudagent: unknown config key: %s\n", args[1])
			return exitUsage
		}
		fmt.Fprintln(stdout, value)
		return exitOK
	case "set":
		if len(args) < 3 {
			fmt.Fprintln(stderr, "usage: gocloudagent config set <key> <value>")
			return exitUsage
		}
		cfg, err := LoadConfig(env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		if err := configSet(&cfg, args[1], args[2]); err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitUsage
		}
		path, err := SaveConfig(env, cfg)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		fmt.Fprintf(stdout, "saved %s\n", path)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown config subcommand: %s\n", sub)
		return exitUsage
	}
}

// configGet 读取一个配置项（凭据掩码）。
func configGet(cfg Config, key string) (string, bool) {
	switch strings.ToLower(key) {
	case "base_url":
		return cfg.BaseURL, true
	case "api_key":
		return maskSecret(cfg.APIKey), true
	case "api_key_env":
		return cfg.EnvKey(), true
	case "model":
		return cfg.Model, true
	case "command":
		return cfg.ACPCommand(), true
	case "codex_path":
		return cfg.CodexBinary(), true
	case "workspace":
		return cfg.Workspace, true
	case "sandbox_mode":
		return cfg.Sandbox(), true
	case "approval_policy":
		return cfg.Approval(), true
	case "instructions":
		return cfg.Instructions, true
	case "guard_warn":
		return strconv.Itoa(cfg.GuardWarn), true
	case "guard_pause":
		return strconv.Itoa(cfg.GuardPause), true
	case "http_allow_private":
		return strconv.FormatBool(cfg.HTTPAllowPrivate), true
	}
	return "", false
}

// configSet 写入一个配置项。
func configSet(cfg *Config, key, value string) error {
	switch strings.ToLower(key) {
	case "base_url":
		cfg.BaseURL = value
	case "api_key":
		cfg.APIKey = value
	case "api_key_env":
		cfg.APIKeyEnv = value
	case "model":
		cfg.Model = value
	case "command":
		cfg.Command = value
	case "codex_path":
		cfg.CodexPath = value
	case "workspace":
		cfg.Workspace = value
	case "sandbox_mode":
		cfg.SandboxMode = value
	case "approval_policy":
		cfg.ApprovalPolicy = value
	case "instructions":
		cfg.Instructions = value
	case "guard_warn":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("guard_warn must be a non-negative integer")
		}
		cfg.GuardWarn = n
	case "guard_pause":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("guard_pause must be a non-negative integer")
		}
		cfg.GuardPause = n
	case "http_allow_private":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("http_allow_private must be true or false")
		}
		cfg.HTTPAllowPrivate = b
	default:
		return fmt.Errorf("unknown config key: %s", key)
	}
	return nil
}

// cmdMCP 处理 `gocloudagent mcp [list|check]`。
func cmdMCP(env []string, args []string, stdout, stderr *os.File) int {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	cfg, err := LoadConfig(env)
	if err != nil {
		fmt.Fprintln(stderr, "gocloudagent:", err)
		return exitError
	}
	cfg = MergeEnv(cfg, env)
	switch sub {
	case "list":
		servers, err := externalMCPServers(cfg, env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		if len(servers) == 0 {
			fmt.Fprintln(stdout, "no external MCP servers configured")
			return exitOK
		}
		for _, s := range servers {
			fmt.Fprintf(stdout, "%-20s %s\n", s.Name, s.URL)
		}
		return exitOK
	case "check":
		servers, err := externalMCPServers(cfg, env)
		if err != nil {
			fmt.Fprintln(stderr, "gocloudagent:", err)
			return exitError
		}
		bad := probeMCPServers(context.Background(), servers, mcp.NetPolicy{AllowPrivate: cfg.HTTPAllowPrivate})
		if len(bad) == 0 {
			fmt.Fprintln(stdout, "all MCP servers reachable")
			return exitOK
		}
		for _, b := range bad {
			fmt.Fprintln(stderr, "gocloudagent:", b)
		}
		return exitError
	default:
		fmt.Fprintf(stderr, "unknown mcp subcommand: %s\n", sub)
		return exitUsage
	}
}

// printUsage 打印顶层用法。
func printUsage(w *os.File) {
	fmt.Fprint(w, `gocloudagent — local coding assistant CLI (execution kernel: codex-acp)

Usage:
  gocloudagent                        interactive REPL (needs a TTY)
  gocloudagent "prompt"               one-shot headless run
  gocloudagent -p "prompt"            same, explicit flag
  gocloudagent run [flags] "prompt"   headless with flags
  gocloudagent resume <id> [prompt]   continue an existing session
  gocloudagent sessions [list|show|rm]  manage local sessions
  gocloudagent config [show|get|set|path]  manage ~/.gocloudagent/config.json
  gocloudagent mcp [list|check]       inspect external MCP servers
  gocloudagent group [list|show|new|run]  local groups (plan fence first)
  gocloudagent --version | --help

Flags:
  -p, --print <prompt>   prompt for a one-shot run
      --json             emit one JSON event per line
      --session <id>     resume the given session
      --cwd <dir>        workspace root for the session

Layout:
  ~/.gocloudagent/config.json       CLI config (mode 0600)
  ~/.gocloudagent/sessions/*.jsonl  append-only session log
  ~/.gocloudagent/groups/<name>.json group definitions
  ~/.gocloudagent/groups/<name>/    plan files and turn state per group

Environment:
  GOCLOUDAGENT_HOME, GOCLOUDAGENT_BASE_URL, GOCLOUDAGENT_API_KEY,
  GOCLOUDAGENT_API_KEY_ENV, GOCLOUDAGENT_MODEL, GOCLOUDAGENT_COMMAND,
  GOCLOUDAGENT_CODEX_PATH, GOCLOUDAGENT_WORKSPACE, GOCLOUDAGENT_SANDBOX_MODE,
  GOCLOUDAGENT_APPROVAL_POLICY, GOCLOUDAGENT_INSTRUCTIONS,
  GOCLOUDAGENT_GUARD_WARN, GOCLOUDAGENT_GUARD_PAUSE, GOCLOUDAGENT_HTTP_ALLOW_PRIVATE

The model credential only reaches the codex-acp child process through its
environment; it is never written to argv, to the generated config.toml, to
session files or to logs.
`)
}
