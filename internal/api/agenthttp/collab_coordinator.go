package agenthttp

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

// mentionTargetDTO 是结构化 @ 目标：{kind,id}（kind = agent / human）。
type mentionTargetDTO struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// createTurnBody 是 POST /agent-threads/:threadID/turns 的请求体。
type createTurnBody struct {
	Content        string             `json:"content"`
	Mentions       []mentionTargetDTO `json:"mentions"`
	IdempotencyKey string             `json:"idempotency_key"`
	Stream         bool               `json:"stream"`
}

// CreateTurn 处理 POST /agent-threads/:threadID/turns：解析与入口校验在这里，
// 会话元数据 / 标签 / 表就绪 / 模型 / 配额前置与引擎提交在 agentrun.SubmitTurn。
func (h *CloudAgentHandler) CreateTurn(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		principal := httpkit.PrincipalOf(c)
		threadID := c.Param("threadID")
		thread, err := h.svc.LookupThread(c.Request().Context(), pc.ID, threadID)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		var body createTurnBody
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		content := strings.TrimSpace(body.Content)
		if content == "" {
			return httpkit.WriteError(c, agentrun.ErrRunContentRequired)
		}
		mentions := make([]agentrun.MentionTarget, 0, len(body.Mentions))
		for _, mention := range body.Mentions {
			mentions = append(mentions, agentrun.MentionTarget{Kind: mention.Kind, ID: mention.ID})
		}
		turnID, err := h.svc.SubmitTurn(c.Request().Context(), agentrun.TurnInput{
			ProjectID: pc.ID, Thread: thread, Principal: principal,
			Content: content, Mentions: mentions, IdempotencyKey: body.IdempotencyKey,
			Locale: httpkit.RequestLocale(c),
		})
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		if body.Stream {
			return h.streamGroupTurn(c, pc.ID, turnID, 0)
		}
		turn, err := h.store.GetAgentTurn(c.Request().Context(), pc.ID, turnID)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		dto, err := h.buildTurnDTO(c.Request().Context(), pc.ID, turn)
		if err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusAccepted, dto)
	})
}
