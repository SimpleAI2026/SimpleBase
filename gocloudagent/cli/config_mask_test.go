// 文件说明：config_mask_test.go — CLI 配置掩码、set 校验、展示脱敏与配置文件权限收敛
//
// 用法
//
//	GOWORK=off go test ./cli -run 'TestConfigMasking|TestConfigShow|TestSaveConfig'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/cli/config_mask_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 config.go, command.go

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigMaskingAndSetValidation(t *testing.T) {
	cfg := Config{
		APIKey: "sk-test-0123456789abcdef",
		MCPServers: map[string]MCPServerConfig{
			"docs": {URL: "https://example.invalid/mcp", Headers: map[string]string{"Authorization": "Bearer header-secret"}},
		},
	}
	masked := cfg.masked()
	if masked.APIKey != "sk-t***cdef" {
		t.Fatalf("masked APIKey = %q", masked.APIKey)
	}
	if got := masked.MCPServers["docs"].Headers["Authorization"]; got != "***" {
		t.Fatalf("masked header = %q, want ***", got)
	}
	// 原始配置不被掩码逻辑修改。
	if cfg.APIKey != "sk-test-0123456789abcdef" || cfg.MCPServers["docs"].Headers["Authorization"] != "Bearer header-secret" {
		t.Fatal("masked() mutated the original config")
	}
	if got := maskSecret("short123"); got != "***" {
		t.Fatalf("short mask = %q", got)
	}
	if got := maskSecret(""); got != "" {
		t.Fatalf("empty mask = %q", got)
	}
	if got := maskSecret("123456789"); got != "1234***6789" {
		t.Fatalf("long mask = %q", got)
	}

	if got, ok := configGet(cfg, "api_key"); !ok || got != "sk-t***cdef" {
		t.Fatalf("configGet(api_key) = %q/%v", got, ok)
	}
	if got, ok := configGet(cfg, "command"); !ok || got != "codex-acp" {
		t.Fatalf("configGet(command) = %q/%v", got, ok)
	}
	if _, ok := configGet(cfg, "no_such_key"); ok {
		t.Fatal("unknown key returned ok")
	}

	var setCfg Config
	for _, tc := range []struct {
		key, value string
		wantErr    bool
	}{
		{"guard_warn", "-1", true},
		{"guard_warn", "abc", true},
		{"guard_warn", "0", false},
		{"guard_warn", "5", false},
		{"guard_pause", "-2", true},
		{"guard_pause", "9", false},
		{"http_allow_private", "maybe", true},
		{"http_allow_private", "true", false},
		{"command", "codex-acp", false},
		{"unknown_key", "x", true},
	} {
		err := configSet(&setCfg, tc.key, tc.value)
		if (err != nil) != tc.wantErr {
			t.Fatalf("configSet(%s=%s) err=%v, wantErr=%v", tc.key, tc.value, err, tc.wantErr)
		}
	}
	if setCfg.GuardWarn != 5 || setCfg.GuardPause != 9 || !setCfg.HTTPAllowPrivate || setCfg.Command != "codex-acp" {
		t.Fatalf("setCfg = %+v", setCfg)
	}
}

func TestConfigShowAndGetMaskSecrets(t *testing.T) {
	env := testEnv(t)
	const secret = "sk-test-0123456789abcdef"
	writeConfig(t, env, `{
  "base_url": "https://example.invalid/v1",
  "api_key": "`+secret+`",
  "mcp_servers": {"docs": {"url": "https://example.invalid/mcp", "headers": {"Authorization": "Bearer header-secret"}}}
}`, 0o600)

	out, errOut, code := runCLI(t, env, "config", "show")
	if code != exitOK {
		t.Fatalf("config show exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "header-secret") {
		t.Fatalf("config show leaked a secret: %s", out)
	}
	if !strings.Contains(out, "***") {
		t.Fatalf("config show output has no mask: %s", out)
	}
	if strings.Contains(errOut, secret) {
		t.Fatalf("stderr leaked secret: %s", errOut)
	}

	out, _, code = runCLI(t, env, "config", "get", "api_key")
	if code != exitOK || strings.Contains(out, secret) || !strings.Contains(out, "***") {
		t.Fatalf("config get api_key = %q (code %d)", out, code)
	}

	if _, errOut, code = runCLI(t, env, "config", "set", "guard_warn", "-1"); code != exitUsage || !strings.Contains(errOut, "non-negative") {
		t.Fatalf("config set invalid guard_warn: code=%d stderr=%q", code, errOut)
	}
	if _, errOut, code = runCLI(t, env, "config", "set", "http_allow_private", "maybe"); code != exitUsage || !strings.Contains(errOut, "true or false") {
		t.Fatalf("config set invalid bool: code=%d stderr=%q", code, errOut)
	}
	if _, errOut, code = runCLI(t, env, "config", "set", "guard_pause", "6"); code != exitOK {
		t.Fatalf("config set guard_pause exit=%d stderr=%q", code, errOut)
	}
	cfg, err := LoadConfig(env)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.GuardPause != 6 {
		t.Fatalf("saved GuardPause = %d, want 6", cfg.GuardPause)
	}
}

func TestSaveConfigTightensPermissions(t *testing.T) {
	env := testEnv(t)
	path := configPath(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"model":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveConfig(env, Config{Model: "new"}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	cfg, err := LoadConfig(env)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Model != "new" {
		t.Fatalf("model = %q, want new", cfg.Model)
	}
}
