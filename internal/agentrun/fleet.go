// 文件说明：fleet.go — 集群门户、全局运行流与单助手概览的只读查询用例
//
// 用法
//
//	page, err := svc.ListRuns(ctx, agentrun.RunQuery{ProjectID: pid, Status: "failed", Limit: 50})
//	insights, err := svc.FleetInsights(ctx, pid, since)
//	overview, err := svc.AgentOverview(ctx, pid, agentID, since)
//
// 调用架构
//
//	[上游] internal/api/agenthttp（fleet_handler.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/fleet.go
//	         │ 依赖
//	         ▼
//	[下游] internal/systemdb（经 RunStore / AgentCatalog 窄端口）
//	[同包] ports.go（DTO 与查询辅助）, service.go, run.go（GetRun / RunStats）
//
// 主要符号
//
//	(s *Service) ListRuns
//	(s *Service) FleetInsights
//	(s *Service) AgentOverview
//
// 只读：不做状态迁移、不触发执行；窗口内统计一律只算已结束 run（queued / running 由队列单独给出）。
// DTO 与行类型的换算集中在 ports.go，本文件因此不直接 import systemdb（架构门禁基线只降不升）。

package agentrun

import (
	"context"
	"time"
)

// ListRuns 按条件分页列出项目内的 run（全局运行监控流）。
func (s *Service) ListRuns(ctx context.Context, q RunQuery) (RunPage, error) {
	if s.ports.Runs == nil {
		return RunPage{}, ErrStoreUnavailable
	}
	filter := runFilter(q)
	runs, err := s.ports.Runs.ListAgentRunsFiltered(ctx, q.ProjectID, filter)
	if err != nil {
		return RunPage{}, err
	}
	total, err := s.ports.Runs.CountAgentRunsFiltered(ctx, q.ProjectID, filter)
	if err != nil {
		return RunPage{}, err
	}
	return RunPage{Runs: runs, Total: total}, nil
}

// FleetInsights 汇总集群门户所需的窗口内指标：状态分布、token、按助手分布与实时队列。
func (s *Service) FleetInsights(ctx context.Context, projectID string, since time.Time) (FleetInsights, error) {
	var out FleetInsights
	out.Since = since
	if s.ports.Runs == nil || s.ports.Agents == nil {
		return out, ErrStoreUnavailable
	}
	stats, err := s.ports.Runs.AgentRunStatsFor(ctx, projectID, "", since)
	if err != nil {
		return out, err
	}
	out.Stats = stats
	usageRows, err := s.ports.Runs.AgentRunUsageByAgent(ctx, projectID, since)
	if err != nil {
		return out, err
	}
	queue, err := s.ports.Runs.ListActiveAgentRuns(ctx, projectID)
	if err != nil {
		return out, err
	}
	out.Queue = queue
	agents, err := s.ports.Agents.ListCloudAgents(ctx, projectID)
	if err != nil {
		return out, err
	}
	out.AgentCount = len(agents)
	usage := usageIndex(usageRows)
	for _, u := range usageRows {
		out.Tokens += u.PromptTokens + u.CompletionTokens
	}
	active := activeCountByAgent(queue)
	out.Agents = make([]AgentInsight, 0, len(agents))
	for _, agent := range agents {
		u := usage[agent.ID]
		out.Agents = append(out.Agents, AgentInsight{
			AgentID: agent.ID, Name: agent.Name, Module: agent.Module,
			IdentityMode: agent.IdentityMode, Framework: agent.Framework,
			Runs: u.Runs, Active: active[agent.ID],
			PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens,
			CachedTokens: u.CachedTokens, ReasoningTokens: u.ReasoningTokens,
			AvgDurationMS: u.AvgDurationMS,
		})
	}
	if finished := stats.Completed + stats.Failed; finished > 0 {
		out.SuccessRate = float64(stats.Completed) / float64(finished)
	}
	return out, nil
}

// AgentOverview 汇总单助手详情页的概览数据（助手不存在时返回 InvalidError）。
func (s *Service) AgentOverview(ctx context.Context, projectID, agentID string, since time.Time) (AgentOverview, error) {
	var out AgentOverview
	if s.ports.Runs == nil || s.ports.Agents == nil {
		return out, ErrStoreUnavailable
	}
	agent, err := s.ports.Agents.GetCloudAgent(ctx, projectID, agentID)
	if err != nil {
		return out, &InvalidError{Message: "agent not found"}
	}
	out.Agent = agent
	if out.Stats, err = s.ports.Runs.AgentRunStatsFor(ctx, projectID, agentID, since); err != nil {
		return out, err
	}
	usageRows, err := s.ports.Runs.AgentRunUsageByAgent(ctx, projectID, since)
	if err != nil {
		return out, err
	}
	out.Usage = usageFor(usageRows, agentID)
	if out.Durations, err = s.ports.Runs.AgentRunDurationBuckets(ctx, projectID, agentID, since); err != nil {
		return out, err
	}
	if out.Sources, err = s.ports.Runs.AgentRunSourceCounts(ctx, projectID, agentID, since); err != nil {
		return out, err
	}
	if out.Models, err = s.ports.Runs.AgentRunModelUsage(ctx, projectID, agentID, since); err != nil {
		return out, err
	}
	return out, nil
}
