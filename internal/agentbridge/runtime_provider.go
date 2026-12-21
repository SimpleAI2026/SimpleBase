// 文件说明：runtime_provider.go — RuntimeProvider：把 SimpleBase 的资源与策略适配成一次 ACP run 的准备结果
//
// 用法
//
//	p := &RuntimeProvider{Settings: settings, DB: db, ...}
//	prep, err := p.Prepare(ctx, req, emit)   // cloudagent.Runtime 调用
//
// 调用架构
//
//	[上游] internal/agentrun（经 cloudagent.Runtime）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/runtime_provider.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent（RunPreparation）、internal/systemdb（经窄接口）
//	[同包] modelendpoint.go, mcp.go, prompt.go, principal.go, skilltool.go, tools.go
//
// 主要符号
//
//	type RuntimeProvider struct{…}
//	(p *RuntimeProvider) Prepare(ctx, req, emit) (cloudagent.RunPreparation, error)
//	(p *RuntimeProvider) mcpServers(ctx, req, rc) ([]cloudagent.MCPServer, error)
//	(p *RuntimeProvider) gatewayBaseURL(projectID) string
//	(p *RuntimeProvider) buildInstruction(ctx, req, rc) string
//	(p *RuntimeProvider) buildSnapshot(ctx, req, rc) string
//
// 出口与工具的分工：
//   - 模型凭据只从项目模型设置解析（/console/models 同源），只进子进程环境；
//   - 宿主工具不再装进进程内 Agent，改由 run 级 MCP 端点（mcptool.go）暴露，
//     因此本文件只负责把「怎么连」告诉 ACP（MCPServers）。

package agentbridge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	agentskills "github.com/linkxzhou/SimpleBase/internal/agentbridge/agentskills"
)

// RuntimeProvider adapts SimpleBase resources to the generic agent runtime.
type RuntimeProvider struct {
	DB       DatabaseAccess
	Obj      ObjectAccess
	Logs     LogReader
	Settings SettingsReader
	Sandbox  Sandbox

	SkillsCLI       bool
	CLI             CLIRunner
	CLIPath         string
	APIBaseURL      string
	Issuer          DelegationTokens
	Confirm         cloudagent.ConfirmationWaiter
	ConfirmTimeout  time.Duration
	Questions       cloudagent.QuestionWaiter
	QuestionTimeout time.Duration
	DelegationTTL   time.Duration
	Policy          CommandClassifier
	Logger          cloudagent.Logger
	TraceLog        bool
	// LLMMode 是 agent.acp.llm_mode：auto / direct / gateway。
	LLMMode string
	// MCP 是外部 MCP 连接器（可为空）。
	MCP *MCPConnector

	mu     sync.Mutex
	tokens map[string]string
	gate   agentcore.ToolCallGate
}

// Prepare 解析本轮模型出口、注入 MCP Server 与密钥环境。
func (p *RuntimeProvider) Prepare(ctx context.Context, req cloudagent.RunRequest, emit func(cloudagent.Event)) (cloudagent.RunPreparation, error) {
	rc, err := hostContext(req.Context)
	prep := cloudagent.RunPreparation{ModelScope: rc.ProjectID, Cleanup: func() {}}
	if err != nil {
		return prep, err
	}
	prep.Headless = req.Headless
	prep.Questions = p.Questions
	prep.QuestionTimeout = p.questionTimeout()
	prep.Guardrails = rc.Guardrails

	// 委托令牌先行：gateway 模式的模型出口要用它当 bearer（宿主 /v1/responses
	// 只认委托令牌，供应商 key 是上游凭据，不能被当成身份）。
	// 助手可写时按 principal 签发；只读助手先剥离写权限（fail-closed）。
	token := ""
	if p.Issuer != nil {
		principal := EffectivePrincipal(rc.IdentityMode, req.Agent.Writable, rc.Principal)
		issued, issErr := p.Issuer.Issue(principal, rc.ProjectID, req.RunID, p.delegationTTL())
		if issErr != nil {
			return prep, issErr
		}
		token = issued
		p.rememberToken(req.RunID, token)
	}

	var cleanups []func()
	prep.Cleanup = func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}
	if p.Issuer != nil {
		cleanups = append(cleanups,
			func() { p.forgetToken(req.RunID) },
			func() { p.Issuer.RevokeRun(req.RunID) },
		)
	}

	endpoint, err := ResolveModelEndpoint(ctx, p.Settings, ModelEndpointInput{
		ProjectID:      rc.ProjectID,
		AgentModel:     req.Agent.ModelOverride,
		Mode:           p.LLMMode,
		GatewayBaseURL: p.gatewayBaseURL(rc.ProjectID),
		GatewayBearer:  token,
	})
	if err != nil {
		if errors.Is(err, ErrLLMNotConfigured) {
			return prep, &cloudagent.RunError{Code: "llm_not_configured", Message: "项目模型未配置，请先在模型设置里填写"}
		}
		return prep, err
	}
	prep.Endpoint = endpoint.ToCloudEndpoint()
	prep.Model = endpoint.Model
	prep.SecretEnv = endpoint.SecretEnv()
	prep.ModelEnv = []string{"OPENAI_BASE_URL=" + endpoint.BaseURL}
	prep.Instruction = p.buildInstruction(ctx, req, rc)
	prep.MCPServers = p.mcpServers(ctx, req, rc)
	prep.OnToolCall = func(callID string) { p.gate.Release(req.RunID, callID) }
	cleanups = append(cleanups, func() { p.gate.DropRun(req.RunID) })
	prep.SandboxMode = "workspace-write"
	return prep, nil
}

// mcpServers 返回本轮注入的 MCP Server：内置 + run 级 + 外部。
func (p *RuntimeProvider) mcpServers(ctx context.Context, req cloudagent.RunRequest, rc RunContext) []cloudagent.MCPServer {
	token := p.tokenFor(req.RunID)
	headers := []cloudagent.HTTPHeader{}
	if token != "" {
		headers = append(headers, cloudagent.HTTPHeader{Name: "Authorization", Value: "Bearer " + token})
	}
	servers := []cloudagent.MCPServer{}
	base := strings.TrimRight(strings.TrimSpace(p.APIBaseURL), "/")
	if base == "" {
		return servers
	}
	projectURL := fmt.Sprintf("%s/v1/projects/%s", base, rc.ProjectID)
	servers = append(servers,
		cloudagent.MCPServer{Type: "http", Name: "simplebase", URL: projectURL + "/mcp", Headers: headers},
		cloudagent.MCPServer{Type: "http", Name: "runtime", URL: projectURL + "/agent-runs/" + req.RunID + "/mcp", Headers: headers},
	)
	// 外部 MCP 仅在助手显式引用时装配；SSRF 守卫与策略判定仍在宿主侧。
	for _, id := range req.Agent.ToolIDs {
		if !strings.HasPrefix(id, "mcp:") || p.MCP == nil {
			continue
		}
		if srv, ok := p.MCP.ServerSpec(ctx, rc.ProjectID, strings.TrimPrefix(id, "mcp:")); ok {
			servers = append(servers, srv)
		}
	}
	return servers
}

// gatewayBaseURL 构造本实例的 /v1 根地址（gateway 模式用）。
func (p *RuntimeProvider) gatewayBaseURL(projectID string) string {
	base := strings.TrimRight(strings.TrimSpace(p.APIBaseURL), "/")
	if base == "" || projectID == "" {
		return ""
	}
	return fmt.Sprintf("%s/v1/projects/%s/v1", base, projectID)
}

func (p *RuntimeProvider) buildInstruction(ctx context.Context, req cloudagent.RunRequest, rc RunContext) string {
	moduleTemplate := moduleTemplate(req.Agent.Module)
	parts := PromptParts{
		ModuleTemplate: moduleTemplate,
		AgentPrompt:    req.Agent.SystemPrompt,
		ProjectEnv: fmt.Sprintf("Project env:\n- project_id: %s\n- agent: %s (%s)\n- module: %s",
			rc.ProjectID, req.Agent.Name, req.Agent.ID, req.Agent.Module),
		Snapshot: p.buildSnapshot(ctx, req, rc),
		// 只在白名单语言下生效；cron / headless 没有调用方，rc.Locale 为空。
		ReplyLanguage: rc.Locale,
	}
	if p.SkillsCLI {
		parts.SkillsCLI = true
		parts.Writable = req.Agent.Writable
		parts.SkillText = agentskills.Prompt(rc.Skills)
		if len(rc.Skills) > 0 {
			parts.ProjectEnv += "\n- skills: " + strings.Join(rc.Skills, ",")
		}
		if !slices.Contains(rc.Skills, ModuleDatabase) && req.Agent.Module != ModuleDatabase {
			parts.Snapshot = ""
		}
	}
	return AssembleInstruction(parts)
}

func (p *RuntimeProvider) buildSnapshot(ctx context.Context, req cloudagent.RunRequest, rc RunContext) string {
	var b strings.Builder
	b.WriteString("Readonly snapshot (truncated, no secrets):\n")
	switch req.Agent.Module {
	case ModuleDatabase:
		if p.DB == nil {
			b.WriteString("- databases: unavailable\n")
			break
		}
		list, err := p.DB.ListDatabases(ctx, rc.Principal, rc.ProjectID)
		if err != nil {
			b.WriteString("- databases: " + err.Error() + "\n")
			break
		}
		fmt.Fprintf(&b, "- databases (%d):\n", len(list))
		for i, database := range list {
			if i >= 20 {
				b.WriteString("  …\n")
				break
			}
			fmt.Fprintf(&b, "  - %s %s status=%s\n", database.Name, database.ID, database.Status)
		}
	case ModuleS3:
		if p.Obj == nil {
			b.WriteString("- objects: unavailable\n")
			break
		}
		list, err := p.Obj.ListObjects(ctx, rc.ProjectID, "", 20)
		if err != nil {
			b.WriteString("- objects: " + err.Error() + "\n")
			break
		}
		fmt.Fprintf(&b, "- objects (%d shown):\n", len(list))
		for _, object := range list {
			fmt.Fprintf(&b, "  - %s size=%d\n", object.Key, object.Size)
		}
	case ModuleLogs:
		if p.Logs == nil {
			b.WriteString("- logs: unavailable\n")
			break
		}
		if stats, err := p.Logs.LevelStats(ctx, rc.ProjectID); err == nil {
			b.WriteString("- log levels: ")
			for i, stat := range stats {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(&b, "%s=%d", stat.Level, stat.Count)
			}
			b.WriteString("\n")
		}
	default:
		b.WriteString("- no module snapshot\n")
	}
	return b.String()
}

func (p *RuntimeProvider) trace() cloudagent.Tracer {
	return cloudagent.NewTracer(p.Logger, p.TraceLog)
}

func (p *RuntimeProvider) confirmTimeout() time.Duration {
	if p.ConfirmTimeout > 0 {
		return p.ConfirmTimeout
	}
	return 2 * time.Minute
}

func (p *RuntimeProvider) questionTimeout() time.Duration {
	if p.QuestionTimeout > 0 {
		return p.QuestionTimeout
	}
	return cloudagent.DefaultQuestionTimeout
}

func (p *RuntimeProvider) delegationTTL() time.Duration {
	if p.DelegationTTL > 0 {
		return p.DelegationTTL
	}
	return 15 * time.Minute
}

func (p *RuntimeProvider) rememberToken(runID, token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tokens == nil {
		p.tokens = map[string]string{}
	}
	p.tokens[runID] = token
}

func (p *RuntimeProvider) forgetToken(runID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.tokens, runID)
}

func (p *RuntimeProvider) tokenFor(runID string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tokens[runID]
}
