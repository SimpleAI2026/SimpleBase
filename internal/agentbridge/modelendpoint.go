// 文件说明：modelendpoint.go — 把项目模型设置解析成 ACP 运行时的模型出口（direct / gateway）
//
// 用法
//
//	ep, err := ResolveModelEndpoint(ctx, reader, projectID, agentModel, mode, gatewayBaseURL, runID)
//	// ep.Mode / BaseURL / Model / EnvKey / APIKey 交给 cloudagent.RunPreparation
//
// 调用架构
//
//	[上游] internal/agentbridge/runtime_provider.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/modelendpoint.go
//	         │ 依赖
//	         ▼
//	[下游] internal/systemdb（经 SettingsReader 窄接口）
//	[同包] ports.go, store.go
//
// 主要符号
//
//	const ACPModeAuto / ACPModeDirect / ACPModeGateway
//	type ModelEndpoint struct{…}
//	func ResolveModelEndpoint(ctx, reader, in) (ModelEndpoint, error)
//	func providerSupportsResponses(provider string) bool
//
// 能力分流：Codex 只讲 Responses API。供应商原生支持 Responses 时直连其 base_url；
// 只支持 Chat Completions 的供应商改走本实例 /v1/responses 翻译（仍用同一项目 key）。
// 未登记供应商按 gateway 处理（保守：宁可多一次翻译，也不因误判 direct 直接跑不起来）。

package agentbridge

import (
	"context"
	"errors"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

// ACP 模型出口模式（与 config.agent.acp.llm_mode 同值域）。
const (
	ACPModeAuto    = "auto"
	ACPModeDirect  = "direct"
	ACPModeGateway = "gateway"
)

// ErrLLMNotConfigured 表示项目未配置模型或密钥。
var ErrLLMNotConfigured = errors.New("agentbridge: project llm not configured")

// ModelEndpointInput 是解析入参。
type ModelEndpointInput struct {
	ProjectID string
	// AgentModel 是助手的 ModelOverride；空则取项目 default_model。
	AgentModel string
	// Mode 是 agent.acp.llm_mode：auto / direct / gateway。
	Mode string
	// GatewayBaseURL 是本实例的 /v1 根地址（如 http://127.0.0.1:8080/v1/projects/<pid>/v1）。
	GatewayBaseURL string
	// GatewayBearer 是本 run 的委托令牌：gateway 模式的 bearer 只能用它。
	// 宿主 /v1/* 走统一认证，供应商 key 不是身份（会被 401 拒绝）。
	GatewayBearer string
}

// ModelEndpoint 是一次 run 的模型出口。
type ModelEndpoint struct {
	Mode     string
	BaseURL  string
	Model    string
	EnvKey   string
	Provider string
	// APIKey 只用于注入子进程环境，调用方不得落库、落日志或回传 API。
	APIKey string
	// WireAPI 固定为 responses（Codex 只支持该协议）。
	WireAPI string
}

// responsesProviders 是已知原生支持 Responses API 的供应商。
//
// 名单刻意保守：只在确认支持时登记；其余一律 gateway，避免把 chat-only 供应商
// 误判成 direct 后 run 立即失败（错误码 llm_provider_incompatible）。
var responsesProviders = map[string]bool{
	"openai":        true,
	"azure_openai":  true,
	"azure":         true,
	"openrouter":    true,
	"custom_openai": true,
}

// providerSupportsResponses 报告供应商是否原生支持 Responses API。
func providerSupportsResponses(provider string) bool {
	return responsesProviders[strings.ToLower(strings.TrimSpace(provider))]
}

// ResolveModelEndpoint 解析本轮模型出口。
func ResolveModelEndpoint(ctx context.Context, reader SettingsReader, in ModelEndpointInput) (ModelEndpoint, error) {
	if reader == nil {
		return ModelEndpoint{}, ErrLLMNotConfigured
	}
	settings, err := reader.LLMSettings(ctx, in.ProjectID)
	if err != nil {
		return ModelEndpoint{}, err
	}
	model := strings.TrimSpace(in.AgentModel)
	if model == "" {
		model = strings.TrimSpace(settings.DefaultModel)
	}
	if model == "" || strings.TrimSpace(settings.APIKey) == "" {
		return ModelEndpoint{}, ErrLLMNotConfigured
	}
	provider := strings.ToLower(strings.TrimSpace(settings.DefaultProvider))
	mode := normalizeACPMode(in.Mode)
	direct := false
	switch mode {
	case ACPModeDirect:
		direct = true
	case ACPModeGateway:
		direct = false
	default: // auto
		direct = providerSupportsResponses(provider)
	}
	endpoint := ModelEndpoint{
		Model:    model,
		Provider: provider,
		APIKey:   settings.APIKey,
		EnvKey:   "OPENAI_API_KEY",
		WireAPI:  "responses",
	}
	if direct {
		if strings.TrimSpace(settings.BaseURL) == "" {
			// 直连必须有供应商 base_url；缺失时退回网关（网关用同一 key，绝不丢凭据）。
			direct = false
		} else {
			endpoint.Mode = ACPModeDirect
			endpoint.BaseURL = strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
		}
	}
	if !direct {
		if strings.TrimSpace(in.GatewayBaseURL) == "" {
			return ModelEndpoint{}, errors.New("agentbridge: gateway base url is required for gateway mode")
		}
		endpoint.BaseURL = strings.TrimRight(in.GatewayBaseURL, "/")
		endpoint.Mode = ACPModeGateway
		// gateway 模式的 bearer 必须是本 run 的委托令牌：宿主 /v1/* 走统一认证，
		// 供应商 key 只能当上游凭据（被当身份会被 401 拒绝）。
		// 入参不带令牌时保留项目 key —— 仅供端点解析的单元测试与只读工具使用，
		// 真实 run 由 runtime_provider 先行签发令牌再传进来。
		if bearer := strings.TrimSpace(in.GatewayBearer); bearer != "" {
			endpoint.APIKey = bearer
		}
	}
	return endpoint, nil
}

// normalizeACPMode 归一出口模式，未知值按 auto。
func normalizeACPMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ACPModeDirect:
		return ACPModeDirect
	case ACPModeGateway:
		return ACPModeGateway
	default:
		return ACPModeAuto
	}
}

// ToCloudEndpoint 转成 cloudagent 的出口描述。
func (e ModelEndpoint) ToCloudEndpoint() cloudagent.ModelEndpoint {
	return cloudagent.ModelEndpoint{
		Mode:      e.Mode,
		BaseURL:   e.BaseURL,
		Model:     e.Model,
		EnvKey:    e.EnvKey,
		Provider:  e.Provider,
		Framework: "codex-acp",
	}
}

// SecretEnv 返回只注入子进程环境的密钥条目。
func (e ModelEndpoint) SecretEnv() []string {
	if e.APIKey == "" {
		return nil
	}
	return []string{e.EnvKey + "=" + e.APIKey}
}
