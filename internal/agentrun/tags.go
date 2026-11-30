// 文件说明：tags.go — 工作台标签（群）的领域默认值与解析
//
// 用法
//
//	agentrun.BuiltinAgentTagDefaults()                                  // 预置群的内置默认配置
//	agentrun.BuiltinAgentTagName(key)                                   // 预置群的固定显示名
//	agentrun.GeneralAgentTag(projectID, agents)                         // 未保存过配置时的 #通用 默认值
//	(s *Service) ResolveAgentTag(ctx, projectID, id)                    // 按 ID 解析：预置群无覆盖行时回退内置默认
//
// 调用架构
//
//	[上游] internal/api（标签 / 会话 / 群 / 定时任务 handler）、internal/agentrun（群引擎、群定时）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/tags.go
//	         │ 依赖
//	         ▼
//	[下游] internal/systemdb（行类型与预置键）
//	[同包] group_engine.go, cron.go
//
// 主要符号
//
//	BuiltinAgentTagDefaults() map[string]systemdb.AgentTagConfig
//	BuiltinAgentTagName(key string) string
//	GeneralAgentTag(projectID string, agents []systemdb.CloudAgent) systemdb.AgentTag
//	(s *Service) ResolveAgentTag(ctx context.Context, projectID, id string) (systemdb.AgentTag, error)
//
// 归属（internal-ddd-hexagonal-implementation-plan §3.2）：标签是 Agent 协作上下文的领域概念，
// 「预置群恒存在」的解析规则只有这一份实现，入口与群引擎共用。

package agentrun

import (
	"context"
	"database/sql"
	"errors"

	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

// BuiltinAgentTagDefaults 返回预置群的内置默认配置（builtin_key 引用助手，
// 读取时由 ResolveAgentTag 解析为本项目助手 ID）。
func BuiltinAgentTagDefaults() map[string]systemdb.AgentTagConfig {
	return map[string]systemdb.AgentTagConfig{
		systemdb.AgentTagGeneral: {
			RoutingPrompt: "根据用户目标选择最合适的助手；需要多个模块时拆分任务并汇总结果。",
		},
		systemdb.AgentTagAlerts: {
			AgentIDs: []string{"logs", "general"},
			Prompts: []systemdb.AgentTagPrompt{
				{ID: "alerts-p1", Title: "最近 1 小时有哪些错误日志", Content: "最近 1 小时有哪些错误日志？"},
				{ID: "alerts-p2", Title: "按级别统计今天的日志", Content: "按级别统计今天的日志。"},
				{ID: "alerts-p3", Title: "找出最近最频繁的错误", Content: "找出最近 24 小时最频繁的错误并给出排查顺序。"},
			},
			RoutingPrompt: "错误日志检索与级别统计优先交给日志助手；只有跨模块影响分析或处置汇总时才交给通用助手，" +
				"简单日志查询不要同时分派两个助手；涉及线上变更或需要人工确认时交给人。",
			FallbackAgentID: "general",
		},
		systemdb.AgentTagStats: {
			AgentIDs: []string{"database", "kv", "s3", "general"},
			Prompts: []systemdb.AgentTagPrompt{
				{ID: "stats-p1", Title: "统计各表的行数", Content: "统计各表的行数。"},
				{ID: "stats-p2", Title: "查看 KV 键数量与缓存统计", Content: "查看 KV 键数量与缓存统计。"},
				{ID: "stats-p3", Title: "按扩展名统计对象文件", Content: "按扩展名统计对象存储文件数量与总大小。"},
			},
			RoutingPrompt: "表结构与表数据统计交给数据库助手，KV 统计交给 KV 助手，对象存储统计交给 S3 助手；" +
				"跨数据源汇总才交给通用助手，简单单域查询不要同时分派多个助手。",
			FallbackAgentID: "general",
		},
		systemdb.AgentTagScheduled: {
			AgentIDs: []string{"cron", "general"},
			Prompts: []systemdb.AgentTagPrompt{
				{ID: "sched-p1", Title: "创建定时任务", Content: "创建一个每小时运行一次的定时任务，先列出可调用的云函数并让我选择。"},
				{ID: "sched-p2", Title: "当前定时任务有哪些", Content: "列出当前项目的定时任务、调度配置和下次执行时间。"},
				{ID: "sched-p3", Title: "查看最近运行记录", Content: "查看定时任务最近的运行记录，列出失败与异常。"},
			},
			RoutingPrompt: "定时任务配置与运行记录优先交给定时任务助手；跨模块摘要才交给通用助手，" +
				"简单单域查询不要同时分派多个助手，不要生成人工任务。",
			FallbackAgentID: "general",
			HumanPolicy:     systemdb.HumanPolicyDisabled,
		},
	}
}

// GeneralAgentTag 返回未保存过配置时的 #通用 默认值：项目全部可用助手（通用助手作回退）。
func GeneralAgentTag(projectID string, agents []systemdb.CloudAgent) systemdb.AgentTag {
	cfg := BuiltinAgentTagDefaults()[systemdb.AgentTagGeneral]
	cfg.AgentIDs = make([]string, 0, len(agents))
	for _, agent := range agents {
		cfg.AgentIDs = append(cfg.AgentIDs, agent.ID)
		if agent.BuiltinKey == systemdb.AgentTagGeneral {
			cfg.FallbackAgentID = agent.ID
		}
	}
	return systemdb.AgentTag{
		ID: systemdb.AgentTagGeneral, ProjectID: projectID, BuiltinKey: systemdb.AgentTagGeneral,
		Name: BuiltinAgentTagName(systemdb.AgentTagGeneral), Config: cfg,
	}
}

// BuiltinAgentTagName 返回预置群的固定显示名（实际本地化由前端完成）。
func BuiltinAgentTagName(key string) string {
	switch key {
	case systemdb.AgentTagGeneral:
		return "通用"
	case systemdb.AgentTagAlerts:
		return "告警"
	case systemdb.AgentTagStats:
		return "统计"
	case systemdb.AgentTagScheduled:
		return "定时"
	}
	return key
}

// ResolveAgentTag 按 ID 取标签：预置群恒存在——无覆盖行时解析内置默认成员与兜底
// （Persisted=false，Version=0）；自定义标签需存在且未归档。入口的标签 / 会话 / 群管理与群引擎共用。
func (s *Service) ResolveAgentTag(ctx context.Context, projectID, id string) (systemdb.AgentTag, error) {
	if systemdb.IsBuiltinAgentTag(id) {
		t, err := s.ports.Tags.GetAgentTagRow(ctx, projectID, id)
		if err == nil {
			return t, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return systemdb.AgentTag{}, err
		}
		agents, err := s.ports.Agents.ListCloudAgents(ctx, projectID)
		if err != nil {
			return systemdb.AgentTag{}, err
		}
		return s.defaultAgentTag(projectID, id, agents), nil
	}
	t, err := s.ports.Tags.GetAgentTagRow(ctx, projectID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return systemdb.AgentTag{}, systemdb.ErrAgentTagNotFound
	}
	return t, err
}

func (s *Service) defaultAgentTag(projectID, key string, agents []systemdb.CloudAgent) systemdb.AgentTag {
	cfg := BuiltinAgentTagDefaults()[key]
	if key == systemdb.AgentTagGeneral {
		cfg.AgentIDs = make([]string, 0, len(agents))
		for _, agent := range agents {
			cfg.AgentIDs = append(cfg.AgentIDs, agent.ID)
		}
		cfg.FallbackAgentID = systemdb.AgentTagGeneral
	}
	byID := make(map[string]systemdb.CloudAgent, len(agents))
	byKey := make(map[string]systemdb.CloudAgent, len(agents))
	for _, agent := range agents {
		byID[agent.ID] = agent
		if agent.BuiltinKey != "" {
			byKey[agent.BuiltinKey] = agent
		}
	}
	resolve := func(ref string) (systemdb.CloudAgent, bool) {
		if agent, ok := byID[ref]; ok {
			return agent, true
		}
		agent, ok := byKey[ref]
		return agent, ok
	}
	resolved := make([]string, 0, len(cfg.AgentIDs))
	members := make(map[string]bool, len(cfg.AgentIDs))
	for _, ref := range cfg.AgentIDs {
		agent, ok := resolve(ref)
		if !ok || members[agent.ID] || !workspaceAgentAvailable(s.cfg, agent) {
			continue
		}
		members[agent.ID] = true
		resolved = append(resolved, agent.ID)
	}
	cfg.AgentIDs = resolved
	fallbackRef := cfg.FallbackAgentID
	cfg.FallbackAgentID = ""
	if agent, ok := resolve(fallbackRef); ok && members[agent.ID] {
		cfg.FallbackAgentID = agent.ID
	}
	return systemdb.AgentTag{
		ID: key, ProjectID: projectID, BuiltinKey: key,
		Name: BuiltinAgentTagName(key), Config: cfg, Version: 0, Persisted: false,
	}
}

func workspaceAgentAvailable(cfg Config, agent systemdb.CloudAgent) bool {
	if (agent.Module == agentbridge.ModuleKV || agent.Module == agentbridge.ModuleGoFunction || agent.Module == agentbridge.ModuleCron) && !cfg.SkillsCLI {
		return false
	}
	return agent.Module != agentbridge.ModuleSandbox || cfg.Sandbox
}
