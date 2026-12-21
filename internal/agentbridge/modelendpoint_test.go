// 文件说明：modelendpoint_test.go — 模型出口分流矩阵与密钥契约测试
//
// 用法
//
//	go test ./internal/agentbridge -run 'TestResolveModelEndpoint|TestModelEndpointSecretContract'
//
// 调用架构
//
//	[本文件] internal/agentbridge/modelendpoint_test.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent
//	[同包] modelendpoint.go, ports.go
//
// 主要符号
//
//	type stubSettings struct{…}
//	TestResolveModelEndpointMatrix
//	TestResolveModelEndpointRequiresCredentials
//	TestModelEndpointSecretContract

package agentbridge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

type stubSettings struct {
	settings LLMSettings
	err      error
}

func (s stubSettings) LLMSettings(context.Context, string) (LLMSettings, error) {
	return s.settings, s.err
}

const testAPIKey = "sk-test-do-not-leak"

// 端点分流矩阵：auto 按供应商能力，direct / gateway 显式覆盖。
func TestResolveModelEndpointMatrix(t *testing.T) {
	const gateway = "http://127.0.0.1:8080/v1/projects/p1/v1"
	cases := []struct {
		name     string
		mode     string
		provider string
		baseURL  string
		wantMode string
		wantURL  string
	}{
		{name: "auto + openai → direct", mode: ACPModeAuto, provider: "openai", baseURL: "https://api.openai.com/v1/", wantMode: ACPModeDirect, wantURL: "https://api.openai.com/v1"},
		{name: "auto + deepseek → gateway", mode: ACPModeAuto, provider: "deepseek", baseURL: "https://api.deepseek.com/v1", wantMode: ACPModeGateway, wantURL: gateway},
		{name: "auto + 未登记供应商 → gateway", mode: ACPModeAuto, provider: "unknown", baseURL: "https://x.example/v1", wantMode: ACPModeGateway, wantURL: gateway},
		{name: "direct 强制直连", mode: ACPModeDirect, provider: "deepseek", baseURL: "https://api.deepseek.com/v1", wantMode: ACPModeDirect, wantURL: "https://api.deepseek.com/v1"},
		{name: "gateway 强制网关", mode: ACPModeGateway, provider: "openai", baseURL: "https://api.openai.com/v1", wantMode: ACPModeGateway, wantURL: gateway},
		{name: "direct 缺 base_url → 退回网关", mode: ACPModeDirect, provider: "openai", baseURL: "", wantMode: ACPModeGateway, wantURL: gateway},
		{name: "未知模式按 auto", mode: "nope", provider: "openai", baseURL: "https://api.openai.com/v1", wantMode: ACPModeDirect, wantURL: "https://api.openai.com/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep, err := ResolveModelEndpoint(context.Background(), stubSettings{settings: LLMSettings{
				ProjectID: "p1", DefaultProvider: tc.provider, DefaultModel: "m1", BaseURL: tc.baseURL, APIKey: testAPIKey,
			}}, ModelEndpointInput{ProjectID: "p1", Mode: tc.mode, GatewayBaseURL: gateway})
			if err != nil {
				t.Fatalf("ResolveModelEndpoint: %v", err)
			}
			if ep.Mode != tc.wantMode || ep.BaseURL != tc.wantURL {
				t.Fatalf("mode=%q url=%q, want %q / %q", ep.Mode, ep.BaseURL, tc.wantMode, tc.wantURL)
			}
			if ep.Model != "m1" || ep.WireAPI != "responses" || ep.EnvKey != "OPENAI_API_KEY" {
				t.Fatalf("unexpected endpoint: %+v", ep)
			}
		})
	}
}

// 助手 ModelOverride 优先；缺模型或缺密钥时返回 ErrLLMNotConfigured。
func TestResolveModelEndpointRequiresCredentials(t *testing.T) {
	reader := stubSettings{settings: LLMSettings{ProjectID: "p1", DefaultProvider: "openai", DefaultModel: "m1", BaseURL: "https://api.openai.com/v1", APIKey: testAPIKey}}
	ep, err := ResolveModelEndpoint(context.Background(), reader, ModelEndpointInput{ProjectID: "p1", AgentModel: "override", Mode: ACPModeAuto, GatewayBaseURL: "http://x/v1"})
	if err != nil || ep.Model != "override" {
		t.Fatalf("ModelOverride 应优先：ep=%+v err=%v", ep, err)
	}
	for name, settings := range map[string]LLMSettings{
		"缺密钥": {ProjectID: "p1", DefaultProvider: "openai", DefaultModel: "m1", BaseURL: "https://x/v1"},
		"缺模型": {ProjectID: "p1", DefaultProvider: "openai", BaseURL: "https://x/v1", APIKey: testAPIKey},
	} {
		if _, err := ResolveModelEndpoint(context.Background(), stubSettings{settings: settings}, ModelEndpointInput{ProjectID: "p1", GatewayBaseURL: "http://x/v1"}); !errors.Is(err, ErrLLMNotConfigured) {
			t.Fatalf("%s：want ErrLLMNotConfigured, got %v", name, err)
		}
	}
	if _, err := ResolveModelEndpoint(context.Background(), nil, ModelEndpointInput{ProjectID: "p1"}); !errors.Is(err, ErrLLMNotConfigured) {
		t.Fatalf("nil reader：want ErrLLMNotConfigured, got %v", err)
	}
}

// 密钥契约：APIKey 只出现在 SecretEnv（子进程环境），不进入 cloudagent 出口描述与错误文案。
func TestModelEndpointSecretContract(t *testing.T) {
	ep, err := ResolveModelEndpoint(context.Background(), stubSettings{settings: LLMSettings{
		ProjectID: "p1", DefaultProvider: "openai", DefaultModel: "m1", BaseURL: "https://api.openai.com/v1", APIKey: testAPIKey,
	}}, ModelEndpointInput{ProjectID: "p1", Mode: ACPModeDirect, GatewayBaseURL: "http://x/v1"})
	if err != nil {
		t.Fatalf("ResolveModelEndpoint: %v", err)
	}
	cloud := ep.ToCloudEndpoint()
	if strings.Contains(cloud.BaseURL, testAPIKey) || strings.Contains(cloud.Model, testAPIKey) || strings.Contains(cloud.EnvKey, testAPIKey) {
		t.Fatalf("cloudagent 出口描述不得含密钥：%+v", cloud)
	}
	env := ep.SecretEnv()
	if len(env) != 1 || env[0] != "OPENAI_API_KEY="+testAPIKey {
		t.Fatalf("SecretEnv 形态不符：%v", env)
	}
	classified := ClassifyError(&cloudagent.RunError{Code: ErrCodeACPUnavailable, Message: "Agent 运行时不可用"})
	if strings.Contains(classified.Message, testAPIKey) {
		t.Fatalf("错误文案不得含密钥：%q", classified.Message)
	}
}

// gateway 模式的 bearer 契约：入参带委托令牌时，子进程拿到的 OPENAI_API_KEY
// 必须是该令牌（宿主 /v1/responses 只认它），项目供应商 key 不得出现在其中。
func TestModelEndpointGatewayBearer(t *testing.T) {
	const delegation = "delegated-run-token"
	ep, err := ResolveModelEndpoint(context.Background(), stubSettings{settings: LLMSettings{
		ProjectID: "p1", DefaultProvider: "deepseek", DefaultModel: "m1", BaseURL: "https://api.deepseek.com/v1", APIKey: testAPIKey,
	}}, ModelEndpointInput{ProjectID: "p1", Mode: ACPModeGateway, GatewayBaseURL: "http://127.0.0.1:8080/v1/projects/p1/v1", GatewayBearer: delegation})
	if err != nil {
		t.Fatalf("ResolveModelEndpoint: %v", err)
	}
	if ep.Mode != ACPModeGateway || ep.APIKey != delegation {
		t.Fatalf("gateway bearer 必须是委托令牌：mode=%q api_key=%q", ep.Mode, ep.APIKey)
	}
	env := ep.SecretEnv()
	if len(env) != 1 || env[0] != "OPENAI_API_KEY="+delegation {
		t.Fatalf("SecretEnv 必须是委托令牌：%v", env)
	}
}
