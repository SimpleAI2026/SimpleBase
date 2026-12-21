// 文件说明：profile.go — ACP Profile 插件接口：把「不同编码 Agent 的差异」收敛成一套钩子
//
// 用法
//
//	Profile 由 runner 在 Start 时调用：Command 决定可执行文件，
//	Prepare 写 config 文件并返回额外环境变量，SessionParams 决定 session/new 参数，
//	ToolView 把一次 tool_call_update 还原成工具名 / 入参 / 结果。
//	首期只实现 codexProfile（profile_codex.go）。
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/profile.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] profile_codex.go, events.go, runner.go
//
// 主要符号
//
//	type Profile interface{…}
//	type NoticeClassifier interface{…}   // 可选：识别并剥离内核诊断告警
//	type SessionParams struct{…}
//	type ToolView struct{…}
//	type ToolCall struct{…}
//	type TurnEnd struct{…}
//	type TurnVerdict struct{…}
//	type AdapterMessage struct{…}
//	type Signal struct{…}

package acp

import (
	"encoding/json"
	"time"
)

// Profile 是「一个 ACP 编码 Agent」的全部差异点。
type Profile interface {
	// Name 是框架标识（写入 sys_cloud_agents.framework 与 sys_agent_runs 展示）。
	Name() string
	// Command 返回可执行文件与参数（沙盒包裹之前）。
	Command(workDir string) (string, []string)
	// Prepare 写入本轮配置文件并返回追加到子进程环境的条目。
	Prepare(workDir string) ([]string, error)
	// ClientCapabilities 是 initialize 时额外声明的 clientCapabilities 键。
	ClientCapabilities() map[string]any
	// SessionParams 是 session/new / resume / load 的参数。
	SessionParams(workDir string) SessionParams
	// ClassifyError 判断一轮结束时是否应视为失败。
	ClassifyError(end TurnEnd) TurnVerdict
	// ToolView 把一次更新还原成工具视图。
	ToolView(call *ToolCall, update ToolCallUpdate) ToolView
	// IsQuestion 判断一次权限请求是否属于向用户提问（而非命令/文件授权）。
	IsQuestion(update ToolCallUpdate) bool
}

// NoticeClassifier 是 Profile 的可选扩展：识别外部内核混进 agent_message_chunk 的诊断告警
// （例如 codex 对未收录模型的 "Model metadata for … not found"）。
//
// 用类型断言而非给 Profile 加方法，其他 Profile 与测试假实现无需改动。
// 实现必须只认完整的已知模式：宁可漏过滤，也不能把模型的真实输出误当告警删掉。
//
// 注意：包装 Profile 的类型（内嵌 Profile 接口）不会自动带上本方法，需要显式转发，
// 否则 translator 的类型断言失败、告警会静默地回到正文里。
type NoticeClassifier interface {
	// SplitNotice 判断 text 是否以已知告警开头：notice 为被识别的告警原文（未命中为空），
	// rest 为其后的剩余文本（告警与正文落在同一块时保留正文）。
	SplitNotice(text string) (notice, rest string)
}

// SessionParams 是 Profile 对会话的贡献。
type SessionParams struct {
	CWD        string
	MCPServers []MCPServer
	// Meta 是 session/new 的 _meta。
	Meta map[string]any
	// Mode 在会话打开后经 session/set_config_option 设置。
	Mode string
}

// MCPServer 是 ACP 的 MCP Server 描述（仅支持 Streamable HTTP）。
type MCPServer struct {
	Type    string       `json:"type"`
	Name    string       `json:"name"`
	URL     string       `json:"url"`
	Headers []HTTPHeader `json:"headers,omitempty"`
}

// HTTPHeader 是 MCP Server 的一个请求头。
type HTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ToolView 是一次工具调用在宿主侧的样子。
type ToolView struct {
	Name    string
	Input   any
	Output  string
	IsError bool
	// Streaming 标记入参仍在流式到达。
	Streaming bool
	// Diffs 是本轮产生的文件变更块。
	Diffs []Diff
}

// Diff 是一个文件的变更摘要。
type Diff struct {
	Path string `json:"path"`
	Kind string `json:"kind,omitempty"`
	// Patch 是 unified diff 正文（可能为空，取决于 Agent 是否回传）。
	Patch string `json:"patch,omitempty"`
}

// ToolCall 是一次工具调用的累积状态。
type ToolCall struct {
	ID     string
	Name   string
	Title  string
	Kind   string
	Parent string
	Input  any
	Output string

	recorded   bool
	done       bool
	startedAt  time.Time
	progressAt time.Time
	diffs      []Diff
}

// ToolCallUpdate 是 session/update 里 tool_call / tool_call_update 的归一形态。
type ToolCallUpdate struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`
	Content    []ToolContent   `json:"content"`
	Meta       map[string]any  `json:"-"`
	// MetaRaw 是 _meta 原文，Profile 自行解释。
	MetaRaw json.RawMessage `json:"_meta"`
}

// ToolContent 是工具调用的一个内容块。
type ToolContent struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Path    string         `json:"path"`
	OldText string         `json:"oldText"`
	NewText string         `json:"newText"`
	Meta    map[string]any `json:"-"`
}

// UnmarshalJSON 保留内容块的 _meta（例如 diff 的 kind）。
func (c *ToolContent) UnmarshalJSON(data []byte) error {
	type alias ToolContent
	var raw struct {
		*alias
		Meta json.RawMessage `json:"_meta"`
	}
	raw.alias = (*alias)(c)
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.Meta) > 0 {
		var meta map[string]any
		if err := json.Unmarshal(raw.Meta, &meta); err == nil {
			c.Meta = meta
		}
	}
	return nil
}

// TurnEnd 是一轮结束时可用的信息。
type TurnEnd struct {
	StopReason string
	RPCCode    int
	RPCMessage string
	Messages   []AdapterMessage
	Text       string
	HadText    bool
}

// TurnVerdict 是 Profile 对一轮结束的裁定。零值由响应本身决定。
type TurnVerdict struct {
	Code     string
	Message  string
	Complete bool
}

// AdapterMessage 是一条扩展通知或 session 更新原文。
type AdapterMessage struct {
	Method string
	Params json.RawMessage
}

// 保证 codexProfile 实现 Profile。
var _ Profile = (*codexProfile)(nil)
