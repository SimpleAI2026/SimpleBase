// 文件说明：rate_limit_api_test.go — internal/config 的单元测试（TestRateLimitAPIDefaults、TestRateLimitAPIEnvOverride 等）
//
// 用法
//
//	go test ./internal/config -run 'TestRateLimitAPI'
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, internal/app 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/rate_limit_api_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] config_test.go, env_domains_test.go, http_boundary.go, yaml_domains_test.go
//	[关键引用] TestRateLimitAPIDefaults ← 本文件
//
// 主要符号
//
//	TestRateLimitAPIDefaults(t *testing.T)
//	TestRateLimitAPIYAMLOverride(t *testing.T)
//	TestRateLimitAPIEnvOverride(t *testing.T)
//	TestRateLimitAPIValidation(t *testing.T)
//	TestRateLimitAPIProductionProfileKeepsDisabled(t *testing.T)

package config

import (
	"strings"
	"testing"
)

// TestRateLimitAPIDefaults 锁定：按 API 限频默认关闭，默认值 60 / 300。
func TestRateLimitAPIDefaults(t *testing.T) {
	cfg := loadFromEnv()
	if cfg.Limits.RateLimit.API.Enabled {
		t.Fatal("api rate limit must default to disabled")
	}
	if cfg.Limits.RateLimit.API.DefaultPerSecond != 60 || cfg.Limits.RateLimit.API.DefaultPerMinute != 300 {
		t.Fatalf("api defaults = %+v, want 60/300", cfg.Limits.RateLimit.API)
	}
}

// TestRateLimitAPIYAMLOverride：YAML 显式值覆盖默认值，未写的字段保持默认。
func TestRateLimitAPIYAMLOverride(t *testing.T) {
	enabled := true
	perSecond := 100
	var yc yamlConfig
	yc.Limits.RateLimit.API.Enabled = &enabled
	yc.Limits.RateLimit.API.DefaultPerSecond = &perSecond

	cfg := loadFromEnv()
	if _, err := applyYAML(&cfg, yc); err != nil {
		t.Fatal(err)
	}
	if !cfg.Limits.RateLimit.API.Enabled || cfg.Limits.RateLimit.API.DefaultPerSecond != 100 {
		t.Fatalf("yaml not applied: %+v", cfg.Limits.RateLimit.API)
	}
	if cfg.Limits.RateLimit.API.DefaultPerMinute != 300 {
		t.Fatalf("unset field must keep default: %+v", cfg.Limits.RateLimit.API)
	}
}

// TestRateLimitAPIEnvOverride：env 覆盖 YAML 与默认值（加载顺序：默认 → YAML → env）。
func TestRateLimitAPIEnvOverride(t *testing.T) {
	enabled := false
	var yc yamlConfig
	yc.Limits.RateLimit.API.Enabled = &enabled

	t.Setenv("SIMPLEBASE_RATE_LIMIT_API_ENABLED", "true")
	t.Setenv("SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND", "120")
	t.Setenv("SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE", "600")

	cfg := defaults()
	if _, err := applyYAML(&cfg, yc); err != nil {
		t.Fatal(err)
	}
	applyEnv(&cfg)
	api := cfg.Limits.RateLimit.API
	if !api.Enabled || api.DefaultPerSecond != 120 || api.DefaultPerMinute != 600 {
		t.Fatalf("env not applied: %+v", api)
	}
}

// TestRateLimitAPIValidation：非法值被拒绝，并指出具体配置键。
func TestRateLimitAPIValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*RateLimitAPIConfig)
		want   string
	}{
		{"negative per second", func(a *RateLimitAPIConfig) { a.DefaultPerSecond = -1 }, "default_per_second"},
		{"zero per second", func(a *RateLimitAPIConfig) { a.DefaultPerSecond = 0 }, "default_per_second"},
		{"zero per minute", func(a *RateLimitAPIConfig) { a.DefaultPerMinute = 0 }, "default_per_minute"},
		{"per second too large", func(a *RateLimitAPIConfig) { a.DefaultPerSecond = RateLimitAPIMaxPerSecond + 1 }, "default_per_second"},
		{"per minute too large", func(a *RateLimitAPIConfig) { a.DefaultPerMinute = RateLimitAPIMaxPerMinute + 1 }, "default_per_minute"},
		{"minute less than second", func(a *RateLimitAPIConfig) { a.DefaultPerSecond = 100; a.DefaultPerMinute = 50 }, "must not be less"},
	}
	for _, tc := range cases {
		c := validTestConfig(t)
		tc.mutate(&c.Limits.RateLimit.API)
		err := c.Validate()
		if err == nil {
			t.Fatalf("%s: want rejected", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error %q must mention %q", tc.name, err, tc.want)
		}
	}
}

func TestRateLimitAPIExplicitZeroRejected(t *testing.T) {
	for _, tc := range []struct {
		name    string
		envKey  string
		setYAML func(*yamlConfig, *int)
	}{
		{"default_per_second", "SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_SECOND", func(y *yamlConfig, value *int) {
			y.Limits.RateLimit.API.DefaultPerSecond = value
		}},
		{"default_per_minute", "SIMPLEBASE_RATE_LIMIT_API_DEFAULT_PER_MINUTE", func(y *yamlConfig, value *int) {
			y.Limits.RateLimit.API.DefaultPerMinute = value
		}},
	} {
		t.Run(tc.name+"/yaml", func(t *testing.T) {
			zero := 0
			var yc yamlConfig
			tc.setYAML(&yc, &zero)
			cfg := validTestConfig(t)
			if _, err := applyYAML(&cfg, yc); err != nil {
				t.Fatal(err)
			}
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("explicit YAML zero must be rejected with key %s: %v", tc.name, err)
			}
		})
		t.Run(tc.name+"/env", func(t *testing.T) {
			t.Setenv(tc.envKey, "0")
			cfg := validTestConfig(t)
			applyEnv(&cfg)
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("explicit env zero must be rejected with key %s: %v", tc.name, err)
			}
		})
	}
}

// TestRateLimitAPIProductionProfileKeepsDisabled：production 档不自动开启 API 限频。
func TestRateLimitAPIProductionProfileKeepsDisabled(t *testing.T) {
	cfg := defaults()
	cfg.Instance.Profile = ProfileProduction
	applyProfileDefaults(&cfg, explicitFields{})
	if cfg.Limits.RateLimit.API.Enabled {
		t.Fatal("production profile must not enable api rate limit")
	}
}
