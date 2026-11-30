// 文件说明：run.go — is the SimpleBase resource CLI used by cmd/simplebase
//
// 用法
//
//	RunIO(ctx context.Context, args, environ []string, stdout, stderr io.Writer, stdin ...  // RunIO executes one CLI invocation. environ is explicit so tests stay isolated.
//	DispatchKnown(resource, action string) bool  // DispatchKnown 报告 resource+action 是否为可分发的 CLI 命令
//	同包调用：usagef() → collection_transfer.go, commands.go 等；rawOutput → collection_transfer.go；Error() → commands.go
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/agentbridge
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/sbcli/run.go
//	         │ 依赖
//	         ▼
//	[下游] packages/go-sdk
//	[同包] collection_transfer.go, commands.go, config.go, migrations.go, output.go 等 6 个
//	[关键引用] usagef() ← collection_transfer.go, commands.go, migrations.go
//
// 主要符号
//
//	RunIO(ctx context.Context, args, environ []string, stdout, stderr io.Writer, stdin ...
//	DispatchKnown(resource, action string) bool
//	... 另有 5 个顶层符号

package sbcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"

	gosdk "github.com/linkxzhou/SimpleBase/packages/go-sdk"
)

// RunIO executes one CLI invocation. environ is explicit so tests stay isolated.
func RunIO(ctx context.Context, args, environ []string, stdout, stderr io.Writer, stdin io.Reader) int {
	if ctx == nil {
		ctx = context.Background()
	}
	// dev validate / dev status 只读工作区，不需要连接配置。
	localOnly := devLocalOnlyCommand(args)
	// --help / -h / help 与「缺少子命令」在读取连接配置之前处理：帮助不需要连接，
	// 助手模式下模型也靠它拿到可用命令清单（fix-agent-skill-rejection-and-plan-output A4）。
	if code := runHelp(args, environ, stdout, stderr); code >= 0 {
		return code
	}
	cfg, rest, code, err := parseArgsOpts(args, environ, !localOnly)
	if err != nil {
		if code == exitUsage {
			writeFail(stderr, "usage", err.Error(), 0, "")
		} else {
			c := "config_missing"
			if errors.Is(err, errInsecureConfig) {
				c = "config_insecure"
			}
			if err.Error() == "project_mismatch" {
				c = "project_mismatch"
			}
			writeFail(stderr, c, err.Error(), 0, "")
		}
		return code
	}
	if len(rest) < 2 {
		writeFail(stderr, "usage", "usage: simplebase <resource> <action> [--flags]"+knownCommandsSuffix("", ""), 0, "")
		return exitUsage
	}
	var client *gosdk.Client
	if !localOnly {
		client, err = gosdk.NewClient(gosdk.Options{URL: cfg.Endpoint, Token: cfg.Token, ProjectID: cfg.ProjectID})
		if err != nil {
			writeFail(stderr, "config_missing", err.Error(), 0, "")
			return exitConfig
		}
	}
	fn := dispatch(rest[0], rest[1])
	if fn == nil {
		writeFail(stderr, "usage", "unknown command "+rest[0]+" "+rest[1]+knownCommandsSuffix(rest[0], rest[1]), 0, "")
		return exitUsage
	}
	data, err := fn(ctx, client, cfg, rest[2:], stdin)
	if err != nil {
		var de *devError
		if errors.As(err, &de) {
			// 需要确认（退出码 3）时，计划写到 stdout 供人阅读，错误信封照常写 stderr。
			if de.exit == exitConfirm && de.data != nil {
				writeOK(stdout, de.data)
			}
			writeFail(stderr, de.code, de.msg, 0, "")
			return de.exit
		}
		var api *gosdk.APIError
		if errors.As(err, &api) {
			writeFail(stderr, api.Code, api.Message, api.Status, api.RequestID)
			return exitAPI
		}
		var ue *usageError
		if errors.As(err, &ue) {
			writeFail(stderr, "usage", ue.Error(), 0, "")
			return exitUsage
		}
		writeFail(stderr, "usage", err.Error(), 0, "")
		return exitUsage
	}
	if raw, ok := data.(rawOutput); ok {
		if cfg.Agent {
			writeFail(stderr, "agent_raw_export_disabled", "raw collection export is unavailable in agent mode", 0, "")
			return exitUsage
		}
		if _, err := stdout.Write(raw.data); err != nil {
			writeFail(stderr, "output_error", err.Error(), 0, "")
			return exitUsage
		}
		return exitOK
	}
	if cfg.Agent {
		data = stripAgentSecrets(data)
	}
	writeOK(stdout, data)
	return exitOK
}

// runHelp 处理 `--help` / `-h` / `help`（返回 0）与无参数（返回 exitUsage）；
// 不是帮助请求时返回 -1。帮助文本列出全部已登记命令；助手模式（SIMPLEBASE_OUTPUT=json）
// 下用成功信封包裹，模型与人类看到同一份清单。
func runHelp(args, environ []string, stdout, stderr io.Writer) int {
	help := len(args) == 0
	for _, a := range args {
		// 全局 flag 的值不参与判定：`--output help` 里的 help 是取值。
		if a == "--" {
			break
		}
		if a == "--help" || a == "-h" || a == "help" {
			help = true
			break
		}
		if !strings.HasPrefix(a, "-") {
			break
		}
	}
	if !help {
		return -1
	}
	text := "usage: simplebase <resource> <action> [--flags]" + knownCommandsSuffix("", "")
	if jsonOutput(environ) {
		writeOK(stdout, map[string]any{"usage": text, "commands": knownCommands()})
	} else {
		_, _ = io.WriteString(stdout, text+"\n")
	}
	if len(args) == 0 {
		// 缺少子命令：清单照给，但仍按 usage 失败，脚本不能把空命令当成功。
		writeFail(stderr, "usage", text, 0, "")
		return exitUsage
	}
	return exitOK
}

func jsonOutput(environ []string) bool {
	for _, kv := range environ {
		if kv == "SIMPLEBASE_OUTPUT=json" || kv == "SIMPLEBASE_AGENT_RUN=1" {
			return true
		}
	}
	return false
}

// knownCommands 返回已登记命令（"resource action"，按字典序）。
func knownCommands() []string {
	out := make([]string, 0, len(commandSpecs))
	for name := range commandSpecs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// knownCommandsSuffix 为 usage / unknown command 错误追加可用命令：
// 资源已知时只列该资源的子命令，否则列全部。
func knownCommandsSuffix(resource, action string) string {
	var lines []string
	if action != "" {
		for _, name := range knownCommands() {
			if strings.HasPrefix(name, resource+" ") {
				lines = append(lines, name)
			}
		}
	}
	if len(lines) == 0 {
		lines = knownCommands()
	}
	return "\nknown commands: " + strings.Join(lines, ", ")
}

type rawOutput struct{ data []byte }

type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

// DispatchKnown 报告 resource+action 是否为可分发的 CLI 命令
// （planv6.0 §3.6：供 skill 文本对账测试使用）。
func DispatchKnown(resource, action string) bool {
	return dispatch(resource, action) != nil
}

// devLocalOnlyCommand 报告 argv 是否指向只读工作区、不需要连接配置的命令
// （dev validate / dev status）。全局 flag（`--x v` 或 `--x=v`）在前时跳过。
func devLocalOnlyCommand(args []string) bool {
	var positional []string
	for i := 0; i < len(args) && len(positional) < 2; i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "--") {
			if !strings.Contains(a, "=") {
				i++ // 跳过 flag 的值
			}
			continue
		}
		positional = append(positional, a)
	}
	if len(positional) < 2 {
		return false
	}
	switch positional[0] + " " + positional[1] {
	case "dev validate", "dev status":
		return true
	}
	return false
}

func usagef(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

// parseArgsOpts 解析全局 flag。requireCreds 为 false 时允许只给工作区路径
// （dev validate / dev status 不访问远端）。
func parseArgsOpts(args, environ []string, requireCreds bool) (loadedConfig, []string, int, error) {
	fileCfg, err := loadFileConfig(environ)
	if err != nil {
		return loadedConfig{}, nil, exitConfig, err
	}
	cfg := applyEnv(fileCfg, environ)
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "--") {
			rest = append(rest, args[i:]...)
			break
		}
		name, val := a, ""
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			name, val = a[:eq], a[eq+1:]
		} else {
			if i+1 >= len(args) {
				return loadedConfig{}, nil, exitUsage, usagef("flag %s needs a value", name)
			}
			i++
			val = args[i]
		}
		switch name {
		case "--endpoint":
			cfg.Endpoint = val
		case "--token":
			cfg.Token = val
		case "--project":
			cfg.ProjectID = val
		case "--output":
			cfg.Output = val
		default:
			return loadedConfig{}, nil, exitUsage, usagef("unknown flag %s", name)
		}
	}
	if requireCreds && (strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Token) == "" || strings.TrimSpace(cfg.ProjectID) == "") {
		return loadedConfig{}, nil, exitConfig, errors.New("endpoint, token, and project are required " +
			"(set SIMPLEBASE_URL / SIMPLEBASE_TOKEN (or SIMPLEBASE_API_KEY) / SIMPLEBASE_PROJECT_ID or the simplebase config file; " +
			"shells started by the local gocloudagent do not inherit credential-like variables, use the config file there)")
	}
	if !requireCreds && strings.TrimSpace(cfg.Endpoint) == "" {
		if cfg.Output == "" {
			cfg.Output = "json"
		}
		return cfg, rest, 0, nil
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return loadedConfig{}, nil, exitConfig, errors.New("endpoint must be an http(s) origin")
	}
	if bound := delegationProject(cfg.Token); bound != "" && bound != cfg.ProjectID {
		return loadedConfig{}, nil, exitConfig, errors.New("project_mismatch")
	}
	if cfg.Output == "" {
		cfg.Output = "json"
	}
	return cfg, rest, 0, nil
}
