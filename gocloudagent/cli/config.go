// 文件说明：config.go — 本地 CLI 配置（~/.gocloudagent/config.json）与环境变量覆盖
//
// 用法
//
//	cfg, err := LoadConfig(env)          // 读取配置；文件不存在返回零值
//	path, err := SaveConfig(env, cfg)    // 以 0600 写回
//	cfg = MergeEnv(cfg, env)             // 叠加 GOCLOUDAGENT_* 覆盖
//
// 调用架构
//
//	[上游] gocloudagent（RunCLI 门面）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/config.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/acp（护栏阈值）
//	[同包] command.go, acp.go, group_config.go, mcpservers.go
//
// 主要符号
//
//	type Config struct{…}
//	type MCPServerConfig struct{…}
//	func HomeDir(env []string) string
//	func LoadConfig(env []string) (Config, error)
//	func SaveConfig(env []string, cfg Config) (string, error)
//	func MergeEnv(cfg Config, env []string) Config
//	func (c Config) EnvKey() string
//	func (c Config) Secret(env []string) string
//	func (c Config) GuardLimits() acp.GuardLimits
//
// 密钥口径：凭据只进子进程环境（acp 的 env / profile 约定），不写 argv、
// 不进 config.toml、不落会话文件、不进日志与错误文案。优先用 api_key_env
// 指环境变量名，api_key 只是兼容入口。

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linkxzhou/SimpleBase/gocloudagent/acp"
)

// ErrInsecureConfig 表示配置文件权限过宽（含 group/other 位）。
var ErrInsecureConfig = errors.New("config_insecure")

// 默认值：与 acp 包的 Profile 默认一致，配置文件里不写也能跑。
const (
	defaultAPIKeyEnv    = "OPENAI_API_KEY"
	defaultACPCommand   = "codex-acp"
	defaultCodexPath    = "codex"
	defaultSandboxMode  = "workspace-write"
	defaultApprovalMode = "on-request"
)

// Config 是 ~/.gocloudagent/config.json 的内容。
type Config struct {
	// BaseURL 是模型服务的 OpenAI 兼容基础地址（如 https://api.openai.com/v1）。
	BaseURL string `json:"base_url,omitempty"`
	// APIKey 是模型凭据；优先用 APIKeyEnv 从环境变量取，避免明文落盘。
	APIKey string `json:"api_key,omitempty"`
	// APIKeyEnv 是持有凭据的环境变量名（默认 OPENAI_API_KEY）。
	APIKeyEnv string `json:"api_key_env,omitempty"`
	// Model 是模型名（写入 codex 的 config.toml）。
	Model string `json:"model,omitempty"`
	// Command 是 ACP adapter 可执行文件（默认 codex-acp）。
	Command string `json:"command,omitempty"`
	// CodexPath 是注入子进程的 CODEX_PATH（默认 codex）。
	CodexPath string `json:"codex_path,omitempty"`
	// Workspace 是会话工作目录（默认进程当前目录）。
	Workspace string `json:"workspace,omitempty"`
	// SandboxMode 是 Codex 沙盒档位：read-only | workspace-write | danger-full-access。
	SandboxMode string `json:"sandbox_mode,omitempty"`
	// ApprovalPolicy 是 Codex 审批策略：on-request | never。
	ApprovalPolicy string `json:"approval_policy,omitempty"`
	// Instructions 是附加给 Agent 的开发者指令。
	Instructions string `json:"instructions,omitempty"`
	// PlanTools 为真时把 plan / explore / reflect 经本地 MCP 注入会话（默认开）。
	PlanTools *bool `json:"plan_tools,omitempty"`
	// GuardWarn / GuardPause 是重复调用护栏阈值（0 取 acp 默认 4 / 8）。
	GuardWarn  int `json:"guard_warn,omitempty"`
	GuardPause int `json:"guard_pause,omitempty"`
	// HTTPAllowPrivate 放行外部 MCP 访问回环与私网地址（默认拒绝）。
	HTTPAllowPrivate bool `json:"http_allow_private,omitempty"`
	// MCPServers 是外部 MCP Server 配置（key 即 Server 名称，仅 Streamable HTTP）。
	MCPServers map[string]MCPServerConfig `json:"mcp_servers,omitempty"`
}

// MCPServerConfig 是一个外部 MCP Server 的本地配置（仅 Streamable HTTP）。
type MCPServerConfig struct {
	// URL 是 Server 地址。
	URL string `json:"url"`
	// Headers 是请求头；值支持 ${VAR} 从进程环境展开。
	Headers map[string]string `json:"headers,omitempty"`
	// Disabled 为真时跳过该 Server。
	Disabled bool `json:"disabled,omitempty"`
}

// Validate 校验单个 Server 配置。
func (c MCPServerConfig) Validate() error {
	if strings.TrimSpace(c.URL) == "" {
		return errors.New("mcp: url is required")
	}
	return nil
}

// EnvKey 返回持有凭据的环境变量名。
func (c Config) EnvKey() string {
	if k := strings.TrimSpace(c.APIKeyEnv); k != "" {
		return k
	}
	return defaultAPIKeyEnv
}

// Secret 返回本次要注入子进程的凭据：优先 api_key，其次 APIKeyEnv 指向的环境变量。
func (c Config) Secret(env []string) string {
	if v := strings.TrimSpace(c.APIKey); v != "" {
		return v
	}
	if v, ok := envGet(env, c.EnvKey()); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// GuardLimits 返回重复调用护栏阈值（0 值由 acp 包补默认）。
func (c Config) GuardLimits() acp.GuardLimits {
	return acp.GuardLimits{Warn: c.GuardWarn, Pause: c.GuardPause}
}

// PlanToolsEnabled 报告是否把规划工具组注入会话（默认开）。
func (c Config) PlanToolsEnabled() bool {
	return c.PlanTools == nil || *c.PlanTools
}

// ACPCommand 返回 ACP adapter 可执行文件。
func (c Config) ACPCommand() string {
	if v := strings.TrimSpace(c.Command); v != "" {
		return v
	}
	return defaultACPCommand
}

// CodexBinary 返回注入子进程的 codex 可执行文件。
func (c Config) CodexBinary() string {
	if v := strings.TrimSpace(c.CodexPath); v != "" {
		return v
	}
	return defaultCodexPath
}

// Sandbox 返回 codex 的沙盒档位。
func (c Config) Sandbox() string {
	if v := strings.TrimSpace(c.SandboxMode); v != "" {
		return v
	}
	return defaultSandboxMode
}

// Approval 返回 codex 的审批策略。
func (c Config) Approval() string {
	if v := strings.TrimSpace(c.ApprovalPolicy); v != "" {
		return v
	}
	return defaultApprovalMode
}

// Validate 报告配置是否足以发起一次会话。
func (c Config) Validate(env []string) error {
	if strings.TrimSpace(c.BaseURL) == "" {
		return errors.New("base_url is not configured: set it in ~/.gocloudagent/config.json, `gocloudagent config set base_url <url>`, or $GOCLOUDAGENT_BASE_URL")
	}
	if c.Secret(env) == "" {
		return fmt.Errorf("model credential is not configured: set $%s or api_key_env in ~/.gocloudagent/config.json", c.EnvKey())
	}
	for name, srv := range c.MCPServers {
		if err := srv.Validate(); err != nil {
			return fmt.Errorf("mcp_servers.%s: %w", name, err)
		}
	}
	return nil
}

// HomeDir 返回 ~/.gocloudagent（尊重 GOCLOUDAGENT_HOME 覆盖，便于测试隔离）。
func HomeDir(env []string) string {
	if v, ok := envGet(env, "GOCLOUDAGENT_HOME"); ok && strings.TrimSpace(v) != "" {
		return v
	}
	home, ok := envGet(env, "HOME")
	if !ok || home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".gocloudagent")
}

// configPath 返回配置文件路径。
func configPath(env []string) string { return filepath.Join(HomeDir(env), "config.json") }

// LoadConfig 读取 CLI 配置。文件不存在返回零值（不报错）；权限过宽返回 ErrInsecureConfig。
func LoadConfig(env []string) (Config, error) {
	path := configPath(env)
	st, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, err
	}
	// 与 sbcli 同口径：任何 group/other 权限位都拒绝，避免同机其他用户读到凭据。
	if perm := st.Mode().Perm(); perm&0o077 != 0 {
		return Config{}, fmt.Errorf("%w: %s has mode %04o, want 0600", ErrInsecureConfig, path, perm)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

// SaveConfig 以 0600 写入配置（目录 0700）。
func SaveConfig(env []string, cfg Config) (string, error) {
	dir := HomeDir(env)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := configPath(env)
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return "", err
	}
	// WriteFile 不改既有文件权限：显式收敛，避免旧文件带着 0644 继续用。
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// MergeEnv 叠加 GOCLOUDAGENT_* 环境变量覆盖（env 优先于文件）。
func MergeEnv(cfg Config, env []string) Config {
	envString(env, "GOCLOUDAGENT_BASE_URL", &cfg.BaseURL)
	envString(env, "GOCLOUDAGENT_API_KEY", &cfg.APIKey)
	envString(env, "GOCLOUDAGENT_API_KEY_ENV", &cfg.APIKeyEnv)
	envString(env, "GOCLOUDAGENT_MODEL", &cfg.Model)
	envString(env, "GOCLOUDAGENT_COMMAND", &cfg.Command)
	envString(env, "GOCLOUDAGENT_CODEX_PATH", &cfg.CodexPath)
	envString(env, "GOCLOUDAGENT_WORKSPACE", &cfg.Workspace)
	envString(env, "GOCLOUDAGENT_SANDBOX_MODE", &cfg.SandboxMode)
	envString(env, "GOCLOUDAGENT_APPROVAL_POLICY", &cfg.ApprovalPolicy)
	envString(env, "GOCLOUDAGENT_INSTRUCTIONS", &cfg.Instructions)
	envPositive(env, "GOCLOUDAGENT_GUARD_WARN", &cfg.GuardWarn)
	envPositive(env, "GOCLOUDAGENT_GUARD_PAUSE", &cfg.GuardPause)
	if v, ok := envGet(env, "GOCLOUDAGENT_HTTP_ALLOW_PRIVATE"); ok && (v == "1" || strings.EqualFold(v, "true")) {
		cfg.HTTPAllowPrivate = true
	}
	return cfg
}

// masked 返回可安全展示的副本：凭据部分掩码，MCP Header 值一律替换为 ***。
func (c Config) masked() Config {
	c.APIKey = maskSecret(c.APIKey)
	if len(c.MCPServers) == 0 {
		return c
	}
	servers := make(map[string]MCPServerConfig, len(c.MCPServers))
	for name, srv := range c.MCPServers {
		srv.Headers = maskValues(srv.Headers)
		servers[name] = srv
	}
	c.MCPServers = servers
	return c
}

// maskSecret 掩码一个凭据：短值整体替换，长值保留首尾各 4 位。
func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "***"
	}
	return s[:4] + "***" + s[len(s)-4:]
}

// maskValues 把 map 的值全部替换为 ***（键名保留以便排查）。
func maskValues(in map[string]string) map[string]string {
	if len(in) == 0 {
		return in
	}
	out := make(map[string]string, len(in))
	for k := range in {
		out[k] = "***"
	}
	return out
}

// envGet 取环境变量（后出现的覆盖先出现的，与 exec 的语义一致）。
func envGet(env []string, key string) (string, bool) {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix), true
		}
	}
	return "", false
}

// envString 用环境变量覆盖字符串字段（空值不覆盖）。
func envString(env []string, key string, dst *string) {
	if value, ok := envGet(env, key); ok && strings.TrimSpace(value) != "" {
		*dst = value
	}
}

// envPositive 用环境变量覆盖正整数字段（非法值保持原样）。
func envPositive(env []string, key string, dst *int) {
	value, ok := envGet(env, key)
	if !ok {
		return
	}
	n := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return
		}
		n = n*10 + int(r-'0')
	}
	if n > 0 {
		*dst = n
	}
}
