// 文件说明：fleet_handler.go — 集群门户、全局运行流与单助手概览的只读入口 + 门户一键运行
//
// 用法
//
//	GET  /agents/insights?period=          集群 4 指标 + 按助手分布 + 实时队列
//	GET  /agent-runs?agent_id&status&source&q&limit&offset   全局运行流
//	GET  /agents/:agentID/overview?period= 单助手概览（耗时直方图 / 来源占比 / 模型用量）
//	GET  /agents/:agentID/runs?status      单助手运行列表 + 状态计数
//	POST /agents/:agentID/runs             门户一键运行（内部建会话 + run）
//	GET  /agent-runs/:runID                单 run 详情
//
// 调用架构
//
//	[上游] internal/api（routes_agent.go 挂载，全部 require / writeGate 由路由块负责）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/agenthttp/fleet_handler.go
//	         │ 依赖
//	         ▼
//	[下游] internal/agentrun（查询与启动用例）、internal/api/httpkit（错误协议与项目上下文）
//	[同包] agent_dto.go（DTO 换算）, agent_handler.go, agent_run_handler.go
//
// 主要符号
//
//	(h *CloudAgentHandler) AgentInsights / ListAgentRuns / AgentOverview /
//	ListAgentRunsForAgent / StartAgentRun / GetAgentRun
//	parsePeriod(raw string) (time.Time, error)
//
// 入口只做解析、鉴权与 DTO 映射；窗口聚合与状态计数在 internal/agentrun（fleet.go）。
package agenthttp

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/linkxzhou/SimpleBase/internal/agentrun"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// parsePeriod 把 period 查询参数换算成窗口起点；空值按 24h，all 表示不设窗口。
func parsePeriod(raw string) (time.Time, error) {
	now := time.Now().UTC()
	switch strings.TrimSpace(raw) {
	case "", "24h":
		return now.Add(-24 * time.Hour), nil
	case "1h":
		return now.Add(-time.Hour), nil
	case "7d":
		return now.Add(-7 * 24 * time.Hour), nil
	case "30d":
		return now.Add(-30 * 24 * time.Hour), nil
	case "all":
		return time.Time{}, nil
	default:
		return time.Time{}, echo.NewHTTPError(http.StatusBadRequest, "invalid period")
	}
}

// parsePaging 解析 limit / offset；缺省 50 / 0，上限 200。
func parsePaging(c echo.Context) (int, int, error) {
	limit, offset := 50, 0
	if raw := strings.TrimSpace(c.QueryParam("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			return 0, 0, echo.NewHTTPError(http.StatusBadRequest, "invalid limit")
		}
		limit = n
	}
	if raw := strings.TrimSpace(c.QueryParam("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return 0, 0, echo.NewHTTPError(http.StatusBadRequest, "invalid offset")
		}
		offset = n
	}
	return limit, offset, nil
}

// requireService 统一处理「应用服务未装配」的 503。
func (h *CloudAgentHandler) requireService(c echo.Context) error {
	if h.svc == nil {
		return httpkit.WriteError(c, agentrun.ErrStoreUnavailable)
	}
	return nil
}

// AgentInsights 返回集群门户的窗口内汇总。
func (h *CloudAgentHandler) AgentInsights(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		since, err := parsePeriod(c.QueryParam("period"))
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		insights, err := h.svc.FleetInsights(c.Request().Context(), pc.ID, since)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		agents := make([]agentInsightDTO, 0, len(insights.Agents))
		for _, a := range insights.Agents {
			agents = append(agents, toAgentInsightDTO(a))
		}
		queue := make([]runListItemDTO, 0, len(insights.Queue))
		for _, r := range insights.Queue {
			queue = append(queue, toRunListItemDTO(r))
		}
		return c.JSON(http.StatusOK, map[string]any{
			"period":       strings.TrimSpace(c.QueryParam("period")),
			"stats":        toFleetStatsDTO(insights.Stats),
			"agent_count":  insights.AgentCount,
			"tokens":       insights.Tokens,
			"success_rate": insights.SuccessRate,
			"agents":       agents,
			"queue":        queue,
		})
	})
}

// ListAgentRuns 返回全局运行流（跨助手），带同条件总数。
func (h *CloudAgentHandler) ListAgentRuns(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		limit, offset, err := parsePaging(c)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		page, err := h.svc.ListRuns(c.Request().Context(), agentrun.RunQuery{
			ProjectID: pc.ID,
			AgentID:   c.QueryParam("agent_id"),
			Status:    c.QueryParam("status"),
			Source:    c.QueryParam("source"),
			Query:     c.QueryParam("q"),
			Limit:     limit,
			Offset:    offset,
		})
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		out := make([]runListItemDTO, 0, len(page.Runs))
		for _, r := range page.Runs {
			out = append(out, toRunListItemDTO(r))
		}
		return c.JSON(http.StatusOK, map[string]any{"runs": out, "total": page.Total, "limit": limit, "offset": offset})
	})
}

// ListAgentRunsForAgent 返回单助手的运行列表与窗口内状态计数。
func (h *CloudAgentHandler) ListAgentRunsForAgent(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		agentID := c.Param("agentID")
		limit, offset, err := parsePaging(c)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		page, err := h.svc.ListRuns(c.Request().Context(), agentrun.RunQuery{
			ProjectID: pc.ID, AgentID: agentID, Status: c.QueryParam("status"),
			Limit: limit, Offset: offset,
		})
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		stats, err := h.svc.RunStats(c.Request().Context(), pc.ID, agentID, time.Time{})
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		out := make([]runListItemDTO, 0, len(page.Runs))
		for _, r := range page.Runs {
			out = append(out, toRunListItemDTO(r))
		}
		return c.JSON(http.StatusOK, map[string]any{"runs": out, "total": page.Total, "stats": toFleetStatsDTO(stats)})
	})
}

// AgentOverview 返回单助手详情页的概览数据。
func (h *CloudAgentHandler) AgentOverview(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		since, err := parsePeriod(c.QueryParam("period"))
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		overview, err := h.svc.AgentOverview(c.Request().Context(), pc.ID, c.Param("agentID"), since)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusOK, toAgentOverviewDTO(overview))
	})
}

// GetAgentRun 返回单 run 详情（run 行 + 所属会话标题）。
func (h *CloudAgentHandler) GetAgentRun(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		run, err := h.svc.GetRun(c.Request().Context(), pc.ID, c.Param("runID"))
		if err != nil {
			return httpkit.WriteError(c, agentrun.ErrRunNotFound)
		}
		out := toRunListItemDTO(run)
		if thread, terr := h.store.GetAgentThread(c.Request().Context(), pc.ID, run.ThreadID); terr == nil {
			return c.JSON(http.StatusOK, map[string]any{"run": out, "thread": toThreadDTO(thread)})
		}
		return c.JSON(http.StatusOK, map[string]any{"run": out})
	})
}

// StartAgentRun 是门户的一键运行：内部建会话并落 run，随后按 stream 走 SSE 或同步等待。
func (h *CloudAgentHandler) StartAgentRun(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.requireService(c); err != nil {
			return err
		}
		var body struct {
			Content string `json:"content"`
			Stream  bool   `json:"stream"`
		}
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		d, err := h.svc.StartAgentRun(c.Request().Context(), agentrun.AgentRunInput{
			ProjectID: pc.ID, AgentID: c.Param("agentID"),
			Principal: httpkit.PrincipalOf(c), Content: body.Content, Stream: body.Stream,
		})
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		if body.Stream {
			return h.streamRun(c, c.Request().Context(), pc.ID, d.Run, d.Agent, d.Request, false)
		}
		return h.completeRun(c, c.Request().Context(), d)
	})
}
