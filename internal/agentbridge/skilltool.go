// 文件说明：skilltool.go — simplebase CLI 工具（MCPTool）：命令校验、权限降权与执行
//
// 用法
//
//	tools, err := provider.buildSkillTools(req)   // 由 MCPTools 调用
//	out, err := provider.ExecSimplebase(ctx, req, callID, argv, stdin)   // run 级 MCP 执行端
//
// 调用架构
//
//	[上游] internal/agentbridge/run_tools.go, internal/api（run 级 MCP 端点）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/skilltool.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore, gocloudagent/cloudagent, internal/auth
//	[同包] mcptool.go, runtime_provider.go, tools.go
//
// 主要符号
//
//	type simplebaseArgs struct{…}
//	func (r *RuntimeProvider) buildSkillTools(req cloudagent.RunRequest) ([]MCPTool, error)
//	func (r *RuntimeProvider) ExecSimplebase(ctx, req, callID, argv, stdin) (string, error)

package agentbridge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	agentskills "github.com/linkxzhou/SimpleBase/internal/agentbridge/agentskills"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

type simplebaseArgs struct {
	Argv []string `json:"argv" jsonschema:"description=simplebase CLI arguments, without the binary name"`
	// Stdin 是内联传给 CLI 的标准输入（planv6.0 D3）：--file - 场景的文件内容。
	// 上限 256KiB，与 handler 一致；超过上限返回 usage，由模型分段处理。
	Stdin string `json:"stdin,omitempty" jsonschema:"description=inline stdin content for --file - (max 256KiB), e.g. function source code or batch JSON"`
}

// stdinMaxBytes 是工具参数 stdin 的上限（planv6.0 §3.2）。
const stdinMaxBytes = 256 << 10

// commandPolicyUnavailable 是命令策略缺失/出错时的稳定错误码。
// 这是装配错误，不是权限问题：任何情况下都不执行命令。
const commandPolicyUnavailable = "command_policy_unavailable"

func (r *RuntimeProvider) buildSkillTools(req cloudagent.RunRequest) ([]MCPTool, error) {
	sb := newMCPTool("simplebase", "Run the simplebase CLI for resources loaded in this turn. Pass argv as a string array. Do not include the binary name, a shell pipeline, or any token. File content goes in the stdin field with --file -.", false,
		func(ctx context.Context, in simplebaseArgs) (string, error) {
			return r.execSimplebase(ctx, req, in.Argv, in.Stdin)
		})
	sandboxIDs := make([]string, 0, 4)
	for _, id := range req.Agent.ToolIDs {
		if IsSandboxTool(id) {
			sandboxIDs = append(sandboxIDs, id)
		}
	}
	out := []MCPTool{sb}
	if len(sandboxIDs) > 0 {
		extra, err := buildTools(sandboxIDs, toolDeps{DB: r.DB, Obj: r.Obj, Logs: r.Logs, Sandbox: r.Sandbox})
		if err != nil {
			return nil, err
		}
		out = append(out, extra...)
	}
	return out, nil
}

func (r *RuntimeProvider) execSimplebase(ctx context.Context, req cloudagent.RunRequest, argv []string, stdin string) (string, error) {
	return r.ExecSimplebase(ctx, req, ToolCallIDFrom(ctx), argv, stdin)
}

// ExecSimplebase 供 run 级 MCP 执行端调用：argv 与 stdin 的校验、策略判定、
// 委托令牌与委托白名单全部复用同一实现，不存在第二条放行路径。
func (r *RuntimeProvider) ExecSimplebase(ctx context.Context, req cloudagent.RunRequest, callID string, argv []string, stdin string) (string, error) {
	rc, err := requireRun(ctx)
	if err != nil {
		rc, _ = hostContext(req.Context)
	}
	tr := r.trace()
	// rejected 记录被拒命令并返回统一的失败信封（planv6.0 v2 §5.3 打点）。
	rejected := func(code, msg string) (string, error) {
		tr.Meta("gocloudagent: cli rejected",
			zap.String("run_id", req.RunID),
			zap.String("cmd", argvSummary(argv)),
			zap.String("code", code),
		)
		return agentcore.ErrorEnvelope(code, msg), nil
	}
	// ACP 下工具参数一次到位（无增量拼接），gate 仅用于与 tool_call 事件的时序对齐。
	if callID != "" {
		r.gate.Wait(req.RunID, callID, time.Second)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// 模型常把「资源 + 子命令」写进 argv[0]（如 ["database list --limit", "20"]）：
	// 资源名不含空白，把首段按空白拆开即可，不影响 --statement 之类的取值参数。
	argv = splitLeadingCommand(argv)
	if code, msg := validateSkillArgv(argv, stdin); code != "" {
		return rejected(code, msg)
	}
	token := r.tokenFor(req.RunID)
	if token != "" {
		for _, a := range argv {
			if strings.Contains(a, token) {
				return rejected("token_in_argv", "argv 不能携带令牌")
			}
		}
	}
	skills := rc.Skills
	if !agentskills.AllowArgv(skills, argv) {
		return rejected(skillRejectionCode(skills, argv[0]), skillRejectionMessage(skills, argv[0]))
	}
	// 命令语义唯一事实来源是宿主的 CommandPolicy（sbcli + sqlguard）。
	// 策略缺失或分类失败时拒绝执行：不允许 writable / 确认 / headless 绕过。
	if r.Policy == nil {
		return rejected(commandPolicyUnavailable, "命令安全策略未配置")
	}
	decision, err := r.Policy.Classify(argv, stdin)
	if err != nil {
		return rejected(commandPolicyUnavailable, "命令安全策略不可用")
	}
	// planv6.0 v2 §3.4 第二层（命令拦截）：不可写助手只能执行只读命令。
	// 必须在确认之前拦截，否则用户会先看到一个对不可写助手弹出的确认框。
	if !req.Agent.Writable && !decision.ReadOnly {
		return rejected("write_not_allowed", writeNotAllowedMessage())
	}
	emit := rc.Emit
	if decision.Destructive {
		redacted := r.Policy.RedactArgv(argv)
		subject := rc.Principal.Actor()
		outcome, err := cloudagent.AwaitConfirmation(ctx, cloudagent.ConfirmationRequest{
			RunID: req.RunID, CallID: callID, Subject: subject, Name: "simplebase",
			Argv: redacted, Message: confirmMessage(redacted),
			Headless: req.Headless || rc.Headless, Timeout: r.confirmTimeout(),
			Waiter: r.Confirm, Emit: emit,
			OnRequested: func() {
				tr.Meta("gocloudagent: confirmation requested",
					zap.String("run_id", req.RunID),
					zap.String("call_id", callID),
					zap.String("cmd", argvSummary(argv)),
				)
				tr.Payload("gocloudagent: confirmation argv", "argv", argvRedacted(r.Policy, argv))
			},
			OnResolved: func(approved bool) {
				tr.Meta("gocloudagent: confirmation resolved",
					zap.String("run_id", req.RunID),
					zap.String("call_id", callID),
					zap.Bool("approved", approved),
				)
			},
		})
		if err != nil {
			return "", err
		}
		// 白名单：只有明确批准才执行；新增的 outcome 一律不执行（超时不能落到执行分支）。
		if code, msg := confirmationFailure(outcome); code != "" {
			return rejected(code, msg)
		}
	}
	return r.runSkillCLI(ctx, req, argv, stdin, token, callID, emit, tr, rejected)
}

// writeNotAllowedMessage 是只读运行执行写命令时的说明；不指向任何开关（助手写能力不再按配置区分）。
func writeNotAllowedMessage() string {
	return "本次运行为只读（定时任务或只读调用方），只能执行只读命令；写操作请在控制台或由有写权限的用户发起"
}

// confirmationFailure 把非批准的确认结论翻成失败信封；返回空 code 表示批准、可以执行。
// 这是白名单：以后新增的 outcome 默认落在这里，不会误执行破坏性命令。
func confirmationFailure(outcome cloudagent.ConfirmationOutcome) (code, msg string) {
	switch outcome {
	case cloudagent.ConfirmationUnavailable:
		return "confirmation_unavailable", "定时任务不能确认破坏性操作"
	case cloudagent.ConfirmationTimedOut:
		return "confirmation_timeout", "确认超时，命令未执行；需要执行请让用户重新发起"
	case cloudagent.ConfirmationApproved:
		return "", ""
	default:
		return "confirmation_denied", "已取消"
	}
}

// skillRejectionCode / skillRejectionMessage 把「模块未加载」与「命令名不存在」分开：
// 前者是 skill_not_loaded（该换助手），后者是 usage（改命令名即可）。模型据此一次自纠，
// 不再把写错的命令名当成「没加载」反复猜（fix-agent-skill-rejection-and-plan-output A3）。
func skillRejectionCode(skills []string, resource string) string {
	if module, known := agentskills.ModuleOf(resource); known && !slices.Contains(skills, module) {
		return "skill_not_loaded"
	}
	return "usage"
}

func skillRejectionMessage(skills []string, resource string) string {
	module, known := agentskills.ModuleOf(resource)
	switch {
	case known && len(skills) == 0:
		return fmt.Sprintf("当前助手未加载任何模块（命令 %s 属于 %s 模块）", resource, module)
	case known && !slices.Contains(skills, module):
		return fmt.Sprintf("当前助手未加载 %s 模块（命令 %s）；已加载模块：%s", module, resource, strings.Join(skills, ", "))
	case len(skills) == 0:
		return fmt.Sprintf("未知命令 %s；本助手未加载任何技能", resource)
	default:
		return fmt.Sprintf("未知命令 %s；本轮可用命令：%s", resource, strings.Join(agentskills.Commands(skills), ", "))
	}
}

// splitLeadingCommand 把 argv[0] 里的空白分开的资源 / 子命令拆成独立段（只拆首段，且不动以 - 开头的段）。
func splitLeadingCommand(argv []string) []string {
	if len(argv) == 0 || strings.ContainsAny(argv[0], " \t\n") == false || strings.HasPrefix(argv[0], "-") {
		return argv
	}
	parts := strings.Fields(argv[0])
	if len(parts) <= 1 {
		return argv
	}
	out := make([]string, 0, len(argv)+len(parts)-1)
	out = append(out, parts...)
	out = append(out, argv[1:]...)
	return out
}

// validateSkillArgv 做纯参数校验：长度、令牌字面量、stdin 上限、--file 必须是 -。
// 返回空 code 表示通过。
func validateSkillArgv(argv []string, stdin string) (code, msg string) {
	if len(argv) == 0 || len(argv) > 64 {
		return "usage", "argv 必须是 1 到 64 段"
	}
	var total int
	for _, a := range argv {
		if len(a) > 32<<10 {
			return "usage", "单个参数过长"
		}
		total += len(a)
		if strings.Contains(a, "SIMPLEBASE_TOKEN") {
			return "token_in_argv", "argv 不能携带令牌"
		}
	}
	if total > 256<<10 {
		return "usage", "参数合计过长"
	}
	// planv6.0 D3：stdin 上限 256KiB；文件内容一律内联，宿主机文件不可读。
	if len(stdin) > stdinMaxBytes {
		return "usage", "stdin 超过 256KiB 上限"
	}
	// --file / --init-sql 的值必须是 "-"（stdin）；其他路径一律拒绝。
	for _, name := range []string{"file", "init-sql"} {
		if v, ok := ArgvFlag(argv, name); ok && v != "-" {
			return "file_not_allowed", "助手模式不能读取宿主机文件，请用 --file - 并把内容放入 stdin"
		}
	}
	return "", ""
}

// runSkillCLI 执行已通过校验与确认的命令，并把退出码翻成给模型的文本。
func (r *RuntimeProvider) runSkillCLI(ctx context.Context, req cloudagent.RunRequest, argv []string, stdin, token, callID string,
	emit func(cloudagent.Event), tr cloudagent.Tracer, rejected func(code, msg string) (string, error)) (string, error) {
	rc, err := hostContext(req.Context)
	if err != nil {
		return rejected("cli_not_configured", "CLI 未配置")
	}
	if emit != nil {
		emit(cloudagent.Event{Type: "tool_start", CallID: callID, Name: "simplebase"})
	}
	if r.APIBaseURL == "" || r.Issuer == nil {
		return rejected("cli_not_configured", "CLI 未配置")
	}
	if token == "" {
		return rejected("cli_not_configured", "委托令牌未签发")
	}
	runner := r.CLI
	if runner == nil {
		runner = SubprocessCLI{Path: r.CLIPath}
	}
	timeout := 60 * time.Second
	joined := strings.Join(argv, " ")
	if strings.Contains(joined, "function test") || (len(argv) >= 2 && argv[0] == "function" && argv[1] == "test") {
		timeout = 120 * time.Second
	}
	started := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stdout, stderr, code, err := runner.Run(runCtx, argv, []string{
		"SIMPLEBASE_URL=" + strings.TrimRight(r.APIBaseURL, "/"),
		"SIMPLEBASE_TOKEN=" + token,
		"SIMPLEBASE_PROJECT_ID=" + rc.ProjectID,
		"SIMPLEBASE_OUTPUT=json",
		"SIMPLEBASE_AGENT_RUN=1",
		"PATH=/usr/bin:/bin",
	}, stdin)
	// 只记命令摘要、耗时与退出码；不记环境变量、stdin 与令牌。
	tr.Meta("gocloudagent: cli executed",
		zap.String("run_id", req.RunID),
		zap.String("cmd", argvSummary(argv)),
		zap.Int64("duration_ms", time.Since(started).Milliseconds()),
		zap.Int("exit_code", code),
		zap.String("stdout", cloudagent.HashSummary(stdout)),
		zap.String("stderr", cloudagent.HashSummary(stderr)),
	)
	tr.Payload("gocloudagent: cli stdout", "stdout", stdout)
	tr.Payload("gocloudagent: cli stderr", "stderr", stderr)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return agentcore.ErrorEnvelope("cli_timeout", "命令超时"), nil
	}
	if err != nil {
		return agentcore.ErrorEnvelope("cli_failed", "无法启动 CLI"), nil
	}
	switch code {
	case 0:
		return strings.TrimSpace(stdout), nil
	case 2:
		if strings.TrimSpace(stderr) != "" {
			return strings.TrimSpace(stderr), nil
		}
		return agentcore.ErrorEnvelope("api_error", "API 调用失败"), nil
	case 4:
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = agentcore.ErrorEnvelope("config_missing", "CLI 配置无效")
		}
		return msg, nil
	default:
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = agentcore.ErrorEnvelope("usage", "命令用法错误")
		}
		return msg, nil
	}
}

// stripWritePermissions 移除写类权限，供不可写助手的委托令牌使用。
//
// 必须复制权限集合：宿主侧的委托签发会遍历它写进 claims，直接改原 map
// 会污染调用方身份（例如同一 principal 的后续可写请求）。
func stripWritePermissions(p auth.Principal) auth.Principal {
	if len(p.Permissions) == 0 {
		return p
	}
	out := make(map[auth.Permission]struct{}, len(p.Permissions))
	for perm := range p.Permissions {
		switch perm {
		case auth.DatabaseWrite, auth.DatabaseAdmin:
			continue
		default:
			out[perm] = struct{}{}
		}
	}
	p.Permissions = out
	return p
}

func confirmMessage(argv []string) string {
	return "将执行破坏性命令：" + strings.Join(argv, " ")
}

func argvSummary(argv []string) string {
	if len(argv) < 2 {
		return strings.Join(argv, " ")
	}
	return argv[0] + " " + argv[1]
}

func argvRedacted(policy CommandClassifier, argv []string) string {
	if policy == nil {
		return argvSummary(argv)
	}
	return strings.Join(policy.RedactArgv(argv), " ")
}
