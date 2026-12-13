package agenthttp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/gocloudagent/mcp"
	"github.com/linkxzhou/SimpleBase/godatabase"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

func (h *CloudAgentHandler) ensureAgents(ctx context.Context, projectID string) error {
	if h.store == nil {
		return systemdb.ErrUnavailable
	}
	return h.store.SeedDefaultCloudAgentsWithCapabilities(ctx, projectID, h.sandboxAvailable(), h.skillsCLI())
}

func (h *CloudAgentHandler) ListModules(c echo.Context) error {
	modules := agentbridge.Modules(h.sandboxAvailable())
	if !h.skillsCLI() {
		available := modules[:0]
		for _, module := range modules {
			switch module.ID {
			case agentbridge.ModuleKV, agentbridge.ModuleGoFunction, agentbridge.ModuleCron:
				continue
			}
			available = append(available, module)
		}
		modules = available
	}
	return c.JSON(http.StatusOK, map[string]any{"modules": modules})
}

func (h *CloudAgentHandler) ListAgents(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if h.writable {
			if err := h.ensureAgents(c.Request().Context(), pc.ID); err != nil {
				return httpkit.WriteError(c, err)
			}
		}
		list, err := h.store.ListCloudAgents(c.Request().Context(), pc.ID)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		out := make([]agentDTO, 0, len(list))
		for _, a := range list {
			out = append(out, toAgentDTO(a))
		}
		return c.JSON(http.StatusOK, map[string]any{"agents": out})
	})
}

type upsertAgentBody struct {
	Name          string   `json:"name"`
	Module        string   `json:"module"`
	Description   string   `json:"description"`
	SystemPrompt  string   `json:"system_prompt"`
	ToolIDs       []string `json:"tool_ids"`
	ModelOverride *string  `json:"model_override"`
	TeamEnabled   *bool    `json:"team_enabled"`
	// IdentityMode / Guardrails 是 ACP 运行时新增的助手配置：身份模式决定委托令牌口径，
	// 护栏决定重复调用阈值与并发上限（缺省不改动）。
	IdentityMode *string             `json:"identity_mode"`
	Guardrails   *agentGuardrailsDTO `json:"guardrails"`
}

func (h *CloudAgentHandler) denyReadonly(c echo.Context) error {
	if !h.writable {
		return httpkit.WriteError(c, godatabase.ErrWriterUnavailable)
	}
	return nil
}

func (h *CloudAgentHandler) CreateAgent(c echo.Context) error {
	if err := h.denyReadonly(c); err != nil {
		return err
	}
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		var body upsertAgentBody
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		principal := httpkit.PrincipalOf(c)
		a, err := h.validateAgentCapabilities(pc.ID, body, systemdb.CloudAgent{}, principal)
		if err != nil {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		created, err := h.store.CreateCloudAgent(c.Request().Context(), a)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusCreated, toAgentDTO(created))
	})
}

func (h *CloudAgentHandler) GetAgent(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		a, err := h.store.GetCloudAgent(c.Request().Context(), pc.ID, c.Param("agentID"))
		if errors.Is(err, sql.ErrNoRows) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "agent not found"))
		}
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusOK, toAgentDTO(a))
	})
}

func (h *CloudAgentHandler) PatchAgent(c echo.Context) error {
	if err := h.denyReadonly(c); err != nil {
		return err
	}
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		cur, err := h.store.GetCloudAgent(c.Request().Context(), pc.ID, c.Param("agentID"))
		if errors.Is(err, sql.ErrNoRows) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "agent not found"))
		}
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		var body upsertAgentBody
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		principal := httpkit.PrincipalOf(c)
		next, err := h.validateAgentCapabilities(pc.ID, body, cur, principal)
		if err != nil {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		next.ID = cur.ID
		updated, err := h.store.UpdateCloudAgent(c.Request().Context(), next)
		if errors.Is(err, sql.ErrNoRows) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "agent not found"))
		}
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusOK, toAgentDTO(updated))
	})
}

func (h *CloudAgentHandler) DeleteAgent(c echo.Context) error {
	if err := h.denyReadonly(c); err != nil {
		return err
	}
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		if err := h.store.ArchiveCloudAgent(c.Request().Context(), pc.ID, c.Param("agentID")); errors.Is(err, sql.ErrNoRows) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "agent not found"))
		} else if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	})
}

// validateAgentCapabilities 在 normalizeAgent 之上叠加宿主能力校验：云沙盒未启用时拒绝 sandbox 模块
// 与沙盒工具（cloud-agent-sandbox-plan §7）。
func (h *CloudAgentHandler) validateAgentCapabilities(projectID string, body upsertAgentBody, cur systemdb.CloudAgent, p auth.Principal) (systemdb.CloudAgent, error) {
	a, err := normalizeAgent(projectID, body, cur)
	if err != nil {
		return systemdb.CloudAgent{}, err
	}
	if (a.Module == agentbridge.ModuleKV || a.Module == agentbridge.ModuleGoFunction || a.Module == agentbridge.ModuleCron) && (!h.skillsCLI()) {
		return systemdb.CloudAgent{}, errors.New("this module requires CLI skills")
	}
	if !h.sandboxAvailable() {
		if strings.EqualFold(a.Module, agentbridge.ModuleSandbox) {
			return systemdb.CloudAgent{}, errors.New("sandbox is not enabled; sandbox module is unavailable")
		}
		for _, id := range a.ToolIDs {
			if agentbridge.IsSandboxTool(id) {
				return systemdb.CloudAgent{}, errors.New("sandbox is not enabled; sandbox tools are unavailable")
			}
		}
	}
	// MCP 引用需要宿主装配了连接器，否则保存后 run 会直接报错（planv6.2 §4.1）。
	if agentbridge.HasMCPTools(a.ToolIDs) && !h.caps().MCPConfigured {
		return systemdb.CloudAgent{}, errors.New("mcp is not enabled; remove mcp: tool ids from this agent")
	}
	return a, nil
}

func normalizeAgent(projectID string, body upsertAgentBody, cur systemdb.CloudAgent) (systemdb.CloudAgent, error) {
	a := cur
	a.ProjectID = projectID
	if body.Name != "" {
		a.Name = strings.TrimSpace(body.Name)
	}
	if body.Module != "" {
		a.Module = strutil.Normalize(body.Module)
	}
	if body.Description != "" || cur.ID == "" {
		a.Description = body.Description
	}
	if body.SystemPrompt != "" || cur.ID == "" {
		a.SystemPrompt = body.SystemPrompt
	}
	if body.ToolIDs != nil {
		a.ToolIDs = body.ToolIDs
	}
	if body.ModelOverride != nil {
		a.ModelOverride = strings.TrimSpace(*body.ModelOverride)
	}
	if body.TeamEnabled != nil {
		a.TeamEnabled = *body.TeamEnabled
	}
	if body.IdentityMode != nil {
		mode := strings.TrimSpace(*body.IdentityMode)
		if mode != systemdb.AgentIdentityAutonomous && mode != systemdb.AgentIdentityDelegated {
			return systemdb.CloudAgent{}, errors.New("identity_mode must be autonomous or delegated")
		}
		a.IdentityMode = mode
	}
	if body.Guardrails != nil {
		g := systemdb.AgentGuardrails{
			RepeatWarn: body.Guardrails.RepeatWarn, RepeatPause: body.Guardrails.RepeatPause,
			MaxConcurrency:     body.Guardrails.MaxConcurrency,
			IdleTimeoutSeconds: body.Guardrails.IdleTimeoutS, HardTimeoutSeconds: body.Guardrails.HardTimeoutS,
		}
		if err := validateGuardrails(g); err != nil {
			return systemdb.CloudAgent{}, err
		}
		a.Guardrails = g
	}
	if strings.TrimSpace(a.Name) == "" {
		return systemdb.CloudAgent{}, errors.New("name is required")
	}
	if a.Module == "" {
		a.Module = agentbridge.ModuleGeneral
	}
	if !agentbridge.KnownModule(a.Module) {
		return systemdb.CloudAgent{}, errors.New("unknown module")
	}
	if a.ToolIDs == nil {
		a.ToolIDs = agentbridge.DefaultToolsForModule(a.Module)
	}
	filtered := make([]string, 0, len(a.ToolIDs))
	for _, id := range a.ToolIDs {
		if agentbridge.KnownTool(id) {
			filtered = append(filtered, id)
			continue
		}
		// mcp: 引用（planv6.2 §3.2）：格式非法直接 400，不静默丢弃——
		// 静默丢弃会让用户以为能力已启用，实际没有。
		if agentbridge.HasMCPTools([]string{id}) {
			if _, _, ok := mcp.ParseToolID(id); !ok {
				return systemdb.CloudAgent{}, fmt.Errorf("invalid mcp tool id: %s", id)
			}
			filtered = append(filtered, id)
		}
	}
	a.ToolIDs = filtered
	return a, nil
}

// validateGuardrails 校验护栏阈值：告警/暂停必须是正数且暂停大于告警，
// 并发上限 1-50，超时非负（0 表示沿用实例默认）。
func validateGuardrails(g systemdb.AgentGuardrails) error {
	if g.RepeatWarn < 0 || g.RepeatPause < 0 {
		return errors.New("guardrails repeat thresholds must not be negative")
	}
	if g.RepeatWarn > 0 && g.RepeatPause > 0 && g.RepeatPause <= g.RepeatWarn {
		return errors.New("guardrails repeat_pause must be greater than repeat_warn")
	}
	if g.MaxConcurrency < 0 || g.MaxConcurrency > 50 {
		return errors.New("guardrails max_concurrency must be 0-50")
	}
	if g.IdleTimeoutSeconds < 0 || g.HardTimeoutSeconds < 0 {
		return errors.New("guardrails timeouts must not be negative")
	}
	return nil
}

// ListAgentModels 返回项目可用模型列表（BUG-07）。
// 来源为 provider allowed_models；只返回名字，不暴露 base_url / api_key。
// LLM 未启用时返回空列表（200）。
func (h *CloudAgentHandler) ListAgentModels(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		out := struct {
			DefaultModel string          `json:"default_model"`
			Models       []agentModelDTO `json:"models"`
		}{Models: []agentModelDTO{}}
		if h.llm == nil {
			return c.JSON(http.StatusOK, out)
		}
		models, err := h.llm.ProviderModels(c.Request().Context(), pc.ID)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		defaultModel := ""
		if model := h.svc.DefaultModel(c.Request().Context(), pc.ID); model != "" {
			defaultModel = model
		}
		providers, _ := h.llm.ListProviders(c.Request().Context(), pc.ID)
		for _, p := range providers {
			for _, m := range models[p] {
				if defaultModel == "" {
					defaultModel = m
				}
				out.Models = append(out.Models, agentModelDTO{Provider: p, Name: m})
			}
		}
		out.DefaultModel = defaultModel
		return c.JSON(http.StatusOK, out)
	})
}
