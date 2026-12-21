// 文件说明：profile_codex.go — Codex Profile：渲染 CODEX_HOME/config.toml、声明子代理能力、还原 codex 工具项
//
// 用法
//
//	p := newCodexProfile(CodexConfig{Model: "gpt-5.3-codex", BaseURL: "...", EnvKey: "OPENAI_API_KEY",
//	    SandboxMode: "workspace-write", Instructions: "...", MCPServers: []MCPServer{...}})
//	p.Prepare(workDir) // 写 <workDir>/.codex/config.toml
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go, gocloudagent/cloudagent
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/profile_codex.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] profile.go, events.go
//
// 主要符号
//
//	type CodexConfig struct{…}
//	type codexProfile struct{…}
//	func NewCodexProfile(cfg CodexConfig) Profile
//	func (p *codexProfile) SplitNotice(text string) (notice, rest string)
//	func renderCodexConfig(cfg CodexConfig) string
//
// 安全口径：config.toml 里只有 env_key（环境变量名），密钥值只经子进程环境注入，
// 不写文件、不进 argv、不进日志。

package acp

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// CodexProviderKey 是 config.toml 里自定义 provider 的表名（不是产品名）。
const CodexProviderKey = "simplebase"

// CodexConfig 是一轮 Codex 会话的配置。
type CodexConfig struct {
	// Command 是 ACP adapter 的可执行文件；空值使用 codex-acp。
	Command string
	// Model 写进 config.toml 的 model。
	Model string
	// BaseURL 是 provider 的 base_url（含版本段，如 https://api.openai.com/v1）。
	BaseURL string
	// EnvKey 是持有 bearer token 的环境变量名（默认 OPENAI_API_KEY）。
	EnvKey string
	// Instructions 是 developer_instructions（系统指令 + 数据访问约束）。
	Instructions string
	// SandboxMode 是 read-only | workspace-write | danger-full-access。
	SandboxMode string
	// ApprovalPolicy 是 Codex 的审批策略；交互模式用 on-request，headless 用 never。
	ApprovalPolicy string
	// MCPServers 是注入的 MCP Server（内置 + run 级 + 外部）。
	MCPServers []MCPServer
	// WorkRoot 是 Codex 的 cwd（会话目录），写进 [projects] 信任表。
	WorkRoot string
	// CodexHome 是 CODEX_HOME 目录；空值时用 <workDir>/.codex（本地 CLI 的默认值）。
	// 宿主按 design D6 传 <runRoot>/codex_home，避免配置目录落进唯一可写的工作区。
	CodexHome string
	// TmpDir 是子进程 TMPDIR；空值时用 <workDir>/tmp。
	TmpDir string
	// ExtraEnv 追加到子进程环境（run 令牌等）。
	ExtraEnv []string
}

// codexProfile 是 Codex 的 Profile 实现。
type codexProfile struct {
	cfg CodexConfig
}

// NewCodexProfile 构造 Codex Profile。
func NewCodexProfile(cfg CodexConfig) Profile {
	if cfg.EnvKey == "" {
		cfg.EnvKey = "OPENAI_API_KEY"
	}
	if cfg.SandboxMode == "" {
		cfg.SandboxMode = "workspace-write"
	}
	if cfg.ApprovalPolicy == "" {
		cfg.ApprovalPolicy = "on-request"
	}
	return &codexProfile{cfg: cfg}
}

func (p *codexProfile) Name() string {
	if cmd := strings.TrimSpace(p.cfg.Command); cmd != "" {
		return filepath.Base(cmd)
	}
	return "codex-acp"
}

func (p *codexProfile) Command(string) (string, []string) {
	if p.cfg.Command != "" {
		return p.cfg.Command, nil
	}
	return "codex-acp", nil
}

// Prepare 写 config.toml 并返回环境变量。
//
// CodexHome / TmpDir 为空时退回工作区内部（<workDir>/.codex 与 <workDir>/tmp），
// 宿主显式传入时按 D6 布局放在工作区之外，保证工作区只留 Agent 自己的产物。
func (p *codexProfile) Prepare(workDir string) ([]string, error) {
	home := p.cfg.CodexHome
	if home == "" {
		home = filepath.Join(workDir, ".codex")
	}
	tmp := p.cfg.TmpDir
	if tmp == "" {
		tmp = filepath.Join(workDir, "tmp")
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("create codex home: %w", err)
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, fmt.Errorf("create tmp dir: %w", err)
	}
	cfgPath := filepath.Join(home, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(renderCodexConfig(p.cfg)), 0o600); err != nil {
		return nil, fmt.Errorf("write codex config.toml: %w", err)
	}
	env := []string{
		"CODEX_HOME=" + home,
		"HOME=" + workDir,
		"TMPDIR=" + tmp,
	}
	return append(env, p.cfg.ExtraEnv...), nil
}

// IsQuestion 判断一次权限请求是否属于向用户提问。
// 命中 ask_user / askuser / AskUserQuestion / request_user_input（含 mcp__ 前缀）时返回 true。
func (p *codexProfile) IsQuestion(u ToolCallUpdate) bool {
	if isQuestionToolName(u.Title) {
		return true
	}
	if len(u.RawInput) > 0 {
		var meta struct {
			Tool     string `json:"tool"`
			Name     string `json:"name"`
			ToolName string `json:"toolName"`
		}
		if json.Unmarshal(u.RawInput, &meta) == nil {
			if isQuestionToolName(meta.Tool) || isQuestionToolName(meta.Name) || isQuestionToolName(meta.ToolName) {
				return true
			}
		}
	}
	return false
}

func isQuestionToolName(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return false
	}
	if idx := strings.LastIndex(s, "__"); idx >= 0 {
		s = s[idx+2:]
	}
	switch s {
	case "ask_user", "askuser", "askuserquestion", "request_user_input":
		return true
	}
	return false
}

// ClientCapabilities 声明 subagents，让 codex-acp 用子会话上报子代理工具调用。
func (p *codexProfile) ClientCapabilities() map[string]any {
	return map[string]any{"subagents": map[string]any{}}
}

// SessionParams 注入 MCP Server 与沙盒档位对应的模式。
func (p *codexProfile) SessionParams(workDir string) SessionParams {
	return SessionParams{
		CWD:        workDir,
		MCPServers: p.cfg.MCPServers,
	}
}

// codexMetadataNotice 匹配 codex 对未收录模型的告警：
//
//	Model metadata for `deepseek-flash` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.
//
// 模型名两侧的反引号可有可无；整句必须以句号收尾，且只允许出现在文本开头，
// 所以模型正文里恰好含相似字样不会被命中。
var codexMetadataNotice = regexp.MustCompile("^\\s*Model metadata for `?[^`\\s]{1,128}`? not found\\. Defaulting to fallback metadata[^.\\n]{0,120}\\.")

// SplitNotice 实现 NoticeClassifier：剥离开头的 codex 模型元数据告警，保留其后的正文。
func (p *codexProfile) SplitNotice(text string) (string, string) {
	loc := codexMetadataNotice.FindStringIndex(text)
	if loc == nil {
		return "", text
	}
	return strings.TrimSpace(text[:loc[1]]), text[loc[1]:]
}

// ClassifyError 从 codex 的 session_info_update 里识别终止错误。
// 首期只处理「provider 不兼容」与「未授权」，其余交给响应本身判定。
func (p *codexProfile) ClassifyError(end TurnEnd) TurnVerdict {
	for _, msg := range end.Messages {
		e := codexErrorOf(msg)
		if e == nil {
			continue
		}
		class, status := codexErrorClass(e.CodexErrorInfo)
		switch {
		case status != nil && *status == 401 || class == "unauthorized":
			return TurnVerdict{Code: "llm_unauthorized", Message: "模型凭据无效或已过期"}
		case status != nil && *status == 404:
			return TurnVerdict{Code: "llm_provider_incompatible", Message: "供应商不支持 Responses API，请改用 gateway 模式"}
		}
	}
	return TurnVerdict{}
}

// ToolView 还原 codex 的 App Server 工具项。
func (p *codexProfile) ToolView(c *ToolCall, u ToolCallUpdate) ToolView {
	// terminal_output_delta 是流式追加的输出。
	if delta, ok := u.Meta["terminal_output_delta"].(map[string]any); ok {
		if data, ok := delta["data"].(string); ok {
			c.Output += data
		}
	}
	if diffs := diffBlocks(u.Content); len(diffs) > 0 {
		c.diffs = mergeDiffs(c.diffs, diffs)
		if c.Input == nil {
			c.Input = map[string]any{"changes": diffs}
		}
	}
	item, ok := codexItemOf(c, u)
	if !ok {
		return defaultToolView(c, u)
	}
	name, input := codexToolCall(item)
	out, failed := codexItemResult(item, c.Output)
	return ToolView{Name: name, Input: input, Output: out, IsError: failed, Diffs: c.diffs}
}

// codexItem 是 codex-acp 一次调用背后的 App Server ThreadItem 字段子集。
type codexItem struct {
	Type             string          `json:"type"`
	Command          string          `json:"command"`
	Cwd              string          `json:"cwd"`
	AggregatedOutput *string         `json:"aggregatedOutput"`
	ExitCode         *int            `json:"exitCode"`
	Changes          json.RawMessage `json:"changes"`
	Server           string          `json:"server"`
	Tool             string          `json:"tool"`
	Arguments        json.RawMessage `json:"arguments"`
	Result           *struct {
		Content json.RawMessage `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Prompt            *string                              `json:"prompt"`
	ReceiverThreadIDs []string                             `json:"receiverThreadIds"`
	AgentsStates      map[string]struct{ Message *string } `json:"agentsStates"`
}

// codexItemOf 从 rawInput / rawOutput / kind 还原工具项。
func codexItemOf(c *ToolCall, u ToolCallUpdate) (codexItem, bool) {
	var it codexItem
	decodeInto(c.Input, &it)
	decodeInto(rawValue(u.RawOutput), &it)
	switch {
	case it.Server != "" && it.Tool != "":
		it.Type = "mcpToolCall"
	case it.ReceiverThreadIDs != nil:
		it.Type, it.Tool = "collabAgentToolCall", c.Title
	case c.Kind == "execute" || c.Kind == "read" || c.Kind == "search":
		it.Type = "commandExecution"
		// 适配器可能把整段输出作为 rawOutput 字符串回传（而不是 aggregatedOutput）。
		if s, ok := rawValue(u.RawOutput).(string); ok && it.AggregatedOutput == nil {
			it.AggregatedOutput = &s
		}
		if exit, ok := u.Meta["terminal_exit"].(map[string]any); ok {
			if code, ok := exit["exit_code"].(float64); ok {
				n := int(code)
				it.ExitCode = &n
			}
		}
	case c.Kind == "edit":
		it.Type = "fileChange"
	default:
		return it, false
	}
	return it, true
}

// codexToolCall 给出工具名与宿主侧入参。
func codexToolCall(it codexItem) (string, any) {
	switch it.Type {
	case "commandExecution":
		return "commandExecution", map[string]string{"command": unwrapShell(it.Command), "cwd": it.Cwd}
	case "fileChange":
		return "fileChange", map[string]json.RawMessage{"changes": it.Changes}
	case "mcpToolCall":
		return "mcp__" + it.Server + "__" + it.Tool, json.RawMessage(it.Arguments)
	case "collabAgentToolCall":
		return it.Tool, map[string]any{"prompt": it.Prompt, "receiver_thread_ids": it.ReceiverThreadIDs}
	}
	return "", nil
}

// codexItemResult 把工具项还原成结果文本与失败标志。
func codexItemResult(it codexItem, streamed string) (string, bool) {
	switch it.Type {
	case "commandExecution":
		out := streamed
		if it.AggregatedOutput != nil {
			out = *it.AggregatedOutput
		}

		if it.ExitCode != nil && *it.ExitCode != 0 {
			return fmt.Sprintf("Exit code %d\n%s", *it.ExitCode, out), true
		}
		return out, false
	case "mcpToolCall":
		if it.Error != nil {
			return it.Error.Message, true
		}
		if it.Result != nil {
			return toolResultText(it.Result.Content), false
		}
	case "fileChange":
		return string(it.Changes), false
	case "collabAgentToolCall":
		return collabResult(it), false
	}
	return "", false
}

// collabResult 返回子代理调用报告的内容。
func collabResult(it codexItem) string {
	var parts []string
	for _, thread := range slices.Sorted(maps.Keys(it.AgentsStates)) {
		if m := it.AgentsStates[thread].Message; m != nil {
			parts = append(parts, *m)
		}
	}
	if len(parts) == 0 && len(it.ReceiverThreadIDs) > 0 {
		return "Started subagent thread " + strings.Join(it.ReceiverThreadIDs, ", ")
	}
	return strings.Join(parts, "\n")
}

// defaultToolView 是通用还原：名字取首个 title，结果取 rawOutput 或 content 文本块。
func defaultToolView(c *ToolCall, u ToolCallUpdate) ToolView {
	out := toolOutput(u.Content, rawValue(u.RawOutput))
	name := c.Name
	if name == "" {
		name = c.Title
	}
	return ToolView{Name: name, Input: c.Input, Output: out, Diffs: c.diffs}
}

// toolOutput 把工具结果拼成文本。
func toolOutput(content []ToolContent, raw any) string {
	var parts []string
	for _, c := range content {
		if c.Type == "content" && c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	b, _ := json.Marshal(raw)
	return string(b)
}

// toolResultText 把 tool_result 的 content 还原成文本（MCP 返回块数组）。
func toolResultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		} else {
			parts = append(parts, "["+b.Type+"]")
		}
	}
	return strings.Join(parts, "\n")
}

// diffBlocks 从 content 里读出文件变更块（codex 用 diff 块代替 changes）。
func diffBlocks(content []ToolContent) []Diff {
	var out []Diff
	seen := map[string]bool{}
	for _, c := range content {
		if c.Type != "diff" || c.Path == "" || seen[c.Path] {
			continue
		}
		seen[c.Path] = true
		out = append(out, Diff{Path: c.Path, Kind: diffKind(c.Meta)})
	}
	return out
}

// diffKind 读出 _meta.kind。
func diffKind(meta map[string]any) string {
	if meta == nil {
		return ""
	}
	if k, ok := meta["kind"].(string); ok {
		return k
	}
	return ""
}

// mergeDiffs 合并同名文件的变更块，保留首次出现的顺序。
func mergeDiffs(old, add []Diff) []Diff {
	seen := map[string]bool{}
	for _, d := range old {
		seen[d.Path] = true
	}
	for _, d := range add {
		if seen[d.Path] {
			continue
		}
		seen[d.Path] = true
		old = append(old, d)
	}
	return old
}

// codexError 是 codex 的 session_info_update._meta.codex.error。
type codexError struct {
	Message           string          `json:"message"`
	CodexErrorInfo    json.RawMessage `json:"codexErrorInfo"`
	AdditionalDetails json.RawMessage `json:"additionalDetails"`
	WillRetry         bool            `json:"willRetry"`
}

// codexErrorOf 从一条消息里读出 codex 错误。
func codexErrorOf(msg AdapterMessage) *codexError {
	var n struct {
		Update struct {
			Meta struct {
				Codex struct {
					Error *codexError `json:"error"`
				} `json:"codex"`
			} `json:"_meta"`
		} `json:"update"`
	}
	if msg.Method != MethodSessionUpdate || json.Unmarshal(msg.Params, &n) != nil {
		return nil
	}
	return n.Update.Meta.Codex.Error
}

// codexErrorClass 读 codex 的错误分类：字符串或带 httpStatusCode 的对象。
func codexErrorClass(raw json.RawMessage) (string, *int) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var obj map[string]struct {
		HTTPStatusCode *int `json:"httpStatusCode"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		for k, v := range obj {
			return k, v.HTTPStatusCode
		}
	}
	return "", nil
}

// codexShellWrap 匹配 Codex 包装后的 shell 命令：<shell> -lc '<cmd>'。
var codexShellWrap = regexp.MustCompile(`(?s)^\S+ -lc '(.*)'$`)

// unwrapShell 去掉 Codex 包在外面的 shell。
func unwrapShell(command string) string {
	m := codexShellWrap.FindStringSubmatch(command)
	if m == nil {
		return command
	}
	return strings.ReplaceAll(m[1], `'\''`, `'`)
}

// decodeInto 把 v 的 JSON 字段复制进 out。
func decodeInto(v any, out *codexItem) {
	if v == nil {
		return
	}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, out)
	}
}

// rawValue 把 raw JSON 解码成通用值；空或非法返回 nil。
func rawValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

// renderCodexConfig 渲染 config.toml。
//
// 结构约束：顶层键必须写在同一张表之前；provider 与服务端表在末尾。
// developer_instructions 用 JSON 字符串编码（同时是合法 TOML basic string），
// 避免引号 / 换行注入。
func renderCodexConfig(cfg CodexConfig) string {
	instructions, _ := json.Marshal(cfg.Instructions)
	var b strings.Builder
	fmt.Fprintf(&b, "model_provider = %q\n", CodexProviderKey)
	if cfg.Model != "" {
		fmt.Fprintf(&b, "model = %q\n", cfg.Model)
	}
	fmt.Fprintf(&b, "sandbox_mode = %q\n", cfg.SandboxMode)
	fmt.Fprintf(&b, "approval_policy = %q\n", cfg.ApprovalPolicy)
	b.WriteString("check_for_update_on_startup = false\n")
	b.WriteString("web_search = \"disabled\"\n")
	fmt.Fprintf(&b, "developer_instructions = %s\n", string(instructions))
	b.WriteString("\n[analytics]\nenabled = false\n")
	b.WriteString("\n[feedback]\nenabled = false\n")
	fmt.Fprintf(&b, "\n[model_providers.%s]\n", CodexProviderKey)
	fmt.Fprintf(&b, "name = %q\n", CodexProviderKey)
	fmt.Fprintf(&b, "base_url = %q\n", strings.TrimRight(cfg.BaseURL, "/"))
	fmt.Fprintf(&b, "env_key = %q\n", cfg.EnvKey)
	b.WriteString("wire_api = \"responses\"\n")
	if cfg.WorkRoot != "" {
		fmt.Fprintf(&b, "\n[projects.%q]\ntrust_level = \"trusted\"\n", cfg.WorkRoot)
	}
	b.WriteString("\n[features]\nshell_tool = true\nunified_exec = false\nshell_snapshot = false\nplugins = false\n")
	for _, s := range cfg.MCPServers {
		fmt.Fprintf(&b, "\n[mcp_servers.%s]\n", tomlKey(s.Name))
		fmt.Fprintf(&b, "url = %q\n", s.URL)
		if len(s.Headers) > 0 {
			fmt.Fprintf(&b, "\n[mcp_servers.%s.headers]\n", tomlKey(s.Name))
			for _, h := range s.Headers {
				fmt.Fprintf(&b, "%s = %q\n", tomlKey(h.Name), h.Value)
			}
		}
	}
	return b.String()
}

var bareTOMLKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// tomlKey 归一 TOML 键（bare key 直接输出，否则按引号字面量转义）。
func tomlKey(name string) string {
	if bareTOMLKey.MatchString(name) {
		return name
	}
	b, _ := json.Marshal(name)
	return string(b)
}
