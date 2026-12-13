// 文件说明：agent_config_test.go — internal/config 的单元测试（TestAgentConfigEnvironmentOverrides、TestAgentConfigInvalidRanges 等）
//
// 用法
//
//	go test ./internal/config -run 'TestAgentConfigEnvironmentOverrides|TestAgentConfigInvalidRanges'
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, bench/perfbench, internal/app 等 6 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/agent_config_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] backup.go, config.go, config_agent_types.go, config_example_test.go, config_test.go 等 24 个
//
// 主要符号
//
//	TestAgentConfigEnvironmentOverrides(t *testing.T)
//	TestAgentConfigInvalidRanges(t *testing.T)
//	TestAgentLLMDefaults(t *testing.T)
//	TestEffectiveRunTimeoutMaxNeverBelowIdle(t *testing.T)

package config

import (
	"strings"
	"testing"
	"time"
)

func TestAgentConfigEnvironmentOverrides(t *testing.T) {
	t.Setenv("SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT", "4m")
	t.Setenv("SIMPLEBASE_LLM_AGENT_RUN_TIMEOUT_MAX", "45m")
	c := defaults()
	applyEnvLLM(&c)
	if c.LLM.EffectiveAgentRunTimeout() != 4*time.Minute || c.LLM.EffectiveAgentRunTimeoutMax() != 45*time.Minute {
		t.Fatalf("agent config=%+v", c.LLM)
	}
}

func TestAgentConfigInvalidRanges(t *testing.T) {
	for _, tc := range []struct {
		name string
		llm  LLMConfig
		want string
	}{
		{"timeout-short", LLMConfig{AgentRunTimeout: 5 * time.Second}, "agent_run_timeout"},
		{"timeout-long", LLMConfig{AgentRunTimeout: 16 * time.Minute}, "agent_run_timeout"},
		{"timeout-max-short", LLMConfig{AgentRunTimeoutMax: 30 * time.Second}, "agent_run_timeout_max"},
		{"timeout-max-long", LLMConfig{AgentRunTimeoutMax: 3 * time.Hour}, "agent_run_timeout_max"},
		{"timeout-max-below-idle", LLMConfig{AgentRunTimeout: 10 * time.Minute, AgentRunTimeoutMax: 5 * time.Minute}, "agent_run_timeout_max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateLLMAgent(tc.llm)
			if len(errs) == 0 {
				t.Fatalf("errors=%v", errs)
			}
			for _, err := range errs {
				if strings.Contains(err.Error(), tc.want) {
					return
				}
			}
			t.Fatalf("no error mentions %q: %v", tc.want, errs)
		})
	}
}

// fix-agent-run-timeout-and-replan：300s 是空闲超时，硬上限默认 30m。
func TestAgentLLMDefaults(t *testing.T) {
	var l LLMConfig
	if l.EffectiveAgentRunTimeout() != 300*time.Second {
		t.Fatalf("defaults: timeout=%s", l.EffectiveAgentRunTimeout())
	}
	if l.EffectiveAgentRunTimeoutMax() != 30*time.Minute {
		t.Fatalf("default hard cap=%s, want 30m", l.EffectiveAgentRunTimeoutMax())
	}
}

// 硬上限小于空闲超时：运行时按空闲超时算，不产生「上限比空闲还短」的行为。
func TestEffectiveRunTimeoutMaxNeverBelowIdle(t *testing.T) {
	l := LLMConfig{AgentRunTimeout: 10 * time.Minute, AgentRunTimeoutMax: 2 * time.Minute}
	if got := l.EffectiveAgentRunTimeoutMax(); got != 10*time.Minute {
		t.Fatalf("max=%s, want idle 10m", got)
	}
}
