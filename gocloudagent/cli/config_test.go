// 文件说明：config_test.go — 配置读写、权限与环境覆盖的回归用例
//
// 用法
//
//	go test ./cli/
//
// 调用架构
//
//	[上游] go test（本包测试）
//	         ▼
//	[本文件] gocloudagent/cli/config_test.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] config.go
//
// 主要符号
//
//	func TestLoadConfigReadsAndRejectsInsecurePermissions(t *testing.T)
//	func TestMergeEnvOverridesFileConfig(t *testing.T)
//	func TestSecretPrefersAPIKeyEnv(t *testing.T)
//	func TestConfigValidateReportsMissingFields(t *testing.T)

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig 写一份配置文件并返回其路径。
func writeConfig(t *testing.T, env []string, body string, mode os.FileMode) string {
	t.Helper()
	path := configPath(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod config: %v", err)
	}
	return path
}

// TestLoadConfigReadsAndRejectsInsecurePermissions 覆盖配置解析与权限门禁。
func TestLoadConfigReadsAndRejectsInsecurePermissions(t *testing.T) {
	env := testEnv(t)
	cfg, err := LoadConfig(env)
	if err != nil {
		t.Fatalf("LoadConfig (missing file) = %v, want nil", err)
	}
	if cfg.BaseURL != "" {
		t.Fatalf("missing config returned %+v, want zero value", cfg)
	}

	writeConfig(t, env, `{"base_url":"https://example.invalid/v1","model":"m1","api_key_env":"MY_KEY"}`, 0o600)
	cfg, err = LoadConfig(env)
	if err != nil {
		t.Fatalf("LoadConfig = %v", err)
	}
	if cfg.BaseURL != "https://example.invalid/v1" || cfg.Model != "m1" {
		t.Fatalf("LoadConfig = %+v, want parsed fields", cfg)
	}
	if cfg.EnvKey() != "MY_KEY" {
		t.Fatalf("EnvKey = %q, want MY_KEY", cfg.EnvKey())
	}

	writeConfig(t, env, `{"base_url":"https://example.invalid/v1"}`, 0o644)
	if _, err := LoadConfig(env); !errors.Is(err, ErrInsecureConfig) {
		t.Fatalf("LoadConfig (0644) = %v, want ErrInsecureConfig", err)
	}
}

// TestMergeEnvOverridesFileConfig 覆盖环境变量优先级。
func TestMergeEnvOverridesFileConfig(t *testing.T) {
	cfg := Config{BaseURL: "https://file.invalid/v1", Model: "file-model"}
	merged := MergeEnv(cfg, []string{
		"GOCLOUDAGENT_BASE_URL=https://env.invalid/v1",
		"GOCLOUDAGENT_MODEL=env-model",
	})
	if merged.BaseURL != "https://env.invalid/v1" || merged.Model != "env-model" {
		t.Fatalf("MergeEnv = %+v, want env values", merged)
	}
	if cfg.BaseURL != "https://file.invalid/v1" {
		t.Fatalf("MergeEnv mutated the input config")
	}
}

// TestSecretPrefersAPIKeyEnv 覆盖凭据来源优先级。
func TestSecretPrefersAPIKeyEnv(t *testing.T) {
	env := []string{"MY_KEY=from-env"}
	cfg := Config{APIKeyEnv: "MY_KEY"}
	if got := cfg.Secret(env); got != "from-env" {
		t.Fatalf("Secret = %q, want from-env", got)
	}
	cfg.APIKey = "from-file"
	if got := cfg.Secret(env); got != "from-file" {
		t.Fatalf("Secret = %q, want from-file (api_key wins)", got)
	}
	if got := (Config{}).Secret(env); got != "" {
		t.Fatalf("Secret = %q, want empty", got)
	}
}

// TestConfigValidateReportsMissingFields 覆盖启动前的配置门禁。
func TestConfigValidateReportsMissingFields(t *testing.T) {
	if err := (Config{}).Validate(nil); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("Validate = %v, want base_url error", err)
	}
	cfg := Config{BaseURL: "https://example.invalid/v1"}
	if err := cfg.Validate(nil); err == nil || !strings.Contains(err.Error(), "credential") {
		t.Fatalf("Validate = %v, want credential error", err)
	}
	cfg.APIKey = "sk-test-0123456789abcdef"
	if err := cfg.Validate(nil); err != nil {
		t.Fatalf("Validate = %v, want nil", err)
	}
}
