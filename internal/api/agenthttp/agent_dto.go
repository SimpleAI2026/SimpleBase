package agenthttp

import (
	"encoding/json"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/agentrun"
	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

type agentDTO struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Module        string   `json:"module"`
	Description   string   `json:"description"`
	SystemPrompt  string   `json:"system_prompt"`
	ToolIDs       []string `json:"tool_ids"`
	ModelOverride string   `json:"model_override,omitempty"`
	BuiltinKey    string   `json:"builtin_key,omitempty"`
	TeamEnabled   bool     `json:"team_enabled"`
	// IdentityMode 是身份模式（autonomous / delegated）；Framework 是执行内核（codex-acp）。
	IdentityMode string             `json:"identity_mode"`
	Framework    string             `json:"framework"`
	Guardrails   agentGuardrailsDTO `json:"guardrails"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

type threadDTO struct {
	ID                 string    `json:"id"`
	Title              string    `json:"title"`
	AgentID            string    `json:"agent_id,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	LastMessagePreview string    `json:"last_message_preview,omitempty"`
	// TagID 是工作台标签归属（planv6.7 AGC-NAV）；#对话 与旧会话为空。
	TagID string `json:"tag_id,omitempty"`
	// DispatchMode 为 "collaborative" 表示群会话（消息经 Plan 栅栏）；空为固定助手会话。
	DispatchMode string `json:"dispatch_mode,omitempty"`
	// ThreadKind 是会话类型（chat/alert/statistics/scheduled，v2 §5.3）；旧会话为空。
	ThreadKind string `json:"thread_kind,omitempty"`
}

type messageDTO struct {
	ID        string          `json:"id"`
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	AgentID   string          `json:"agent_id,omitempty"`
	Mentions  json.RawMessage `json:"mentions,omitempty"`
	ToolCalls json.RawMessage `json:"tool_calls,omitempty"`
	RunID     string          `json:"run_id,omitempty"`
	// RunStatus / ErrorCode 来自所属 run（BUG-06）：刷新后还原「已停止 / 失败」。
	RunStatus string `json:"run_status,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	// ErrorMessage 是所属 run 的脱敏错误详情：刷新后展示「运行失败: <具体错误>」。
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type runDTO struct {
	ID               string     `json:"id"`
	ThreadID         string     `json:"thread_id"`
	AgentID          string     `json:"agent_id"`
	Status           string     `json:"status"`
	Error            string     `json:"error,omitempty"`
	StartedAt        *time.Time `json:"started_at,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
	DurationMS       int64      `json:"duration_ms"`
	PromptTokens     int        `json:"prompt_tokens"`
	CompletionTokens int        `json:"completion_tokens"`
	ReasoningTokens  int        `json:"reasoning_tokens"`
	ToolCalls        int        `json:"tool_calls"`
	ErrorCode        string     `json:"error_code,omitempty"`
}

func toAgentDTO(a systemdb.CloudAgent) agentDTO {
	ids := a.ToolIDs
	if ids == nil {
		ids = []string{}
	}
	return agentDTO{
		ID: a.ID, Name: a.Name, Module: a.Module, Description: a.Description,
		SystemPrompt: a.SystemPrompt, ToolIDs: ids, ModelOverride: a.ModelOverride,
		BuiltinKey: a.BuiltinKey, TeamEnabled: a.TeamEnabled,
		IdentityMode: a.IdentityMode, Framework: a.Framework,
		Guardrails: toAgentGuardrailsDTO(a.Guardrails),
		CreatedAt:  a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func toThreadDTO(t systemdb.AgentThread) threadDTO {
	return threadDTO{ID: t.ID, Title: t.Title, AgentID: t.AgentID, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

// toThreadDTOWithWorkspace 在 threadDTO 基础上补工作台元数据（标签、调度模式、会话类型）。
// 一轮一助手的 "auto" 调度模式已下线：群会话只有 collaborative 一种写法，不再做读写折叠。
func toThreadDTOWithWorkspace(t systemdb.AgentThread, ws systemdb.AgentThreadWorkspace, threadKind string) threadDTO {
	dto := toThreadDTO(t)
	dto.TagID = ws.TagID
	dto.DispatchMode = ws.DispatchMode
	dto.ThreadKind = threadKind
	return dto
}

func toMessageDTO(m systemdb.AgentMessage) messageDTO {
	mentions := json.RawMessage(m.MentionsJSON)
	if len(mentions) == 0 {
		mentions = json.RawMessage("[]")
	}
	tools := json.RawMessage(m.ToolCallsJSON)
	if len(tools) == 0 {
		tools = json.RawMessage("[]")
	}
	return messageDTO{
		ID: m.ID, Role: m.Role, Content: m.Content, AgentID: m.AgentID,
		Mentions: mentions, ToolCalls: tools, RunID: m.RunID, CreatedAt: m.CreatedAt,
		RunStatus: m.RunStatus, ErrorCode: m.ErrorCode, ErrorMessage: m.ErrorMessage,
	}
}

// activeRunDTO 是「正在回复」指示所需的最小元数据，不含正文。
type activeRunDTO struct {
	RunID     string     `json:"run_id"`
	AgentID   string     `json:"agent_id"`
	ThreadID  string     `json:"thread_id"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

type approvalDTO struct {
	ID          string     `json:"id"`
	RunID       string     `json:"run_id"`
	CallID      string     `json:"call_id"`
	ThreadID    string     `json:"thread_id,omitempty"`
	AgentID     string     `json:"agent_id,omitempty"`
	ToolName    string     `json:"tool_name,omitempty"`
	Argv        []string   `json:"argv"`
	Message     string     `json:"message,omitempty"`
	Status      string     `json:"status"`
	InitiatorID string     `json:"initiator_id,omitempty"`
	ResolvedBy  string     `json:"resolved_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
}

func toApprovalDTO(a systemdb.AgentApproval) approvalDTO {
	argv := []string{}
	if a.ArgvJSON != "" {
		_ = json.Unmarshal([]byte(a.ArgvJSON), &argv)
	}
	d := approvalDTO{
		ID: a.ID, RunID: a.RunID, CallID: a.CallID, ThreadID: a.ThreadID, AgentID: a.AgentID,
		ToolName: a.ToolName, Argv: argv, Message: a.Message, Status: a.Status,
		InitiatorID: a.InitiatorID, ResolvedBy: a.ResolvedBy, CreatedAt: a.CreatedAt,
	}
	d.ExpiresAt = httpkit.TimePtr(a.ExpiresAt)
	d.ResolvedAt = httpkit.TimePtr(a.ResolvedAt)
	return d
}

// agentModelDTO 是 /agents/models 返回的单个模型（只含名字，无 base_url/key）。
type agentModelDTO struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

// —— 集群门户 / 全局运行流 / 单助手概览（fleet_handler.go 使用） ——

// agentDTO 的身份与护栏字段随 ACP 运行时一起下发：身份模式决定委托令牌口径，
// framework 标明执行内核，guardrails 是助手级护栏与并发上限。
type agentGuardrailsDTO struct {
	RepeatWarn     int `json:"repeat_warn"`
	RepeatPause    int `json:"repeat_pause"`
	MaxConcurrency int `json:"max_concurrency"`
	IdleTimeoutS   int `json:"idle_timeout_seconds"`
	HardTimeoutS   int `json:"hard_timeout_seconds"`
}

func toAgentGuardrailsDTO(g systemdb.AgentGuardrails) agentGuardrailsDTO {
	return agentGuardrailsDTO{
		RepeatWarn: g.RepeatWarn, RepeatPause: g.RepeatPause, MaxConcurrency: g.MaxConcurrency,
		IdleTimeoutS: g.IdleTimeoutSeconds, HardTimeoutS: g.HardTimeoutSeconds,
	}
}

// fleetStatsDTO 是窗口内的状态分布（集群 4 指标与单助手概览共用）。
type fleetStatsDTO struct {
	Total     int `json:"total"`
	Running   int `json:"running"`
	Queued    int `json:"queued"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
	Canceled  int `json:"canceled"`
}

func toFleetStatsDTO(s systemdb.AgentRunStats) fleetStatsDTO {
	return fleetStatsDTO{Total: s.Total, Running: s.Running, Queued: s.Queued,
		Completed: s.Completed, Failed: s.Failed, Canceled: s.Canceled}
}

// agentInsightDTO 是门户里单个助手的窗口内画像。
type agentInsightDTO struct {
	AgentID          string `json:"agent_id"`
	Name             string `json:"name"`
	Module           string `json:"module"`
	IdentityMode     string `json:"identity_mode"`
	Framework        string `json:"framework"`
	Runs             int    `json:"runs"`
	Active           int    `json:"active"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CachedTokens     int64  `json:"cached_tokens"`
	ReasoningTokens  int64  `json:"reasoning_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	AvgDurationMS    int64  `json:"avg_duration_ms"`
}

func toAgentInsightDTO(a agentrun.AgentInsight) agentInsightDTO {
	return agentInsightDTO{
		AgentID: a.AgentID, Name: a.Name, Module: a.Module,
		IdentityMode: a.IdentityMode, Framework: a.Framework,
		Runs: a.Runs, Active: a.Active,
		PromptTokens: a.PromptTokens, CompletionTokens: a.CompletionTokens,
		CachedTokens: a.CachedTokens, ReasoningTokens: a.ReasoningTokens,
		TotalTokens:   a.PromptTokens + a.CompletionTokens,
		AvgDurationMS: a.AvgDurationMS,
	}
}

// runListItemDTO 是全局运行流的一行：比 runDTO 多来源、发起人、模型与创建时间。
type runListItemDTO struct {
	runDTO
	Source       string    `json:"source"`
	InitiatorID  string    `json:"initiator_id,omitempty"`
	Model        string    `json:"model,omitempty"`
	CachedTokens int       `json:"cached_tokens"`
	CreatedAt    time.Time `json:"created_at"`
}

func toRunListItemDTO(r systemdb.AgentRun) runListItemDTO {
	return runListItemDTO{
		runDTO: toRunDTO(r), Source: r.Source, InitiatorID: r.InitiatorID,
		Model: r.Model, CachedTokens: r.CachedTokens, CreatedAt: r.CreatedAt,
	}
}

// durationBucketDTO 是耗时直方图的一个桶。
type durationBucketDTO struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// sourceCountDTO 是来源占比的一行。
type sourceCountDTO struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
}

// modelUsageDTO 是按模型聚合的 token 用量。
type modelUsageDTO struct {
	Model            string `json:"model"`
	Runs             int    `json:"runs"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CachedTokens     int64  `json:"cached_tokens"`
}

// agentOverviewDTO 是单助手详情页的概览。
type agentOverviewDTO struct {
	Agent         agentDTO            `json:"agent"`
	Stats         fleetStatsDTO       `json:"stats"`
	Runs          int                 `json:"runs"`
	Tokens        int64               `json:"tokens"`
	AvgDurationMS int64               `json:"avg_duration_ms"`
	Durations     []durationBucketDTO `json:"durations"`
	Sources       []sourceCountDTO    `json:"sources"`
	Models        []modelUsageDTO     `json:"models"`
}

func toAgentOverviewDTO(o agentrun.AgentOverview) agentOverviewDTO {
	out := agentOverviewDTO{
		Agent: toAgentDTO(o.Agent), Stats: toFleetStatsDTO(o.Stats),
		Runs: o.Usage.Runs, AvgDurationMS: o.Usage.AvgDurationMS,
		Tokens:    o.Usage.PromptTokens + o.Usage.CompletionTokens,
		Durations: make([]durationBucketDTO, 0, len(o.Durations)),
		Sources:   make([]sourceCountDTO, 0, len(o.Sources)),
		Models:    make([]modelUsageDTO, 0, len(o.Models)),
	}
	for _, b := range o.Durations {
		out.Durations = append(out.Durations, durationBucketDTO{Label: b.Label, Count: b.Count})
	}
	for _, s := range o.Sources {
		out.Sources = append(out.Sources, sourceCountDTO{Source: s.Source, Count: s.Count})
	}
	for _, m := range o.Models {
		out.Models = append(out.Models, modelUsageDTO{
			Model: m.Model, Runs: m.Runs, PromptTokens: m.PromptTokens,
			CompletionTokens: m.CompletionTokens, CachedTokens: m.CachedTokens,
		})
	}
	return out
}

func toRunDTO(r systemdb.AgentRun) runDTO {
	dto := runDTO{ID: r.ID, ThreadID: r.ThreadID, AgentID: r.AgentID, Status: r.Status, Error: r.Error,
		DurationMS: r.DurationMS, PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens,
		ReasoningTokens: r.ReasoningTokens, ToolCalls: r.ToolCalls, ErrorCode: r.ErrorCode}
	dto.StartedAt = httpkit.TimePtr(r.StartedAt)
	dto.FinishedAt = httpkit.TimePtr(r.FinishedAt)
	return dto
}
