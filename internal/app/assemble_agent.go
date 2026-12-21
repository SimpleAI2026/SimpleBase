// 文件说明：云 Agent 装配阶段：LLM 服务、实例 provider、cloudagent Runtime（原 app.go 拆出）
package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/api"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/config"
	"github.com/linkxzhou/SimpleBase/internal/dbbridge"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
	"github.com/linkxzhou/SimpleBase/internal/usage"
	"go.uber.org/zap"
)

// assembleLLMService 装配 LLM Gateway 服务。resolver 链优先级：
// 项目动态凭据（sys_llm_settings）→ catalog CredentialRef → 实例 YAML
// 供应商回退。仅读取已装配的 a.catalog / a.systemStore / a.usageSvc /
// a.logger，不重新创建任何依赖。
func (a *App) assembleLLMService(cfg config.Config) llmgateway.Service {
	// 设置页把模型连接（API Key / Base URL）写进 sys_llm_settings。每次请求现读该行，
	// 保存后无需重启。catalog CredentialRef 与 YAML 实例供应商仅作回退。
	var resolver llmgateway.ProviderResolver = llmgateway.NewCatalogResolver(a.catalog, nil)
	resolver = llmgateway.NewFirstUsableResolver(
		llmgateway.NewProjectCredResolver(llmgateway.NewSystemCredSource(a.systemStore)),
		resolver,
	)
	if inst := instanceLLMProviders(cfg.LLM.Providers); len(inst) > 0 {
		resolver = llmgateway.NewFallbackResolver(resolver, inst)
	}
	// trace recorder 从 ctx 解 request_id 后缓冲进 sys_llm_traces（planv6.5）。
	return llmgateway.NewService(resolver, usage.NewLLMRecorder(a.usageSvc), newLLMTraceRecorder(a.systemStore), a.logger)
}

// cloudAgentRuntime 装配云 Agent 运行时；沙盒按配置注入（cloud-agent-sandbox-plan §3.1）。
// confirms 是工具审批的进程内等待表（app 先构造），这里直接写进运行时与宿主 Provider——
// router 不再在构造期回写共享运行时（internal-ddd-hexagonal-implementation-plan P3）。
func (a *App) cloudAgentRuntime(confirms *agentrun.ConfirmHub, questions *agentrun.QuestionHub) *cloudagent.Runtime {
	if a.systemStore == nil {
		return nil
	}
	cliPath := strings.TrimSpace(a.cfg.Agent.CLIPath)
	if cliPath == "" {
		if exe, err := os.Executable(); err == nil {
			cliPath = exe
		}
	}
	if a.cfg.Agent.SkillsCLI && a.logger != nil {
		if failure := agentcore.ValidateExecutable(cliPath); failure != "" {
			a.logger.Warn("cloud agent CLI unavailable", zap.String("reason", failure))
		} else {
			a.logger.Info("cloud agent CLI ready", zap.String("path", cliPath))
		}
	}
	reg := auth.NewDelegationRegistry()
	a.delegations = reg
	provider := &agentbridge.RuntimeProvider{
		DB:              agentbridge.NewCloudAgentDB(a.catalog, dbbridge.RegistryFrom(a.registry)),
		Obj:             agentbridge.NewCloudAgentObj(a.fileStore, a.systemStore),
		Logs:            agentbridge.NewLogAccess(a.systemStore),
		Settings:        a.settingsAccess(),
		SkillsCLI:       a.cfg.Agent.SkillsCLI,
		CLIPath:         cliPath,
		CLI:             agentbridge.SubprocessCLI{Path: cliPath},
		APIBaseURL:      loopbackBase(a.cfg.HTTP.Address),
		ConfirmTimeout:  a.cfg.Agent.EffectiveConfirmTimeout(),
		QuestionTimeout: a.cfg.Agent.EffectiveQuestionTimeout(),
		DelegationTTL:   a.cfg.Agent.EffectiveDelegationTTL(),
		Issuer:          agentbridge.NewDelegationIssuer(a.cfg.Auth.APIKeyHashSecret, reg),
		Policy:          agentbridge.NewCommandPolicy(),
		LLMMode:         a.cfg.Agent.ACP.EffectiveLLMMode(),
		Logger:          a.logger,
		TraceLog:        a.cfg.Agent.TraceLog,
		Confirm:         confirms,
	}
	if questions != nil {
		provider.Questions = questions
	}
	if a.sandboxMgr != nil && a.sandboxMgr.Available() {
		provider.Sandbox = &sandboxAdapter{m: a.sandboxMgr}
	}
	// MCP（planv6.2 §6-4）：默认关闭；关闭时不装配连接器，
	// Agent 保存 mcp: 引用会被 api 层拒绝，run 也不会注入外部 MCP。
	// 内置 MCP（planv6.7 §3.6）开启时也要装配：云助手经 run 级 MCP 端点使用它。
	if a.cfg.Agent.MCP.Enabled || a.cfg.Agent.MCP.Builtin {
		a.mcpConnector = agentbridge.NewMCPConnector(a.systemStore, agentbridge.MCPOptions{
			AllowHTTP:       a.cfg.Agent.MCP.AllowHTTP,
			DisableExternal: !a.cfg.Agent.MCP.Enabled,
		})
		a.mcpPolicy = agentbridge.NewMCPPolicy(a.systemStore)
		provider.MCP = a.mcpConnector
	}
	acpCfg := a.cfg.Agent.ACP
	workspaceRoot := agentWorkspaceRoot(acpCfg.WorkspaceRoot, a.cfg.Storage.DataDir)
	rt := &cloudagent.Runtime{
		Provider:      provider,
		RunTimeout:    a.cfg.LLM.EffectiveAgentRunTimeout(),
		RunTimeoutMax: a.cfg.LLM.EffectiveAgentRunTimeoutMax(),
		Logger:        a.logger,
		TraceLog:      a.cfg.Agent.TraceLog,
		Options: cloudagent.RunOptions{
			Command:          acpCfg.EffectiveCommand(),
			CodexPath:        acpCfg.EffectiveCodexPath(),
			HandshakeTimeout: acpCfg.EffectiveHandshakeTimeout(),
			CloseGrace:       acpCfg.EffectiveCloseGrace(),
			SandboxMode:      acpCfg.EffectiveSandboxMode(),
			WorkspaceRoot:    workspaceRoot,
			QuestionTimeout:  a.cfg.Agent.EffectiveQuestionTimeout(),
		},
	}
	if questions != nil {
		rt.Questions = questions
	}
	if a.agentExecutor != nil {
		rt.Executor = a.agentExecutor
	}
	if !acpCfg.Enabled || a.agentExecutor != nil {
		return rt
	}
	// 启动探活：ACP 二进制缺失只告警并把能力标记为不可用，服务照常启动。
	if ok, reason := rt.Capabilities(); !ok {
		a.logger.Warn("cloud agent ACP runtime unavailable", zap.String("reason", reason))
	}
	return rt
}

// agentWorkspaceRoot 把空的 workspace_root 落到 <storage.data_dir>/agent-runs，
// 与配置示例和 docs/ops/acp-runtime.md 的约定一致；显式配置优先。
func agentWorkspaceRoot(configured, dataDir string) string {
	if v := strings.TrimSpace(configured); v != "" {
		return v
	}
	if v := strings.TrimSpace(dataDir); v != "" {
		return filepath.Join(v, "agent-runs")
	}
	return ""
}

// mcpAttachers 返回可注入内置 MCP 的宿主组件（未装配时返回 nil）。
func (a *App) mcpAttachers() []api.BuiltinMCPAttacher {
	var out []api.BuiltinMCPAttacher
	if a.mcpConnector != nil {
		out = append(out, a.mcpConnector)
	}
	if a.mcpPolicy != nil {
		out = append(out, a.mcpPolicy)
	}
	return out
}

// assembleAgentRun 构造 Agent 协作应用服务：固定助手会话的 run、协作群轮次、群定时、审批与事件环。
// 仓储经窄端口注入（*systemdb.Store 隐式满足）；配额 / 审计端口仅在对应服务存在时注入。
// SetAgentExecutor 注入测试用执行器（仅测试装配调用；生产不设置，走真实 ACP）。
func (a *App) SetAgentExecutor(exec cloudagent.Executor) {
	a.agentExecutor = exec
	if a.runtime != nil {
		a.runtime.Executor = exec
	}
}

func (a *App) assembleAgentRun(runtime *cloudagent.Runtime, confirms *agentrun.ConfirmHub, questions *agentrun.QuestionHub) *agentrun.Service {
	ports := agentrun.FromStore(a.systemStore)
	if a.usageSvc != nil {
		ports.Quota = a.usageSvc
		ports.Usage = a.usageSvc
	}
	if a.systemStore != nil {
		ports.Traces = a.systemStore
	}
	if a.auditSvc != nil {
		ports.Audit = a.auditSvc
	}
	// 可用性口径：ACP 运行时开启（或注入了测试执行器）且网关服务在位。
	// 配置下发与执行内核解耦：acp.enabled=false 时 run 直接报 acp_unavailable。
	llmConfigured := a.llmSvc != nil && (a.cfg.Agent.ACP.Enabled || a.agentExecutor != nil)
	return agentrun.NewService(agentrun.Config{
		SkillsCLI:      a.cfg.Agent.SkillsCLI,
		Sandbox:        a.sandboxMgr != nil && a.sandboxMgr.Available(),
		LLMConfigured:  llmConfigured,
		MCPConfigured:  a.mcpConnector != nil,
		ACPEnabled:     a.cfg.Agent.ACP.Enabled,
		ConfirmTimeout: a.cfg.Agent.EffectiveConfirmTimeout(),
		Questions:      questions,
		PlannerLLM:     agentbridge.NewCloudAgentLLM(a.llmSvc),

		MaxConcurrentDefault: a.cfg.Agent.ACP.EffectiveMaxConcurrentDefault(),
		QueueTimeout:         a.cfg.Agent.ACP.EffectiveQueueTimeout(),
	}, ports, runtime, confirms)
}

func instanceLLMProviders(in map[string]config.ProviderConfig) map[string]llmgateway.InstanceProvider {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]llmgateway.InstanceProvider, len(in))
	for name, p := range in {
		out[name] = llmgateway.InstanceProvider{
			APIKey:        p.APIKey,
			BaseURL:       p.BaseURL,
			DefaultModel:  p.DefaultModel,
			AllowedModels: p.AllowedModels,
			Timeout:       p.Timeout,
		}
	}
	return out
}

// settingsAccess 构造项目模型设置读取器，并以实例级 LLM 供应商（.env）作兜底。
func (a *App) settingsAccess() *agentbridge.SettingsAccess {
	sa := agentbridge.NewSettingsAccess(a.systemStore)
	names := make([]string, 0, len(a.cfg.LLM.Providers))
	for n, p := range a.cfg.LLM.Providers {
		if strings.TrimSpace(p.APIKey) != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return sa
	}
	sort.Strings(names)
	pick := names[0]
	for _, n := range names {
		if n == "openai" {
			pick = n
		}
	}
	p := a.cfg.LLM.Providers[pick]
	return sa.WithInstanceDefault(p.DefaultModel, p.BaseURL, p.APIKey)
}
