// 文件说明：group_runner.go — 群任务执行器（实现 gocloudagent/group.Runner）
//
// 用法
//
//	runner := &collabGroupRunner{svc: s, projectID}      // groupEngineFor 装配
//	(r *collabGroupRunner) RunTask(ctx, in, emit)        // 一个群任务 = 一次 headless 助手 run
//	agentNamesOf(ctx, s, projectID)                      // 助手 ID → 名称（解析 @ 名称）
//
// 调用架构
//
//	[上游] gocloudagent/group（Engine 执行循环）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/group_runner.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/{cloudagent,group}, internal/agentbridge, internal/llmgateway, internal/systemdb
//	[同包] group_engine.go, plan_tools.go, run.go
//
// 主要符号
//
//	type collabGroupRunner struct {…}
//	(r *collabGroupRunner) RunTask(ctx context.Context, in group.TaskInput, emit func(group.Event)) (group.TaskResult, error)
//	(r *collabGroupRunner) history(in group.TaskInput, currentAgent string) []cloudagent.Message
//	agentNamesOf(ctx context.Context, s *Service, projectID string) map[string]string
//
// run 的创建 / 收尾与固定助手会话共用 run.go 的 finishRun；ctx 取消即中止子 run（Canceled 不算失败）。

package agentrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/gocloudagent/group"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
)

// collabGroupRunner 实现 group.Runner：一个群任务 = 一次助手 run（headless，事件只回传审批帧）。
type collabGroupRunner struct {
	svc       *Service
	projectID string
}

func (s *Service) startRunEventHeartbeats(runID string, interval time.Duration) (func(cloudagent.Event), func()) {
	active := map[string]time.Time{}
	var mu sync.Mutex
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				mu.Lock()
				for callID, started := range active {
					s.AppendEvent(runID, cloudagent.Event{Type: "tool_progress", RunID: runID, CallID: callID, ElapsedMS: now.Sub(started).Milliseconds()})
				}
				mu.Unlock()
			}
		}
	}()
	track := func(ev cloudagent.Event) {
		if ev.CallID == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch ev.Type {
		case "tool_call", "tool_start":
			active[ev.CallID] = time.Now()
		case "tool_result":
			delete(active, ev.CallID)
		}
	}
	return track, func() {
		close(stop)
		wg.Wait()
	}
}

func (r *collabGroupRunner) RunTask(ctx context.Context, in group.TaskInput, emit func(group.Event)) (group.TaskResult, error) {
	s := r.svc
	agent, err := s.ports.Agents.GetCloudAgent(ctx, r.projectID, in.AgentID)
	if errors.Is(err, sql.ErrNoRows) {
		return group.TaskResult{Failed: true, ErrorCode: "group_member_unavailable"}, nil
	}
	if err != nil {
		return group.TaskResult{}, err
	}
	if (agent.Module == agentbridge.ModuleKV || agent.Module == agentbridge.ModuleGoFunction || agent.Module == agentbridge.ModuleCron) && !s.cfg.SkillsCLI {
		return group.TaskResult{Failed: true, ErrorCode: "cli_skills_unavailable"}, nil
	}
	if agent.Module == agentbridge.ModuleSandbox && !s.cfg.Sandbox {
		return group.TaskResult{Failed: true, ErrorCode: "sandbox_unavailable"}, nil
	}
	if s.runtime == nil {
		return group.TaskResult{Failed: true, ErrorCode: "llm_not_configured"}, nil
	}
	turn, err := s.ports.Collab.GetAgentTurn(ctx, r.projectID, in.TurnID)
	if err != nil {
		return group.TaskResult{}, err
	}
	identity := collabGroupIdentityFrom(ctx)
	runID := uuid.NewString()
	run, err := s.ports.Runs.CreateAgentRun(ctx, systemdb.AgentRun{
		ID: runID, ThreadID: turn.ThreadID, ProjectID: r.projectID, AgentID: agent.ID,
		Status: systemdb.AgentRunRunning, StartedAt: time.Now().UTC(), InitiatorID: identity.principal.Actor(),
		Source: systemdb.AgentRunSourceCollab,
	})
	if err != nil {
		return group.TaskResult{}, err
	}
	_ = s.AppendEvent(runID, cloudagent.Event{Type: "run", RunID: runID, AgentID: agent.ID})
	task, err := s.ports.Collab.GetAgentTask(ctx, r.projectID, in.TaskID)
	if err != nil {
		return group.TaskResult{}, err
	}
	task.Attempt++
	if _, err := s.ports.Collab.UpdateAgentTask(ctx, task, task.Version); err != nil {
		return group.TaskResult{}, err
	}
	if in.OnRunID != nil {
		in.OnRunID(runID)
	}
	if err := s.ports.Collab.AppendAgentTaskRun(ctx, systemdb.AgentTaskRun{
		ProjectID: r.projectID, TaskID: in.TaskID, Attempt: task.Attempt,
		RunID: runID, Status: systemdb.AgentRunRunning,
	}); err != nil {
		return group.TaskResult{}, err
	}

	userText := in.Message
	if strings.TrimSpace(in.Context) != "" {
		userText += "\n\n" + in.Context
	}
	extraTools := s.turnPlanningTools(ctx, r.projectID, turn, in.TaskID, agent, emit)
	agentSpec := agentbridge.Agent(agent)
	if identity.headless {
		agentSpec.Writable = false
	}
	req := cloudagent.RunRequest{
		Agent: agentSpec, ThreadID: turn.ThreadID, RunID: runID,
		UserText: userText, History: r.history(in, agent.ID), Stream: true,
		Headless: identity.headless, Subject: identity.principal.Actor(),
		Context: agentbridge.RunContext{
			ProjectID: r.projectID, Principal: identity.principal,
			Skills: agentbridge.SkillsForModule(agent.Module), Headless: identity.headless,
			IdentityMode:  agent.IdentityMode,
			Locale:        collabLocaleFrom(ctx),
			Guardrails:    runGuardrails(agent),
			PlanningTools: extraTools,
		},
	}
	runCtx := llmgateway.WithTraceMeta(ctx, runID, "agent")
	// 子 run 的内容帧（token / thinking / 工具帧）写入该 run 的事件环：界面用 task 帧里的 run_id
	// 二级续接（GET /agent-runs/:id/events），断线可回放、缺口按既有 stream_gap 规则处理。
	// 审批帧另外经轮次流下发并落库，确认页与重连方不依赖二级续接也能看到待办。
	trackHeartbeat, stopHeartbeats := s.startRunEventHeartbeats(runID, 2*time.Second)
	onEvent := s.onRunEvent(runCtx, run, agent, func(event cloudagent.Event) {
		trackHeartbeat(event)
		if event.RunID == "" {
			event.RunID = runID
		}
		if event.Type != "end" {
			_ = s.AppendEvent(runID, event)
		}
		if !isTurnStreamEvent(event.Type) {
			return
		}
		data, _ := json.Marshal(event)
		emit(group.Event{Type: turnEventType(event.Type), TaskID: in.TaskID, RunID: runID, AgentID: agent.ID, Data: data})
	})
	result, runErr := func() (cloudagent.RunResult, error) {
		defer stopHeartbeats()
		return s.runtime.StartRun(runCtx, req, onEvent)
	}()
	reason := result.Reason
	if errors.Is(runErr, context.Canceled) {
		reason = "canceled"
	} else if runErr != nil && (reason == "" || reason == "stop") {
		reason = "error"
	}
	_ = s.AppendEvent(runID, cloudagent.Event{Type: "usage", RunID: runID, DurationMS: result.DurationMS, PromptTokens: result.PromptTokens,
		CompletionTokens: result.CompletionTokens, ReasoningTokens: result.ReasoningTokens, ToolCalls: result.ToolCalls})
	// 失败的结束帧带上分类后的错误码：订阅子 run 的客户端据此区分 run_timeout 与 llm_timeout。
	endCode := ""
	if runErr != nil {
		endCode = agentbridge.ClassifyError(runErr).Code
	}
	_ = s.AppendEvent(runID, cloudagent.Event{Type: "end", RunID: runID, Reason: reason, Code: endCode})
	if err := s.finishRun(context.WithoutCancel(ctx), run, agent, result, runErr); err != nil {
		return group.TaskResult{}, err
	}
	status := systemdb.AgentRunCompleted
	if errors.Is(runErr, context.Canceled) {
		status = systemdb.AgentRunCanceled
	} else if runErr != nil {
		status = systemdb.AgentRunFailed
	}
	_ = s.ports.Collab.AppendAgentTaskRun(context.WithoutCancel(ctx), systemdb.AgentTaskRun{
		ProjectID: r.projectID, TaskID: in.TaskID, Attempt: task.Attempt, RunID: runID, Status: status,
	})
	// 子 run 显式请求再规划时，交给栅栏重新规划一次接着做（fix-agent-skill-rejection-and-plan-output C1）。
	out := group.TaskResult{Content: result.Content, RunID: runID, NeedReplan: requestsReplan(result.ToolCallsJSON)}
	if errors.Is(runErr, context.Canceled) || ctx.Err() != nil {
		out.Canceled = true
		return out, nil
	}
	if runErr != nil {
		out.Failed = true
		out.ErrorCode = agentbridge.ClassifyError(runErr).Code
		if out.Content == "" {
			out.Content = runErr.Error()
		}
	}
	return out, nil
}

// isTurnStreamEvent 报告 run 级事件是否要透出到轮次流。
//
// 审批与提问都是「停下来等人」的帧：订阅轮次流的客户端据此渲染待办卡片。
// 提问不改轮次状态（仍为 running），回答后同一个子 run 继续执行。
func isTurnStreamEvent(typ string) bool {
	switch typ {
	case group.EventConfirmationRequired, group.EventConfirmationResolved,
		cloudagent.EventTypeQuestionRequired, cloudagent.EventTypeQuestionResolved:
		return true
	default:
		return false
	}
}

// turnEventType 把 run 级事件类型映射成轮次帧类型。
//
// 提问在 run 级叫 question_required，轮次流里与群聊其余帧同形（question），
// 避免同一条 SSE 上出现 run / turn 两套命名；call_id 与 run_id 随帧载荷下发。
func turnEventType(typ string) string {
	if typ == cloudagent.EventTypeQuestionRequired {
		return group.EventQuestion
	}
	return typ
}

func (r *collabGroupRunner) history(in group.TaskInput, currentAgent string) []cloudagent.Message {
	names := agentNamesOf(context.Background(), r.svc, r.projectID)
	out := make([]cloudagent.Message, 0, len(in.History))
	for _, turn := range in.History {
		content := turn.Content
		if turn.Role == "assistant" && turn.Speaker != "" && turn.Speaker != currentAgent {
			name := turn.Speaker
			if names[name] != "" {
				name = names[name]
			}
			content = "[" + name + "] " + content
		}
		out = append(out, cloudagent.Message{Role: turn.Role, Content: content})
	}
	return out
}

// agentNamesOf 返回项目助手的 ID → 名称映射（解析 @ 名称用）；读取失败时为空映射。
func agentNamesOf(ctx context.Context, s *Service, projectID string) map[string]string {
	agents, err := s.ports.Agents.ListCloudAgents(ctx, projectID)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(agents))
	for _, agent := range agents {
		out[agent.ID] = agent.Name
	}
	return out
}
