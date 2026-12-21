package agenthttp

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentrun"

	"github.com/linkxzhou/SimpleBase/internal/api/httpkit"
)

func (h *CloudAgentHandler) ConfirmRun(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		// SEC-04：确认放行的是工具执行（可能写库），属于破坏性操作；
		// 只读主体拒绝，与 CancelRun 同一判定。
		p, hasPrincipal := httpkit.PrincipalFromContext(c.Request().Context())
		if hasPrincipal && !h.canWritePrincipal(p) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusForbidden, "write permission required"))
		}
		runID := c.Param("runID")
		callID := c.Param("callID")
		run, err := h.store.GetAgentRun(c.Request().Context(), pc.ID, runID)
		if err != nil {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "run not found"))
		}
		// planv6.0 D5：确认与取消同一发起人判定；非发起人的同项目写主体拒绝，
		// 防止「项目内互相放行破坏性工具」。
		if hasPrincipal && !canCancelConfirm(p, run.InitiatorID) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusForbidden, "only the initiator or a project admin can confirm this run"))
		}
		var body struct {
			Approve bool `json:"approve"`
		}
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		// 等待表放行 + 持久审批收敛在 agentrun.ResolveConfirm（放行失败 → 404 confirmation not found）。
		if err := h.svc.ResolveConfirm(c.Request().Context(), pc.ID, runID, callID, body.Approve, p.Actor()); err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusOK, map[string]any{"ok": true, "approve": body.Approve})
	})
}

// AnswerQuestion 回答（或拒绝）run 正在等待的提问（POST /agent-runs/:runID/questions/:callID）。
//
// 与 ConfirmRun 同一套准入：写权限 + 发起人或项目管理员；run 归属、终态、重复与过期由
// agentrun.AnswerQuestion 判定并映射为 404 question_not_found / 409 question_expired / 403。
// 被拒绝的提交不改变等待状态，发起人仍可回答。
func (h *CloudAgentHandler) AnswerQuestion(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		p, hasPrincipal := httpkit.PrincipalFromContext(c.Request().Context())
		if hasPrincipal && !h.canWritePrincipal(p) {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusForbidden, "write permission required"))
		}
		var body struct {
			Action   string `json:"action"`
			Answer   string `json:"answer"`
			OptionID string `json:"option_id"`
		}
		if err := c.Bind(&body); err != nil {
			return httpkit.WriteError(c, err)
		}
		action := body.Action
		if action == "" {
			action = questionActionSubmit
		}
		if action != questionActionSubmit && action != questionActionDecline {
			return httpkit.WriteError(c, &agentrun.InvalidError{Message: "action must be submit or decline"})
		}
		ans := cloudagent.Answer{Declined: action == questionActionDecline}
		if !ans.Declined {
			ans.Text = body.Answer
			ans.OptionID = body.OptionID
		}
		if h.svc == nil {
			return httpkit.WriteError(c, agentrun.ErrStoreUnavailable)
		}
		if err := h.svc.AnswerQuestion(c.Request().Context(), pc.ID, p, c.Param("runID"), c.Param("callID"), ans); err != nil {
			return httpkit.WriteError(c, err)
		}
		return c.JSON(http.StatusOK, map[string]any{"ok": true, "action": action})
	})
}

// 提问回答的动作取值：submit 提交答案，decline 表示无法处理 / 拒绝回答。
const (
	questionActionSubmit  = "submit"
	questionActionDecline = "decline"
)

func (h *CloudAgentHandler) ReplayEvents(c echo.Context) error {
	return httpkit.WithProject(c, func(pc httpkit.ProjectContext) error {
		runID := c.Param("runID")
		if _, err := h.store.GetAgentRun(c.Request().Context(), pc.ID, runID); err != nil {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "run not found"))
		}
		after, _ := strconv.ParseInt(c.QueryParam("after"), 10, 64)
		if h.svc == nil {
			return httpkit.WriteError(c, echo.NewHTTPError(http.StatusNotFound, "run not found"))
		}
		frames, gap, live, sub := h.svc.ReplayRunEvents(runID, after)
		defer sub.Close()
		// planv6.0 v2 §11：续传同样是长连接，必须解除 WriteTimeout。
		httpkit.BeginSSE(c)
		c.Response().Header().Set(echo.HeaderContentType, "text/event-stream")
		c.Response().Header().Set(echo.HeaderCacheControl, "no-cache")
		c.Response().WriteHeader(http.StatusOK)
		flusher, _ := c.Response().Writer.(http.Flusher)
		write := func(id int64, ev cloudagent.Event) {
			httpkit.WriteSSEFrame(c.Response().Writer, flusher, id, ev)
		}
		if gap {
			write(0, cloudagent.Event{Type: "error", Code: "stream_gap", Message: "事件已过期，请刷新消息", RunID: runID})
			return nil
		}
		for _, f := range frames {
			write(f.ID, f.Event)
		}
		if !live || sub == nil {
			return nil
		}
		// BUG-B2（planv6.0 v2 §2.2）：sub 容量 16，append 满时静默丢帧。
		// 帧 id 由 hub 单调分配，跳号即代表丢帧，必须让客户端知道要去刷新消息，
		// 否则前端会拿一段有缺口的事件序列当完整流。
		// 期望值：有补发帧时是末帧 id，否则是客户端声明的 after。
		last := after
		if len(frames) > 0 {
			last = frames[len(frames)-1].ID
		}
		ctx := c.Request().Context()
		for {
			select {
			case <-ctx.Done():
				return nil
			case f := <-sub.Chan():
				if f.ID != last+1 {
					write(f.ID, cloudagent.Event{Type: "error", Code: "stream_gap", Message: "事件已过期，请刷新消息", RunID: runID})
					return nil
				}
				last = f.ID
				write(f.ID, f.Event)
				if f.Event.Type == "end" {
					return nil
				}
			}
		}
	})
}
