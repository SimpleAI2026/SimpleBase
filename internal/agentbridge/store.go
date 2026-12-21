// 文件说明：store.go — internal/agentbridge 中 LogAccess、NewLogAccess 等符号的实现
//
// 用法
//
//	NewLogAccess(store *systemdb.Store) *LogAccess
//	(l *LogAccess) SearchLogs(ctx context.Context, projectID, level, q string, limit ...  // SearchLogs 查询项目日志
//	(l *LogAccess) LevelStats(ctx context.Context, projectID string) ...  // LevelStats 按 level 统计
//	同包调用：LogAccess → principal.go；SettingsAccess → principal.go
//
// 调用架构
//
//	[上游] internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/store.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent, internal/systemdb
//	[同包] cli.go, command.go, cron_agent.go, delegation.go, errors.go 等 6 个
//	[关键引用] LogAccess ← principal.go
//
// 主要符号
//
//	type LogAccess struct {…}
//	NewLogAccess(store *systemdb.Store) *LogAccess
//	(l *LogAccess) SearchLogs(ctx context.Context, projectID, level, q string, limit ...
//	(l *LogAccess) LevelStats(ctx context.Context, projectID string) ...
//	type SettingsAccess struct {…}
//	NewSettingsAccess(store *systemdb.Store) *SettingsAccess
//	... 另有 1 个顶层符号

package agentbridge

import (
	"context"
	"strings"

	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

// LogAccess adapts systemdb log queries to the host LogReader port.
// 保持原有只读语义与 admin 项目不过滤 project 的行为（由 Store 内部处理）。
type LogAccess struct{ store *systemdb.Store }

// NewLogAccess 包装 systemdb 日志查询；store 为 nil 时返回 nil（调用方按
// 「日志未配置」处理，与迁移前一致）。
func NewLogAccess(store *systemdb.Store) *LogAccess {
	if store == nil {
		return nil
	}
	return &LogAccess{store: store}
}

// SearchLogs 查询项目日志。
func (l *LogAccess) SearchLogs(ctx context.Context, projectID, level, q string, limit int) ([]LogEvent, error) {
	rows, err := l.store.QueryLogs(ctx, systemdb.LogQuery{ProjectID: projectID, Level: level, Q: q, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]LogEvent, 0, len(rows))
	for _, e := range rows {
		out = append(out, LogEvent{
			ID:         e.ID,
			ProjectID:  e.ProjectID,
			Level:      e.Level,
			Logger:     e.Logger,
			Message:    e.Message,
			FieldsJSON: e.FieldsJSON,
			RequestID:  e.RequestID,
			OccurredAt: e.OccurredAt,
		})
	}
	return out, nil
}

// LevelStats 按 level 统计。
func (l *LogAccess) LevelStats(ctx context.Context, projectID string) ([]LogLevelCount, error) {
	stats, err := l.store.LogLevelStats(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]LogLevelCount, 0, len(stats))
	for _, s := range stats {
		out = append(out, LogLevelCount{Level: s.Level, Count: s.Count})
	}
	return out, nil
}

// SettingsAccess adapts sys_llm_settings to the host SettingsReader port.
//
// 密钥口径：这里的 APIKey / BaseURL 只用于解析本轮模型出口（modelendpoint.go）
// 并把凭据注入 codex-acp 子进程环境（runtime_provider.go 的 SecretEnv）；
// 不回传 API、不落日志、不进 argv / config.toml / 错误文案。
type SettingsAccess struct {
	store    *systemdb.Store
	fallback LLMSettings
}

// WithInstanceDefault 注入实例级（.env / config）模型兜底：项目未配置密钥时使用。
// 兜底不带供应商名，使 auto 模式走网关（网关用同一实例供应商），避免误判直连 Responses API。
func (s *SettingsAccess) WithInstanceDefault(model, baseURL, apiKey string) *SettingsAccess {
	if s == nil {
		return nil
	}
	s.fallback = LLMSettings{DefaultModel: strings.TrimSpace(model), BaseURL: strings.TrimSpace(baseURL), APIKey: strings.TrimSpace(apiKey)}
	return s
}

// NewSettingsAccess 包装项目 LLM 设置；store 为 nil 时返回 nil。
func NewSettingsAccess(store *systemdb.Store) *SettingsAccess {
	if store == nil {
		return nil
	}
	return &SettingsAccess{store: store}
}

// LLMSettings 返回项目默认模型。
func (s *SettingsAccess) LLMSettings(ctx context.Context, projectID string) (LLMSettings, error) {
	st, err := s.store.GetLLMSettings(ctx, projectID)
	if err != nil {
		return LLMSettings{}, err
	}
	out := LLMSettings{
		ProjectID:       st.ProjectID,
		DefaultProvider: st.DefaultProvider,
		DefaultModel:    st.DefaultModel,
		BaseURL:         st.BaseURL,
		APIKey:          st.APIKey,
	}
	if strings.TrimSpace(out.APIKey) == "" && s.fallback.APIKey != "" {
		out.DefaultProvider = ""
		out.BaseURL = s.fallback.BaseURL
		out.APIKey = s.fallback.APIKey
		if strings.TrimSpace(out.DefaultModel) == "" {
			out.DefaultModel = s.fallback.DefaultModel
		}
	}
	return out, nil
}
