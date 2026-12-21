// 文件说明：config_agent_types.go — LLM / Agent / MCP / Shell 隔离 / 沙盒相关配置类型与 Effective* 取值函数
//
// 用法
//
//	LLMConfig、AgentConfig、MCPConfig、ACPConfig 与 Effective* 取值函数（包内使用，由同包 handler / 路由装配调用）
//
// 调用架构
//
//	[上游] cmd/simplebase, internal/api, bench/perfbench 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/config/config_agent_types.go
//	         │
//	         ▼
//	[下游] internal/utils/strutil
//	[同包] backup.go, env.go, http_boundary.go, yaml.go
//
// 主要符号
//
//	type LLMConfig struct {…}
//	func (l LLMConfig) EffectiveAgentRunTimeout() time.Duration
//	type AgentConfig struct {…}
//	type MCPConfig struct {…}
//	func (m MCPConfig) EffectiveMaxServersPerProject() int
//	... 另有 11 个顶层符号

package config

import (
	"time"

	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"
)

type LLMConfig struct {
	Enabled   bool                      `yaml:"enabled" redact:"enabled"`
	Providers map[string]ProviderConfig `yaml:"providers" redact:"providers"`
	// 云 Agent 运行参数（planv4.0 cloud-agent-optimization-plan §6）。零值表示默认。
	AgentRunTimeout    time.Duration `yaml:"agent_run_timeout"`     // 10s–15m，空闲超时（无进展）
	AgentRunTimeoutMax time.Duration `yaml:"agent_run_timeout_max"` // 1m–2h，run 硬上限
	// ResponsesDefaultMaxTokens 是 /v1/responses 未指定 max_output_tokens 时回填给上游的
	// max_tokens；默认 8192，显式 0 表示不回填。chat 路径不读取此值。
	ResponsesDefaultMaxTokens int `yaml:"responses_default_max_tokens"`
}

// EffectiveAgentRunTimeout 返回 run 的空闲超时（多久没有进展就中断），零值为 300s。
func (l LLMConfig) EffectiveAgentRunTimeout() time.Duration {
	if l.AgentRunTimeout <= 0 {
		return defaultAgentRunTimeout
	}
	return l.AgentRunTimeout
}

// EffectiveAgentRunTimeoutMax 返回 run 的硬上限（总时长），零值为 30m。
// 配置的硬上限小于空闲超时时按空闲超时算：宁可让空闲计时生效，也不产生「上限比空闲还短」的谜之行为。
func (l LLMConfig) EffectiveAgentRunTimeoutMax() time.Duration {
	idle := l.EffectiveAgentRunTimeout()
	if l.AgentRunTimeoutMax <= 0 {
		return defaultAgentRunTimeoutMax
	}
	if l.AgentRunTimeoutMax < idle {
		return idle
	}
	return l.AgentRunTimeoutMax
}

// AgentConfig 控制云助手 CLI skill（planv5.0 cloud-assistant-skills-cli）。
type AgentConfig struct {
	SkillsCLI       bool          `yaml:"skills_cli"`
	CLIPath         string        `yaml:"cli_path"`
	DelegationTTL   time.Duration `yaml:"delegation_ttl"`
	ConfirmTimeout  time.Duration `yaml:"confirm_timeout"`
	QuestionTimeout time.Duration `yaml:"question_timeout"`
	// TraceLog 开启云助手的运行日志（planv6.0 v2 §5）。默认关闭：
	// 开启后按「元数据层（默认 info）」+「内容层（脱敏 + 截断）」两级输出，
	// 内容层是 internal/AGENTS.md 脱敏约定的显式例外，仅在此开关为真时生效。
	TraceLog bool `yaml:"trace_log"`
	// MCP 是外部 MCP Server 接入开关（planv6.2 §6-4）。默认关闭：
	// 关闭时 Agent 保存 mcp: 引用会被拒绝，run 也不会装配 MCP 工具。
	MCP MCPConfig `yaml:"mcp"`
	// ACP 是外部编码 Agent（默认 codex-acp）执行内核的配置。
	// 它是唯一的执行内核：acp.enabled=false 只表示本实例未启用 ACP 运行时，
	// 发起 run 直接返回 acp_unavailable，不存在第二条执行路径。
	ACP ACPConfig `yaml:"acp"`
}

// ACPConfig 是 agent.acp 段：ACP 客户端、Codex Profile 与 run 隔离参数。
type ACPConfig struct {
	// Enabled 是 ACP 运行时总开关。默认 false。
	Enabled bool `yaml:"enabled"`
	// Command 是 ACP Agent 可执行文件（默认 codex-acp）；空且 Enabled 时按默认值。
	Command string `yaml:"command"`
	// CodexPath 是注入子进程的 CODEX_PATH（默认 codex）。
	CodexPath string `yaml:"codex_path"`
	// LLMMode 是模型出口：auto（默认）| direct | gateway。
	LLMMode string `yaml:"llm_mode"`
	// HandshakeTimeout 是 initialize 握手超时，默认 30s。
	HandshakeTimeout time.Duration `yaml:"handshake_timeout"`
	// CloseGrace 是取消后强杀前的宽限期，默认 5s。
	CloseGrace time.Duration `yaml:"close_grace"`
	// QueueTimeout 是排队等待槽位的上限，默认 5m。
	QueueTimeout time.Duration `yaml:"queue_timeout"`
	// SandboxMode 是 Codex 沙盒档位：read-only | workspace-write | danger-full-access。
	SandboxMode string `yaml:"sandbox_mode"`
	// MaxConcurrentDefault 是未单独配置助手时的并发 run 上限，默认 3。
	MaxConcurrentDefault int `yaml:"max_concurrent_default"`
	// WorkspaceRoot 是每 run 隔离工作区父目录；空 = <storage.data_dir>/agent-runs。
	WorkspaceRoot string `yaml:"workspace_root"`
}

// ACP 模型出口枚举。
const (
	ACPModeAuto    = "auto"
	ACPModeDirect  = "direct"
	ACPModeGateway = "gateway"
)

// EffectiveCommand 返回 ACP Agent 可执行文件名。
func (c ACPConfig) EffectiveCommand() string {
	if c.Command == "" {
		return "codex-acp"
	}
	return c.Command
}

// EffectiveCodexPath 返回子进程 CODEX_PATH。
func (c ACPConfig) EffectiveCodexPath() string {
	if c.CodexPath == "" {
		return "codex"
	}
	return c.CodexPath
}

// EffectiveLLMMode 返回归一后的模型出口模式，未知值按 auto 处理。
func (c ACPConfig) EffectiveLLMMode() string {
	switch c.LLMMode {
	case ACPModeDirect, ACPModeGateway:
		return c.LLMMode
	default:
		return ACPModeAuto
	}
}

// EffectiveHandshakeTimeout 返回握手超时，零值取 30s。
func (c ACPConfig) EffectiveHandshakeTimeout() time.Duration {
	if c.HandshakeTimeout <= 0 {
		return 30 * time.Second
	}
	return c.HandshakeTimeout
}

// EffectiveCloseGrace 返回取消后宽限期，零值取 5s。
func (c ACPConfig) EffectiveCloseGrace() time.Duration {
	if c.CloseGrace <= 0 {
		return 5 * time.Second
	}
	return c.CloseGrace
}

// EffectiveQueueTimeout 返回排队超时，零值取 5m。
func (c ACPConfig) EffectiveQueueTimeout() time.Duration {
	if c.QueueTimeout <= 0 {
		return 5 * time.Minute
	}
	return c.QueueTimeout
}

// EffectiveSandboxMode 返回 Codex 沙盒档位，未指定取 workspace-write。
func (c ACPConfig) EffectiveSandboxMode() string {
	switch c.SandboxMode {
	case "read-only", "workspace-write", "danger-full-access":
		return c.SandboxMode
	default:
		return "workspace-write"
	}
}

// EffectiveMaxConcurrentDefault 返回默认并发上限，零值取 3。
func (c ACPConfig) EffectiveMaxConcurrentDefault() int {
	if c.MaxConcurrentDefault <= 0 {
		return 3
	}
	return c.MaxConcurrentDefault
}

// MCPConfig 是 agent.mcp 段。
type MCPConfig struct {
	// Enabled 是总开关。默认 false。
	Enabled bool `yaml:"enabled"`
	// Builtin 是项目 API 封装的内置 MCP Server 开关（planv6.7 §3）。默认 true。
	Builtin bool `yaml:"builtin"`
	// AllowHTTP 允许 http:// 端点（默认只允许 https）。
	AllowHTTP bool `yaml:"allow_http"`
	// MaxServersPerProject 是单项目可配置的 Server 上限。
	MaxServersPerProject int `yaml:"max_servers_per_project"`
}

// EffectiveMaxServersPerProject 返回生效上限；未配置取 10。
func (m MCPConfig) EffectiveMaxServersPerProject() int {
	if m.MaxServersPerProject <= 0 {
		return 10
	}
	return m.MaxServersPerProject
}

func (a AgentConfig) EffectiveDelegationTTL() time.Duration {
	if a.DelegationTTL <= 0 {
		return 15 * time.Minute
	}
	return a.DelegationTTL
}

func (a AgentConfig) EffectiveConfirmTimeout() time.Duration {
	if a.ConfirmTimeout <= 0 {
		return 2 * time.Minute
	}
	return a.ConfirmTimeout
}

func (a AgentConfig) EffectiveQuestionTimeout() time.Duration {
	if a.QuestionTimeout <= 0 {
		return 30 * time.Minute
	}
	return a.QuestionTimeout
}

type ProviderConfig struct {
	APIKey        string        `yaml:"api_key" redact:"has_api_key,nonempty"`
	BaseURL       string        `yaml:"base_url" redact:"base_url"`
	DefaultModel  string        `yaml:"default_model" redact:"default_model"`
	AllowedModels []string      `yaml:"allowed_models" redact:"allowed_models"`
	Timeout       time.Duration `yaml:"timeout"`
}

// SandboxConfig 控制「云沙盒」：项目级的隔离命令环境。
//
// 后端只有两种：local（本机进程隔离，经 gosandbox/host：Linux bubblewrap + Landlock + seccomp，
// macOS Seatbelt）与 fake（内存假后端，仅测试）。不再依赖任何外部沙盒服务，没有 API Key。
// local 与宿主共享内核，不是 VM，只适合自托管 / 受信任用户。
type SandboxConfig struct {
	Enabled bool `yaml:"enabled" redact:"enabled"`
	// Image 在 local 后端下只是展示用的标签（不拉取任何镜像），默认 "host"；
	// 在 box 后端下是沙盒根来源：目前仍只支持 "host"（宿主根只读），
	// 镜像根随 M2（gosandbox/image）落地。
	Image       string        `yaml:"image" redact:"image"`
	CPUs        int           `yaml:"cpus" redact:"cpus"`             // 1–4；cgroup 不可用时不会生效
	MemoryMiB   int           `yaml:"memory_mib" redact:"memory_mib"` // 128–4096；cgroup 不可用时不会生效
	MaxDuration time.Duration `yaml:"max_duration" redact:"max_duration"`
	IdleTimeout time.Duration `yaml:"idle_timeout" redact:"idle_timeout"`
	// FreezeAfter 是空闲多久后把沙盒冻结（cgroup.freeze）：进程与内存保留，
	// 恢复是毫秒级。0 = 不冻结。只在驱动支持 vm.Pauser 时生效。
	FreezeAfter    time.Duration `yaml:"freeze_after"`
	ExecTimeout    time.Duration `yaml:"exec_timeout" redact:"exec_timeout"`
	MaxOutputBytes int           `yaml:"max_output_bytes" redact:"max_output_bytes"`
	MaxFileBytes   int           `yaml:"max_file_bytes" redact:"max_file_bytes"`
	// Network 是出网档位：none（默认）/ egress。
	// none 时沙盒 netns 里只有 lo，入站仍可经 agent 中继访问。
	//
	// egress 档同样 unshare netns：pasta 在沙盒自己的 netns 里配网并做用户态转发，
	// 元数据（169.254/16）、私网（10/8、172.16/12、192.168/16）、CGNAT（100.64/10）
	// 与回环（127/8）由沙盒内的黑洞路由拦住，不做域名级白名单。
	// pasta 不可用或进不去 netns 时该档没有出网（fail-closed），不会退回共享宿主网络。
	// 曾有的 egress-allowlist 从未接入生产路径，已于 planv6.6 GSB-10 移除；配置里残留的
	// network_allow / allow_experimental_network 会被忽略。
	Network string `yaml:"network" redact:"network"`
	// Supervise 为真时把沙盒交给独立的 supervisor 进程托管：
	// 服务进程重启（升级、崩溃）后能重新接管，沙盒与其进程不丢。
	//
	// 代价：断开的那一刻，agent 正在发但还没被读走的帧会丢，调用方需要能重试。
	Supervise bool `yaml:"supervise"`
	// DiskLimitMiB 是每个沙盒可写部分（upper + ws）的上限；0 = 不限。
	// rootless 下没有文件系统配额，超限时冻结沙盒而不是杀掉。
	DiskLimitMiB int64  `yaml:"disk_limit_mib"`
	Workdir      string `yaml:"workdir" redact:"workdir"`

	Backend        string        `yaml:"backend" redact:"backend"`                   // local | box | applevm | fake（fake 仅测试环境，须 SIMPLEBASE_SANDBOX_ALLOW_FAKE=1）
	Images         []string      `yaml:"images" redact:"images"`                     // 展示用标签白名单；空 = 仅 Image
	ExecTimeoutMax time.Duration `yaml:"exec_timeout_max" redact:"exec_timeout_max"` // API 可自定 timeout 的上限
	MaxPerProject  int           `yaml:"max_per_project" redact:"max_per_project"`   // 项目内未删除沙盒上限
	ReapInterval   time.Duration `yaml:"reap_interval" redact:"reap_interval"`       // 过期清理周期；0 = 关闭
	// Root 是沙盒工作区的父目录；空 = <storage.data_dir>/sandboxes。
	Root string `yaml:"root" redact:"root"`
	// ImagesDir 是镜像 store 的目录；空表示不分发镜像，只支持 image=host。
	// 配置后按引用从该 store 取镜像并解包成沙盒根（需先拉取或导入）。
	ImagesDir string `yaml:"images_dir"`
	// PidsMax 是 cgroup pids.max；0 = 不限。cgroup 不可用时不会生效。
	PidsMax int64 `yaml:"pids_max" redact:"pids_max"`
	// BwrapPath / HelperPath 见 gosandbox/host.Policy；macOS 忽略。
	BwrapPath  string `yaml:"bwrap_path"`
	HelperPath string `yaml:"helper_path"`

	Terminal SandboxTerminalConfig `yaml:"terminal"`
	SSH      SandboxSSHConfig      `yaml:"ssh"`
	E2B      SandboxE2BConfig      `yaml:"e2b"`
	// AppleVM 只在 backend=applevm（仅 macOS arm64）时读取，其余后端忽略。
	AppleVM SandboxAppleVMConfig `yaml:"applevm"`
}

// SandboxAppleVMConfig 是 macOS Virtualization.framework 后端的引导产物与虚拟机规格。
// 产物只接受本地路径，不做在线拉取；CPU / 内存是整台虚拟机的规格，与沙盒级
// sandbox.cpus / memory_mib（cgroup 限额）相互独立。
type SandboxAppleVMConfig struct {
	Kernel    string `yaml:"kernel"`     // arm64 Linux Image，绝对路径
	Initrd    string `yaml:"initrd"`     // initramfs，绝对路径
	Rootfs    string `yaml:"rootfs"`     // ext4 根镜像，只读挂给虚拟机，绝对路径
	CPUs      int    `yaml:"cpus"`       // 1–16；0 取 4
	MemoryMiB int    `yaml:"memory_mib"` // 512–65536；0 取 4096
	DiskMiB   int    `yaml:"disk_mib"`   // 每沙盒稀疏可写盘；512–262144；0 取 16384
}

// SandboxTerminalConfig 控制控制台的浏览器终端（WebSocket + 进程内 SSH，不占端口）。
type SandboxTerminalConfig struct {
	// Enabled 默认 true；后端不支持 PTY 时自动降级为 capabilities.terminal=false。
	Enabled               bool          `yaml:"enabled"`
	MaxSessionsPerSandbox int           `yaml:"max_sessions_per_sandbox"` // 1-32
	IdleTimeout           time.Duration `yaml:"idle_timeout"`             // >= 1m
}

// EffectiveSessionsPerSandbox 返回每个沙盒的会话数上限，零值取默认 4。
func (t SandboxTerminalConfig) EffectiveSessionsPerSandbox() int {
	if t.MaxSessionsPerSandbox <= 0 {
		return 4
	}
	return t.MaxSessionsPerSandbox
}

// EffectiveIdleTimeout 返回终端空闲断开时间，零值取默认 15 分钟。
func (t SandboxTerminalConfig) EffectiveIdleTimeout() time.Duration {
	if t.IdleTimeout <= 0 {
		return 15 * time.Minute
	}
	return t.IdleTimeout
}

// SandboxSSHConfig 控制是否对外开放真实 SSH 端口。默认不开放：它会在宿主上新开一个能拿到 shell 的端口。
type SandboxSSHConfig struct {
	// Listen 为空 = 不开放。例：127.0.0.1:2222；对外开放必须由操作者显式写 0.0.0.0 或经反向代理。
	Listen string `yaml:"listen"`
	// HostKeyPath 为空 = <storage.data_dir>/sandbox_ssh_host_ed25519，不存在时生成。
	HostKeyPath string `yaml:"host_key_path"`
}

// SandboxE2BConfig 是 E2B 兼容 API 的展示配置。E2B 面随 sandbox.enabled 开关，没有单独的开关。
type SandboxE2BConfig struct {
	// DefaultTemplate 是 templateID="base" 对应的镜像别名；空取 sandbox.image。
	DefaultTemplate string `yaml:"default_template"`
	// EnvdVersion 是响应里报告的 envd 版本，SDK 据此判断能力；空取内置值。
	EnvdVersion string `yaml:"envd_version"`
}

// EffectiveBackend 返回归一后的 backend（空 = local）。
func (s SandboxConfig) EffectiveBackend() string {
	b := strutil.Normalize(s.Backend)
	if b == "" {
		return SandboxBackendLocal
	}
	return b
}
