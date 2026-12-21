// 文件说明：run.go — 固定助手会话的 run 用例（创建 / 执行 / 取消 / 审批放行 / 统一收尾）
//
// 用法
//
//	d, err := svc.StartDirectRun(ctx, DirectRunInput{…})        // 校验 + 落 run 行与用户消息 + 组装 RunRequest
//	out := svc.ExecuteRun(extraCtx, d, emit)                    // 执行 run 并收尾；extraCtx 为 nil 表示不随请求取消（流式）
//	run, err := svc.CancelRun(ctx, projectID, runID)            // 取消在途 run 并作废其待审批
//	svc.ResolveConfirm(ctx, projectID, runID, callID, approve, actor)  // 审批放行 + 持久审批收敛
//	svc.LookupThread(ctx, projectID, threadID)                  // 入口的前置读取（404 → ErrThreadNotFound）
//
// 调用架构
//
//	[上游] internal/api（agent_run_handler / agent_approval_handler）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/run.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent, internal/agentbridge, internal/llmgateway, internal/systemdb, internal/usage
//	[同包] service.go, plan_tools.go, confirm.go, run_events.go
//
// 主要符号
//
//	type Mention struct {…}
//	type DirectRunInput struct {…}
//	type DirectRun struct {…}
//	type RunOutcome struct {…}
//	(s *Service) LookupThread(ctx context.Context, projectID, threadID string) (systemdb.AgentThread, error)
//	(s *Service) StartDirectRun(ctx context.Context, in DirectRunInput) (DirectRun, error)
//	(s *Service) ExecuteRun(extra context.Context, d DirectRun, emit func(cloudagent.Event)) RunOutcome
//	(s *Service) CancelRun(ctx context.Context, projectID, runID string) (systemdb.AgentRun, error)
//	(s *Service) ResolveConfirm(ctx context.Context, projectID, runID, callID string, approve bool, actor string) error
//	(s *Service) Finish(ctx, in agentbridge.RunFinish) error   // 实现 agentbridge.RunFinalizer（cron run 的统一收尾）
//	(s *Service) finishRun(ctx, run, agent, res, runErr) error
//	... 另有 7 个顶层符号
//
// 取消语义（internal-ddd-hexagonal-implementation-plan §3.3、D6-b）：执行 ctx = 服务根 ctx ∪ extra 的取消——
// 非流式传请求 ctx（客户端断开即取消，与迁移前一致），流式传 nil（只受服务停机 / CancelRun / RunTimeout 影响）。
// 收尾写库用独立于取消的 ctx（对齐迁移前 finishAgentRun(context.Background())）。

package agentrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/agentbridge"
	"github.com/linkxzhou/SimpleBase/internal/audit"
	"github.com/linkxzhou/SimpleBase/internal/auth"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
	"github.com/linkxzhou/SimpleBase/internal/systemdb"
	"github.com/linkxzhou/SimpleBase/internal/usage"
	"github.com/linkxzhou/SimpleBase/internal/utils/strutil"
)

// Mention 是固定助手会话的 @ 点名（与入口请求体同形：{"agent_id"}）。
type Mention struct {
	AgentID string `json:"agent_id"`
}

// DirectRunInput 是创建一次固定助手会话 run 的输入；Thread 由 LookupThread 取得。
type DirectRunInput struct {
	ProjectID string
	Thread    systemdb.AgentThread
	Principal auth.Principal
	Content   string
	Mentions  []Mention
	Stream    bool
	// RetryOfRunID 表示重试：复用原 user 消息、丢弃目标 run 的全部产出、从头执行。
	RetryOfRunID string
	// ContinueOfRunID 表示续跑：保留目标 run 的正文与工具摘要，追加「从中断处继续」指令。
	ContinueOfRunID string
	// Locale 是调用方声明的回复语言（入口已归一为 zh-CN / en-US，未知为空）。
	Locale string
}

// DirectRun 是已落库、待执行的 run。
type DirectRun struct {
	Run     systemdb.AgentRun
	Agent   systemdb.CloudAgent
	Request cloudagent.RunRequest
	// Release 释放已占用的并发槽位（立即获得时非空）；ExecuteRun 结束后调用。
	Release func()
	// Queued 为真表示建 run 时槽位已满：run 落 queued 行，ExecuteRun 排队等待后转 running。
	Queued bool
	// LLMNotConfigured 为 true 表示模型服务未配置：run 未创建，入口按流式 / 非流式各自给出 503。
	LLMNotConfigured bool
}

// RunOutcome 是 ExecuteRun 的结果：运行结果、收尾后的 run 行与本 run 的最后一条 assistant 消息。
type RunOutcome struct {
	Result    cloudagent.RunResult
	RunErr    error
	Run       systemdb.AgentRun
	Assistant *systemdb.AgentMessage
	// PersistErr 非空表示收尾写库失败：run 结果不可信，入口按 500 处理。
	PersistErr error
	// ReadErr 非空表示收尾后回表失败（只有非流式响应需要回表）。
	ReadErr error
}

// LookupThread 读取会话；不存在返回 ErrThreadNotFound。
func (s *Service) LookupThread(ctx context.Context, projectID, threadID string) (systemdb.AgentThread, error) {
	thread, err := s.ports.Threads.GetAgentThread(ctx, projectID, threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return systemdb.AgentThread{}, ErrThreadNotFound
	}
	return thread, err
}

type preparedDirectRun struct {
	agent     systemdb.CloudAgent
	skills    []string
	content   string
	retryUser *systemdb.AgentMessage
	cont      *continueSource
	early     *DirectRun
}

// StartDirectRun 处理固定助手会话的 run 创建：校验内容 / @ / 重试，落 run 行与用户消息，组装 RunRequest。
// 群会话必须经 Plan 栅栏：工作区派发模式为 collaborative 时返回 ErrTurnsRequired。
func (s *Service) StartDirectRun(ctx context.Context, in DirectRunInput) (DirectRun, error) {
	prep, err := s.prepareDirectRun(ctx, in)
	if err != nil {
		return DirectRun{}, err
	}
	if prep.early != nil {
		return *prep.early, nil
	}
	if s.ports.Quota != nil {
		if err := s.ports.Quota.CheckQuota(ctx, in.ProjectID, "llm"); err != nil {
			if errors.Is(err, usage.ErrQuotaExceeded) {
				return DirectRun{}, ErrQuotaExceeded
			}
			return DirectRun{}, err
		}
	}
	claimID := uuid.NewString()
	if s.runtime != nil {
		if err := s.runtime.ClaimThread(in.Thread.ID, claimID); err != nil {
			return DirectRun{}, err
		}
		defer s.runtime.ReleaseThread(in.Thread.ID, claimID)
	}
	mentionsJSON, _ := json.Marshal(in.Mentions)
	if len(in.Mentions) == 0 {
		mentionsJSON, _ = json.Marshal([]Mention{{AgentID: prep.agent.ID}})
	}

	// 并发槽位：立即可得 → running；已满 → queued，由 ExecuteRun 排队等待后转 running。
	release, acquired := s.scheduler.TryAcquire(prep.agent.ID, s.concurrencyLimit(prep.agent))
	releaseSlot := func() {
		if release != nil {
			release()
			release = nil
		}
	}
	status := systemdb.AgentRunRunning
	if !acquired {
		status = systemdb.AgentRunQueued
	}

	run, err := s.ports.Runs.CreateAgentRun(ctx, systemdb.AgentRun{
		ID: claimID, ThreadID: in.Thread.ID, ProjectID: in.ProjectID, AgentID: prep.agent.ID,
		Status: status, StartedAt: time.Now().UTC(), RetryOfRunID: in.RetryOfRunID,
		InitiatorID: in.Principal.Actor(), Source: systemdb.AgentRunSourceManual,
	})
	if err != nil {
		releaseSlot()
		return DirectRun{}, err
	}
	// 重试复用原 user 消息，不再 Append（BUG-03）。续跑每次都是新的一轮用户指令，照常落库。
	var userMsg systemdb.AgentMessage
	if prep.retryUser != nil {
		userMsg = *prep.retryUser
	} else {
		userMsg, err = s.ports.Runs.AppendAgentMessage(ctx, systemdb.AgentMessage{
			ThreadID: in.Thread.ID, ProjectID: in.ProjectID, Role: "user", Content: prep.content,
			AgentID: prep.agent.ID, MentionsJSON: string(mentionsJSON), RunID: run.ID,
		})
		if err != nil {
			releaseSlot()
			return DirectRun{}, err
		}
	}
	histMode := historyModeNormal
	if in.RetryOfRunID != "" {
		histMode = historyModeRetry
	} else if prep.cont != nil {
		histMode = historyModeContinue
	}
	hist, err := s.historyForRun(ctx, in.ProjectID, in.Thread.ID, userMsg, in.RetryOfRunID, histMode)
	if err != nil {
		releaseSlot()
		return DirectRun{}, err
	}
	userText := prep.content
	if prep.cont != nil {
		// 续跑把目标 run 的进度摘要前置到本轮用户输入，要求从中断处继续。
		userText = continueInstruction(prep.cont) + "\n\n" + userText
	}

	// 身份与历史消息在边界转换成模块 DTO：gocloudagent 是独立模块，
	// 只认识自己的无密钥类型（见 internal/agentbridge）。
	req := cloudagent.RunRequest{
		Agent: agentbridge.Agent(prep.agent), ThreadID: in.Thread.ID, RunID: run.ID, UserText: userText,
		History: agentbridge.Messages(hist), Stream: in.Stream, Subject: in.Principal.Actor(),
		Context: agentbridge.RunContext{
			ProjectID: in.ProjectID, Principal: in.Principal, Skills: prep.skills,
			IdentityMode:  prep.agent.IdentityMode,
			Locale:        in.Locale,
			Guardrails:    runGuardrails(prep.agent),
			PlanningTools: s.runPlanningTools(ctx, in.ProjectID, run.ID, prep.agent, hist),
		},
	}
	return DirectRun{Run: run, Agent: prep.agent, Request: req, Release: release, Queued: !acquired}, nil
}

func (s *Service) prepareDirectRun(ctx context.Context, in DirectRunInput) (preparedDirectRun, error) {
	if s.stopping.Load() {
		return preparedDirectRun{}, ErrStopping
	}
	if strings.TrimSpace(in.Content) == "" && in.RetryOfRunID == "" && in.ContinueOfRunID == "" {
		return preparedDirectRun{}, ErrRunContentRequired
	}
	if in.RetryOfRunID != "" && in.ContinueOfRunID != "" {
		return preparedDirectRun{}, &InvalidError{Message: "retry_of_run_id and continue_of_run_id are mutually exclusive"}
	}
	if err := s.ports.Agents.SeedDefaultCloudAgentsWithCapabilities(ctx, in.ProjectID, s.cfg.Sandbox, s.cfg.SkillsCLI); err != nil {
		return preparedDirectRun{}, err
	}
	if len(in.Mentions) > 1 {
		for _, mention := range in.Mentions[1:] {
			if mention.AgentID != in.Mentions[0].AgentID {
				return preparedDirectRun{}, ErrMultipleAgents
			}
		}
	}
	agent, err := s.resolveDirectAgent(ctx, in.ProjectID, in.Thread, in.Mentions)
	if err != nil {
		return preparedDirectRun{}, err
	}
	// 技能由助手所属 module 决定（`@` 只点名助手，不能点名技能）。规划工具组（plan / explore / reflect）
	// 在构造 RunRequest 时按会话历史装配，见 plan_tools.go。
	skills := agentbridge.SkillsForModule(agent.Module)
	// 重试校验（BUG-03）：目标 run 必须属于本 thread、状态 failed/canceled、且是 thread 最新一次 run。
	retryUser, err := s.loadRetry(ctx, in.ProjectID, in.Thread.ID, in.RetryOfRunID)
	if err != nil {
		return preparedDirectRun{}, err
	}
	content := in.Content
	if retryUser != nil {
		content = retryUser.Content
	}
	// 续跑校验：目标 run 属于本 thread、终态可续（failed/canceled/completed）且错误可续跑。
	cont, err := s.loadContinue(ctx, in.ProjectID, in.Thread.ID, in.ContinueOfRunID)
	if err != nil {
		return preparedDirectRun{}, err
	}
	// 续跑允许只带 continue_of_run_id：落库的 user 消息用一句「继续」，避免空消息。
	if cont != nil && strings.TrimSpace(content) == "" {
		content = "继续"
	}
	if !s.llmConfigured() {
		return preparedDirectRun{early: &DirectRun{Agent: agent, LLMNotConfigured: true}}, nil
	}
	return preparedDirectRun{agent: agent, skills: skills, content: content, retryUser: retryUser, cont: cont}, nil
}

// resolveDirectAgent 解析固定助手会话这次 run 的目标助手，并校验：
//   - 会话已绑定助手时必须沿用（@ 另一个助手 → ErrAgentSwitchRequired）；
//   - 会话未绑定助手时取 @ 提到的那个；
//   - 助手依赖的能力（CLI 技能 / 云沙盒）在当前实例可用。
func (s *Service) resolveDirectAgent(ctx context.Context, projectID string, thread systemdb.AgentThread, mentions []Mention) (systemdb.CloudAgent, error) {
	var agent systemdb.CloudAgent
	var err error
	if len(mentions) == 0 && thread.AgentID != "" {
		agent, err = s.ports.Agents.GetCloudAgent(ctx, projectID, thread.AgentID)
	} else {
		agent, err = s.resolveMentionedAgent(ctx, projectID, mentions)
	}
	if err != nil {
		return systemdb.CloudAgent{}, &InvalidError{Message: err.Error()}
	}
	if thread.AgentID != "" && thread.AgentID != agent.ID {
		return systemdb.CloudAgent{}, ErrAgentSwitchRequired
	}
	needsCLI := agent.Module == agentbridge.ModuleKV || agent.Module == agentbridge.ModuleGoFunction || agent.Module == agentbridge.ModuleCron
	if needsCLI && !s.cfg.SkillsCLI {
		return systemdb.CloudAgent{}, ErrCLISkillsUnavailable
	}
	if agent.Module == agentbridge.ModuleSandbox && !s.cfg.Sandbox {
		return systemdb.CloudAgent{}, ErrAgentSandboxUnavailable
	}
	return agent, nil
}

func (s *Service) resolveMentionedAgent(ctx context.Context, projectID string, mentions []Mention) (systemdb.CloudAgent, error) {
	if len(mentions) > 0 && mentions[0].AgentID != "" {
		a, err := s.ports.Agents.GetCloudAgent(ctx, projectID, mentions[0].AgentID)
		if errors.Is(err, sql.ErrNoRows) {
			return systemdb.CloudAgent{}, errors.New("mentioned agent not found")
		}
		return a, err
	}
	list, err := s.ports.Agents.ListCloudAgents(ctx, projectID)
	if err != nil {
		return systemdb.CloudAgent{}, err
	}
	for _, agent := range list {
		if agent.BuiltinKey == agentbridge.ModuleGeneral {
			return agent, nil
		}
	}
	return systemdb.CloudAgent{}, &cloudagent.RunError{Code: "agent_required", Message: "请先选择一个 Agent"}
}

// historyMode 决定历史装配如何处理「被引用 run」的消息。
type historyMode int

const (
	// historyModeNormal：普通 run，只去掉刚落库的这条 user 消息。
	historyModeNormal historyMode = iota
	// historyModeRetry：重试，剔除被重试 run 的全部消息，从头执行。
	historyModeRetry
	// historyModeContinue：续跑，保留被续跑 run 的正文与工具卡片，作为「已完成的进度」。
	historyModeContinue
)

// historyForRun 取最近 40 条消息作为模型历史，并去掉刚落库的这条 user 消息
// （它单独放进 RunRequest.UserText）。retry 模式同时剔除被重试 run 的消息；
// continue 模式保留它们（进度摘要另行前置到 UserText，见 continueInstruction）。
func (s *Service) historyForRun(ctx context.Context, projectID, threadID string, userMsg systemdb.AgentMessage, refRunID string, mode historyMode) ([]systemdb.AgentMessage, error) {
	hist, err := s.ports.Runs.ListAgentMessages(ctx, projectID, threadID, 40)
	if err != nil {
		return nil, err
	}
	filtered := hist[:0]
	for _, m := range hist {
		if m.ID == userMsg.ID {
			continue
		}
		if mode == historyModeRetry && refRunID != "" && m.RunID == refRunID {
			continue
		}
		filtered = append(filtered, m)
	}
	return filtered, nil
}

// loadRetry 校验重试请求（BUG-03）：目标 run 必须属于本 thread、状态
// failed/canceled、且是 thread 最新一次 run；返回原 user 消息。
// retryOfRunID 为空返回 (nil, nil)。
func (s *Service) loadRetry(ctx context.Context, projectID, threadID, retryOfRunID string) (*systemdb.AgentMessage, error) {
	if retryOfRunID == "" {
		return nil, nil
	}
	prev, err := s.ports.Runs.GetAgentRun(ctx, projectID, retryOfRunID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidRetry
	}
	if err != nil {
		return nil, err
	}
	if prev.ThreadID != threadID || (prev.Status != systemdb.AgentRunFailed && prev.Status != systemdb.AgentRunCanceled) {
		return nil, ErrInvalidRetry
	}
	latest, err := s.ports.Runs.ListAgentRuns(ctx, projectID, threadID, 1)
	if err != nil {
		return nil, err
	}
	if len(latest) == 0 || latest[0].ID != prev.ID {
		return nil, ErrInvalidRetry
	}
	msgs, err := s.ports.Runs.ListAgentMessages(ctx, projectID, threadID, 200)
	if err != nil {
		return nil, err
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].RunID == prev.ID && msgs[i].Role == "user" {
			return &msgs[i], nil
		}
	}
	return nil, ErrInvalidRetry
}

// nonContinuableErrorCodes 是一次性错误：这些码下续跑只会再失败，入口直接拒绝。
var nonContinuableErrorCodes = map[string]bool{
	"llm_auth_failed":            true,
	"llm_model_not_allowed":      true,
	"llm_not_configured":         true,
	"command_policy_unavailable": true,
}

// continueSource 是一次续跑所依据的旧 run 及其产出消息。
type continueSource struct {
	Run  systemdb.AgentRun
	Msgs []systemdb.AgentMessage
}

// loadContinue 校验续跑目标：必须属于本 thread、处于可续跑的终态（failed / canceled / completed）、
// 且失败原因不是一次性错误。与 loadRetry 不同，这里不要求目标是「最近一次 run」——
// 用户可能在失败后又重试过，仍希望对更早那次 run 的进度继续。
// continueOfRunID 为空返回 (nil, nil)。
func (s *Service) loadContinue(ctx context.Context, projectID, threadID, continueOfRunID string) (*continueSource, error) {
	if continueOfRunID == "" {
		return nil, nil
	}
	prev, err := s.ports.Runs.GetAgentRun(ctx, projectID, continueOfRunID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidContinue
	}
	if err != nil {
		return nil, err
	}
	if prev.ThreadID != threadID {
		return nil, ErrInvalidContinue
	}
	switch prev.Status {
	case systemdb.AgentRunFailed, systemdb.AgentRunCanceled, systemdb.AgentRunCompleted:
	default:
		return nil, ErrInvalidContinue
	}
	if nonContinuableErrorCodes[prev.ErrorCode] {
		return nil, ErrInvalidContinue
	}
	msgs, err := s.ports.Runs.ListAgentMessages(ctx, projectID, threadID, 200)
	if err != nil {
		return nil, err
	}
	out := make([]systemdb.AgentMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.RunID == prev.ID {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalidContinue
	}
	return &continueSource{Run: prev, Msgs: out}, nil
}

// 续跑提示的规模上限：单条工具摘要与总量（字符）。
const (
	continueCardChars  = 300
	continueTotalChars = 4000
)

// continueInstruction 生成续跑的进度前缀：已完成什么、不要重复什么、接下来做什么。
// 只放文本摘要（不重放 tool 消息）：跨 run 的 tool_call_id 无法配对，摘要更稳且可截断。
func continueInstruction(src *continueSource) string {
	var b strings.Builder
	b.WriteString("以下是上一轮中断前的进度。请从中断处继续，不要重复已经成功的工具调用。\n")
	if len(src.Msgs) == 0 {
		b.WriteString("（上一轮没有产生可用的产出。）")
		return b.String()
	}
	remaining := continueTotalChars
	for _, m := range src.Msgs {
		if m.Role != "assistant" {
			continue
		}
		cards := toolCardSummaries(m.ToolCallsJSON, &remaining)
		if len(cards) == 0 && strings.TrimSpace(m.Content) == "" {
			continue
		}
		if text := strutil.TruncateRunes(strings.TrimSpace(m.Content), continueCardChars); text != "" {
			line := "已完成：" + text + "\n"
			if n := len([]rune(line)); n > remaining {
				b.WriteString("…（其余进度已省略）\n")
				break
			} else {
				remaining -= n
			}
			b.WriteString(line)
		}
		for _, card := range cards {
			line := "已执行：" + card + "\n"
			n := len([]rune(line))
			if n > remaining {
				b.WriteString("…（其余工具调用已省略）\n")
				remaining = 0
				break
			}
			remaining -= n
			b.WriteString(line)
		}
		if remaining <= 0 {
			break
		}
	}
	b.WriteString("请继续完成尚未完成的部分，不要重复上面已经成功执行的写操作。")
	return b.String()
}

// toolCardSummaries 把工具卡片压成「name(arguments 摘要) → 结果摘要」的行；
// remaining 是本轮还可用的字符预算，用尽后返回空。
func toolCardSummaries(toolCallsJSON string, remaining *int) []string {
	if strings.TrimSpace(toolCallsJSON) == "" || *remaining <= 0 {
		return nil
	}
	var cards []struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Content   string `json:"content"`
		IsError   bool   `json:"is_error"`
	}
	if json.Unmarshal([]byte(toolCallsJSON), &cards) != nil {
		return nil
	}
	out := make([]string, 0, len(cards))
	for _, card := range cards {
		name := strings.TrimSpace(card.Name)
		if name == "" {
			continue
		}
		line := name + "(" + strutil.TruncateRunes(strings.TrimSpace(card.Arguments), 80) + ")"
		if card.IsError {
			line += " → 失败：" + strutil.TruncateRunes(strings.TrimSpace(card.Content), continueCardChars)
		} else {
			line += " → 成功"
		}
		n := len([]rune(line))
		if n > *remaining {
			break
		}
		*remaining -= n
		out = append(out, line)
	}
	return out
}

// ExecuteRun 执行 run 并统一收尾，在调用方 goroutine 上运行（登记进 WaitGroup，供 Wait 等待）。
//   - extra：额外的取消源。非流式传请求 ctx（客户端断开即取消）；流式传 nil。
//   - emit：事件回调（流式写出）。nil 表示不产生 run 事件（与迁移前的非流式路径一致）。
//
// 返回的 RunOutcome 里 RunErr 是运行错误（入口据此写 error 帧），PersistErr / ReadErr 是落库与回表错误；
// Run 与 Assistant 只在同步等待结果的调用（extra != nil）时回填。
func (s *Service) ExecuteRun(extra context.Context, d DirectRun, emit func(cloudagent.Event)) RunOutcome {
	s.wg.Add(1)
	defer s.wg.Done()
	out := RunOutcome{}
	release := d.Release
	if s.runtime == nil {
		if release != nil {
			release()
		}
		_ = s.failRun(context.WithoutCancel(s.root), d.Run, "模型服务未配置")
		out.RunErr = &cloudagent.RunError{Code: "llm_not_configured", Message: "模型服务未配置"}
		return out
	}
	if release == nil {
		// 排队中的 run：等槽位（受排队超时、停机与取消约束），出队后转 running。
		rel, err := s.acquireQueued(extra, d)
		if err != nil {
			out.RunErr = err
			if perr := s.finishRun(context.WithoutCancel(s.root), d.Run, d.Agent, cloudagent.RunResult{}, err); perr != nil {
				out.PersistErr = perr
			}
			return out
		}
		release = rel
	}
	defer release()
	runCtx, cancel := context.WithCancel(s.root)
	defer cancel()
	if extra != nil {
		defer context.AfterFunc(extra, cancel)()
	}
	// 二期 trace（planv6.5 §10.2）：run 级 ctx 注入 run_id 作为 trace_id；llmgateway 落 llm span 时携带。
	runCtx = llmgateway.WithTraceMeta(runCtx, d.Run.ID, "agent")
	var onEvent func(cloudagent.Event)
	if emit != nil {
		onEvent = s.onRunEvent(runCtx, d.Run, d.Agent, func(ev cloudagent.Event) {
			if ev.Type != "end" && ev.Type != "error" {
				emit(ev)
			}
		})
		s.setRunObserver(d.Run.ID, onEvent)
		defer s.clearRunObserver(d.Run.ID)
	}
	res, runErr := s.runtime.StartRun(runCtx, d.Request, onEvent)
	out.Result, out.RunErr = res, runErr
	if err := s.finishRun(context.WithoutCancel(s.root), d.Run, d.Agent, res, runErr); err != nil {
		out.PersistErr = err
		return out
	}
	// 回表：只有同步等待结果的调用方（非流式，extra != nil）需要收尾后的 run 行与 assistant 消息；
	// 流式路径只写帧，不回表。
	if extra == nil {
		return out
	}
	row, err := s.ports.Runs.GetAgentRun(extra, d.Run.ProjectID, d.Run.ID)
	if err != nil {
		out.ReadErr = err
		return out
	}
	out.Run = row
	msgs, err := s.ports.Runs.ListAgentMessages(extra, d.Run.ProjectID, d.Run.ThreadID, 200)
	if err != nil {
		out.ReadErr = err
		return out
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].RunID == d.Run.ID && msgs[i].Role == "assistant" {
			asst := msgs[i]
			out.Assistant = &asst
			break
		}
	}
	return out
}

// CancelRun 取消在途 run：运行时取消 + running/queued → canceled + 作废残留待审批；返回更新后的 run。
// 权限与发起人校验在入口完成。
func (s *Service) CancelRun(ctx context.Context, projectID, runID string) (systemdb.AgentRun, error) {
	run, err := s.ports.Runs.GetAgentRun(ctx, projectID, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return systemdb.AgentRun{}, ErrRunNotFound
	}
	if err != nil {
		return systemdb.AgentRun{}, err
	}
	if s.runtime != nil {
		s.runtime.CancelRun(runID)
	}
	if run.Status == systemdb.AgentRunQueued {
		s.cancelQueued(runID)
	}
	finished := time.Now().UTC()
	if run.Status == systemdb.AgentRunRunning || run.Status == systemdb.AgentRunQueued {
		_ = s.transitionRun(ctx, run, systemdb.AgentRunCanceled, "canceled", nil, &finished)
		run.Status = systemdb.AgentRunCanceled
		run.FinishedAt = finished
	}
	if s.questions != nil {
		s.questions.DropRun(runID)
	}
	// run 已终止，残留的 pending 审批不可能再被执行，直接作废，
	// 避免审批页留下永远点不动的待办。
	_ = s.ports.Approvals.CancelRunApprovals(ctx, projectID, runID)
	return run, nil
}

// ResolveConfirm 放行一次工具确认并把持久审批记录收敛为终态；actor 为确认人 Principal.Actor()。
// 等待表里没有该确认项时返回 ErrConfirmationNotFound（run 不存在同样按 ErrRunNotFound）。
func (s *Service) ResolveConfirm(ctx context.Context, projectID, runID, callID string, approve bool, actor string) error {
	if _, err := s.ports.Runs.GetAgentRun(ctx, projectID, runID); err != nil {
		return ErrRunNotFound
	}
	if !s.confirms.Resolve(runID, callID, approve, actor) {
		return ErrConfirmationNotFound
	}
	// 审批队列同步收敛：内存 hub 放行成功后，把持久记录也标成终态，
	// 否则列表页会一直显示这条待办（confirmation_resolved 事件也会再兜一次）。
	if pending, err := s.ports.Approvals.GetPendingAgentApproval(ctx, projectID, runID, callID); err == nil {
		status := systemdb.AgentApprovalDenied
		if approve {
			status = systemdb.AgentApprovalApproved
		}
		_ = s.ports.Approvals.ResolveAgentApproval(ctx, projectID, pending.ID, status, actor)
	}
	return nil
}

// onRunEvent 统一 run 事件的审批落库、RunID 补充与后续写出。
func (s *Service) onRunEvent(ctx context.Context, run systemdb.AgentRun, agent systemdb.CloudAgent, emit func(cloudagent.Event)) func(cloudagent.Event) {
	return func(ev cloudagent.Event) {
		s.recordApprovalEvent(ctx, run, agent, ev)
		if ev.RunID == "" {
			ev.RunID = run.ID
		}
		emit(ev)
	}
}

// recordApprovalEvent 把 confirmation_required / confirmation_resolved 事件
// 同步到 sys_agent_approvals，形成可跨请求查询的审批队列。
//
// 只做尽力而为的持久化：写库失败不阻断 run（内存 confirmHub 仍是执行路径的
// 唯一真相），但会留下「列表页看不到这条待办」的降级，属于可接受损失。
func (s *Service) recordApprovalEvent(ctx context.Context, run systemdb.AgentRun, agent systemdb.CloudAgent, ev cloudagent.Event) {
	if ev.CallID == "" {
		return
	}
	switch ev.Type {
	case "confirmation_required":
		argv, _ := json.Marshal(ev.Argv)
		timeout := s.confirmTimeout()
		var expires time.Time
		if timeout > 0 {
			expires = time.Now().UTC().Add(timeout)
		}
		_, _ = s.ports.Approvals.CreateAgentApproval(ctx, systemdb.AgentApproval{
			ProjectID:   run.ProjectID,
			RunID:       run.ID,
			CallID:      ev.CallID,
			ThreadID:    run.ThreadID,
			AgentID:     agent.ID,
			ToolName:    ev.Name,
			ArgvJSON:    string(argv),
			Message:     ev.Message,
			InitiatorID: run.InitiatorID,
			ExpiresAt:   expires,
		})
	case "confirmation_resolved":
		status := systemdb.AgentApprovalDenied
		if ev.Approve != nil && *ev.Approve {
			status = systemdb.AgentApprovalApproved
		}
		pending, err := s.ports.Approvals.GetPendingAgentApproval(ctx, run.ProjectID, run.ID, ev.CallID)
		if err != nil {
			return
		}
		_ = s.ports.Approvals.ResolveAgentApproval(ctx, run.ProjectID, pending.ID, status, "")
	}
}

// runErrorDetailLimit 是落库错误详情（sys_agent_runs.error）的截断长度（Unicode 字符数），与 cron 错误文本 300 口径一致。
const runErrorDetailLimit = 300

// failRun 把 run 直接标成失败（LLM 未配置等前置失败）。
func (s *Service) failRun(ctx context.Context, run systemdb.AgentRun, msg string) error {
	finished := time.Now().UTC()
	return s.transitionRun(ctx, run, systemdb.AgentRunFailed, msg, nil, &finished)
}

var _ agentbridge.RunFinalizer = (*Service)(nil)

// Finish 实现 agentbridge.RunFinalizer：cron 触发的助手 run 与 HTTP 触发的 run 共用同一套收尾。
func (s *Service) Finish(ctx context.Context, in agentbridge.RunFinish) error {
	return s.finishRun(ctx, in.Run, in.Agent, in.Result, in.Err)
}

// runTerminalTargets 是 run 状态的合法迁移目标（终态无出边；终态 → 同状态视为幂等重复）。
var runTerminalTargets = map[string][]string{
	systemdb.AgentRunQueued:  {systemdb.AgentRunRunning, systemdb.AgentRunCompleted, systemdb.AgentRunFailed, systemdb.AgentRunCanceled},
	systemdb.AgentRunRunning: {systemdb.AgentRunCompleted, systemdb.AgentRunFailed, systemdb.AgentRunCanceled},
}

// transitionRun 是 run 状态迁移的唯一出口：按 run 的当前快照校验目标状态，
// 非法迁移与「终态后重复写」都不落库（仓储另有 LIFE-04 条件更新兜底并发交错）。
// error 列文本由调用方给定：用户取消为 canceled、失败为截断后的分类错误详情（错误码另经指标写入 error_code 列）。
func (s *Service) transitionRun(ctx context.Context, run systemdb.AgentRun, to, detail string, started, finished *time.Time) error {
	if run.Status == to {
		return nil
	}
	if !slices.Contains(runTerminalTargets[run.Status], to) {
		return nil
	}
	return s.ports.Runs.UpdateAgentRunStatus(ctx, run.ProjectID, run.ID, to, detail, started, finished)
}

// finishRun 是 run 的统一收尾：落 assistant 消息（正文或工具卡片）、run 状态与用量、
// 工具 span，并写审计（只记元数据，不落 argv / stdin / LLM 正文）。
// 固定助手会话、群任务与取消路径共用；仓储的单向迁移语义（终态不可覆盖）保证并发收尾幂等。
func (s *Service) finishRun(ctx context.Context, run systemdb.AgentRun, agent systemdb.CloudAgent, res cloudagent.RunResult, runErr error) error {
	status, code, detail := systemdb.AgentRunCompleted, "", ""
	if runErr != nil {
		status = systemdb.AgentRunFailed
		if errors.Is(runErr, context.Canceled) {
			status = systemdb.AgentRunCanceled
		} else {
			classified := agentbridge.ClassifyError(runErr)
			code = classified.Code
			// 错误详情与 SSE error 帧同口径（最终出口的分类文案，非上游原始错误），
			// 截断后落库，供历史消息还原「运行失败: <具体错误>」。
			detail = strutil.TruncateRunes(classified.Message, runErrorDetailLimit)
			if detail == "" {
				detail = strutil.TruncateRunes(runErr.Error(), runErrorDetailLimit)
			}
		}
	}
	// 二期 trace（§10.3）：run 收尾时把工具卡片补写为 tool span（trace_id=run.ID）。
	// 解析失败静默丢弃：工具卡片格式由 gocloudagent 保证，坏数据不应影响 run 收尾。
	_ = s.ports.Runs.RecordAgentToolSpans(run.ProjectID, run.ID, res.ToolCallsJSON)
	if res.Content != "" || len(res.ToolCallsJSON) > 2 {
		if _, err := s.ports.Runs.AppendAgentMessage(ctx, systemdb.AgentMessage{
			ThreadID: run.ThreadID, ProjectID: run.ProjectID, Role: "assistant", Content: res.Content,
			AgentID: agent.ID, ToolCallsJSON: res.ToolCallsJSON, RunID: run.ID,
		}); err != nil {
			return err
		}
	}
	finished := time.Now().UTC()
	if err := s.transitionRun(ctx, run, status, detail, nil, &finished); err != nil {
		return err
	}
	if s.questions != nil {
		s.questions.DropRun(run.ID)
	}
	if err := s.ports.Runs.UpdateAgentRunMetrics(ctx, run.ProjectID, run.ID, systemdb.AgentRun{
		DurationMS: res.DurationMS, PromptTokens: res.PromptTokens, CompletionTokens: res.CompletionTokens,
		ReasoningTokens: res.ReasoningTokens, CachedTokens: res.CachedTokens, ToolCalls: res.ToolCalls,
		ErrorCode: code, Model: res.Model,
	}); err != nil {
		return err
	}
	s.recordRunUsage(ctx, run, res, status, code)
	if s.ports.Audit != nil {
		// planv6.0 v2 §3.3：写能力的审计只记元数据（是否可写 + 工具调用数），
		// 不落 argv / stdin / LLM 正文。
		detail := fmt.Sprintf("run=%s thread=%s agent=%s duration_ms=%d prompt_tokens=%d completion_tokens=%d tool_calls=%d error_code=%s",
			run.ID, run.ThreadID, agent.ID, res.DurationMS, res.PromptTokens, res.CompletionTokens, res.ToolCalls, code)
		_ = s.ports.Audit.Record(ctx, audit.Event{ProjectID: run.ProjectID, PrincipalID: run.InitiatorID, Kind: "agent.run", Status: status, Detail: detail})
	}
	return nil
}

// acquireQueued 为排队中的 run 等待并发槽位：出队后把 queued 行转成 running。
// 失败分三类：排队超时（queue_timeout）、取消（context.Canceled）与停机（ErrStopping）。
func (s *Service) acquireQueued(extra context.Context, d DirectRun) (func(), error) {
	waitCtx, cancel := context.WithTimeout(s.root, s.queueTimeout())
	defer cancel()
	if extra != nil {
		stop := context.AfterFunc(extra, cancel)
		defer stop()
	}
	s.queueCancels.Store(d.Run.ID, cancel)
	defer s.queueCancels.Delete(d.Run.ID)

	release, err := s.scheduler.Acquire(waitCtx, d.Agent.ID, s.concurrencyLimit(d.Agent))
	switch {
	case err == nil:
	case s.stopping.Load() || errors.Is(err, ErrStopping):
		return nil, ErrStopping
	case errors.Is(err, context.DeadlineExceeded):
		return nil, &cloudagent.RunError{Code: "queue_timeout", Message: "排队超时，本轮未执行", Retryable: true}
	case errors.Is(err, context.Canceled):
		return nil, context.Canceled
	default:
		return nil, err
	}
	if d.Run.Status == systemdb.AgentRunQueued {
		started := time.Now().UTC()
		_ = s.transitionRun(context.WithoutCancel(s.root), d.Run, systemdb.AgentRunRunning, "", &started, nil)
	}
	return release, nil
}

// recordRunUsage 记本轮 token 用量；direct 模式（Codex 直连供应商，绕过网关）
// 另补一条只有模型 / 耗时 / token 的合成 trace（无正文、无工具定义）。
func (s *Service) recordRunUsage(ctx context.Context, run systemdb.AgentRun, res cloudagent.RunResult, status, code string) {
	if res.PromptTokens == 0 && res.CompletionTokens == 0 {
		return
	}
	if s.ports.Usage != nil {
		_ = s.ports.Usage.RecordLLM(ctx, run.ProjectID, res.Provider, res.Model, usage.LLMUsage{
			PromptTokens:     res.PromptTokens,
			CompletionTokens: res.CompletionTokens,
			TotalTokens:      res.PromptTokens + res.CompletionTokens,
		})
	}
	if s.ports.Traces == nil || res.LLMMode != agentbridge.ACPModeDirect {
		return
	}
	traceStatus := "ok"
	if status == systemdb.AgentRunFailed {
		traceStatus = "error"
	}
	s.ports.Traces.RecordLLMTrace(systemdb.LLMTrace{
		ProjectID:    run.ProjectID,
		TraceID:      run.ID,
		Caller:       "agent",
		Source:       "agent_acp",
		SpanKind:     "llm",
		Name:         res.Model,
		Model:        res.Model,
		Provider:     res.Provider,
		Status:       traceStatus,
		Stream:       true,
		DurationMs:   res.DurationMS,
		InputTokens:  int64(res.PromptTokens),
		OutputTokens: int64(res.CompletionTokens),
		ErrorCode:    code,
	})
}

// concurrencyLimit 返回该助手的并发上限：助手护栏优先，其次实例默认，最后 3。
func (s *Service) concurrencyLimit(agent systemdb.CloudAgent) int {
	if agent.Guardrails.MaxConcurrency > 0 {
		return agent.Guardrails.MaxConcurrency
	}
	if s.cfg.MaxConcurrentDefault > 0 {
		return s.cfg.MaxConcurrentDefault
	}
	return defaultMaxConcurrency
}

// runGuardrails 把助手记录里的重复调用护栏阈值转成运行时限制。
// 负值按 0 处理，零值仍由运行时归一为默认 4/8；越界组合由 GuardLimits.normalize 兜底。
func runGuardrails(agent systemdb.CloudAgent) cloudagent.GuardrailLimits {
	warn, pause := agent.Guardrails.RepeatWarn, agent.Guardrails.RepeatPause
	if warn < 0 {
		warn = 0
	}
	if pause < 0 {
		pause = 0
	}
	return cloudagent.GuardrailLimits{Warn: warn, Pause: pause}
}

// convergeQueuedRuns 把上一进程残留的 queued 行落 failed + error_code=interrupted：
// 排队只在进程内调度，重启后不会有人再执行它们（Converge 启动时调用一次）。
func (s *Service) convergeQueuedRuns(ctx context.Context) {
	if s.ports.Runs == nil {
		return
	}
	runs, err := s.ports.Runs.ListQueuedAgentRuns(ctx)
	if err != nil {
		return
	}
	finished := time.Now().UTC()
	for _, run := range runs {
		_ = s.ports.Runs.UpdateAgentRunStatus(ctx, run.ProjectID, run.ID, systemdb.AgentRunFailed, "进程重启，排队已中断", nil, &finished)
		_ = s.ports.Runs.UpdateAgentRunMetrics(ctx, run.ProjectID, run.ID, systemdb.AgentRun{ErrorCode: "interrupted"})
	}
}

// GetRun 取单条 run（必须属于该项目）；供运行详情与 run 级 MCP 端点使用。
func (s *Service) GetRun(ctx context.Context, projectID, runID string) (systemdb.AgentRun, error) {
	if s.ports.Runs == nil {
		return systemdb.AgentRun{}, ErrStoreUnavailable
	}
	return s.ports.Runs.GetAgentRun(ctx, projectID, runID)
}

// RunStats 返回窗口内的状态分布；agentID 为空表示整个项目。
func (s *Service) RunStats(ctx context.Context, projectID, agentID string, since time.Time) (systemdb.AgentRunStats, error) {
	if s.ports.Runs == nil {
		return systemdb.AgentRunStats{}, ErrStoreUnavailable
	}
	return s.ports.Runs.AgentRunStatsFor(ctx, projectID, agentID, since)
}

// RunMCPSession 是 run 级 MCP 端点的一次工具装配结果。
type RunMCPSession struct {
	// Tools 是本 run 可见的宿主工具（数据 / CLI / 沙盒 + 规划工具）。
	Tools []agentbridge.MCPTool
	// Invoke 在本 run 的运行上下文里执行工具：主体取令牌主体，事件写入 run 事件环。
	Invoke func(ctx context.Context, name, args string) (string, error)
}

// isTerminalRunStatus 报告 run 是否已进入终态（终态 run 的 run 级端点一律 404）。
func isTerminalRunStatus(status string) bool {
	switch status {
	case systemdb.AgentRunCompleted, systemdb.AgentRunFailed, systemdb.AgentRunCanceled:
		return true
	default:
		return false
	}
}

// RunMCPSession 装配 run 级 MCP 端点要暴露的工具集。
//
// 生命周期与授权：
//   - run 不存在或已终态 → ErrRunNotFound（端点 404，令牌随之失效）；
//   - 主体必须是签发给本 run 的委托令牌（p.RunID == runID 由入口校验）；
//   - 工具的可写性取令牌权限位（委托降权已在签发时完成），执行端仍按策略 fail-closed。
func (s *Service) RunMCPSession(ctx context.Context, projectID, runID string, p auth.Principal) (RunMCPSession, error) {
	if s.ports.Runs == nil || s.ports.Agents == nil {
		return RunMCPSession{}, ErrStoreUnavailable
	}
	run, err := s.ports.Runs.GetAgentRun(ctx, projectID, runID)
	if err != nil || isTerminalRunStatus(run.Status) {
		return RunMCPSession{}, ErrRunNotFound
	}
	agent, err := s.ports.Agents.GetCloudAgent(ctx, projectID, run.AgentID)
	if err != nil {
		return RunMCPSession{}, ErrRunNotFound
	}
	writable := p.HasPermission(auth.DatabaseWrite)
	rc := agentbridge.RunContext{
		ProjectID: projectID, Principal: p, Skills: agentbridge.SkillsForModule(agent.Module),
		RunID: run.ID, ThreadID: run.ThreadID, Writable: writable, IdentityMode: agent.IdentityMode,
		Headless: run.Source == systemdb.AgentRunSourceCron,
	}
	emit := func(ev cloudagent.Event) {
		if ev.Type == "end" {
			return
		}
		if ev.RunID == "" {
			ev.RunID = run.ID
		}
		if s.runtime != nil {
			switch ev.Type {
			case cloudagent.EventTypeQuestionRequired:
				s.runtime.PauseIdle(run.ID)
			case cloudagent.EventTypeQuestionResolved:
				s.runtime.ResumeIdle(run.ID)
			}
		}
		s.emitRunMCPEvent(run.ID, ev)
	}
	tools := make([]agentbridge.MCPTool, 0, 16)
	if provider := s.provider(); provider != nil {
		spec := agentbridge.Agent(agent)
		spec.Writable = writable
		subject := run.InitiatorID
		if subject == "" {
			subject = p.Actor()
		}
		set, err := provider.MCPTools(cloudagent.RunRequest{
			Agent: spec, RunID: run.ID, ThreadID: run.ThreadID, Context: rc, Headless: rc.Headless, Subject: subject,
		})
		if err != nil {
			return RunMCPSession{}, err
		}
		tools = append(tools, set.All()...)
	}
	for _, t := range s.runPlanningToolsForMCP(ctx, projectID, run, agent) {
		tools = append(tools, agentbridge.PlanMCPTool(t))
	}
	byName := make(map[string]agentbridge.MCPTool, len(tools))
	for _, t := range tools {
		byName[t.Name] = t
	}
	invoke := func(ctx context.Context, name, args string) (string, error) {
		tool, ok := byName[name]
		if !ok {
			return "", fmt.Errorf("unknown tool %q", name)
		}
		runCtx := cloudagent.WithRunContext(ctx, cloudagent.RunContext{
			RunID: run.ID, ThreadID: run.ThreadID, Value: rc, Emit: emit,
		})
		return tool.Invoke(runCtx, args)
	}
	return RunMCPSession{Tools: tools, Invoke: invoke}, nil
}

// AgentRunInput 是「门户一键运行」的输入：指定助手与内容，内部建会话与 run。
type AgentRunInput struct {
	ProjectID string
	AgentID   string
	Principal auth.Principal
	Content   string
	Stream    bool
	// Locale 是调用方声明的回复语言（入口已归一，未知为空）。
	Locale string
}

// StartAgentRun 为指定助手新建会话并落一次 run（集群门户的一键运行入口）。
// 会话标题取内容前 40 个字符；后续执行仍走 ExecuteRun，与会话内发消息同一条路径。
func (s *Service) StartAgentRun(ctx context.Context, in AgentRunInput) (DirectRun, error) {
	if s.stopping.Load() {
		return DirectRun{}, ErrStopping
	}
	if strings.TrimSpace(in.AgentID) == "" {
		return DirectRun{}, &InvalidError{Message: "agent_id is required"}
	}
	if strings.TrimSpace(in.Content) == "" {
		return DirectRun{}, ErrRunContentRequired
	}
	agent, err := s.ports.Agents.GetCloudAgent(ctx, in.ProjectID, in.AgentID)
	if err != nil {
		return DirectRun{}, &InvalidError{Message: "agent not found"}
	}
	thread, err := s.ports.Threads.CreateAgentThread(ctx, systemdb.AgentThread{
		ProjectID: in.ProjectID, AgentID: agent.ID,
		Title:     strutil.TruncateRunes(strings.TrimSpace(in.Content), 40),
		CreatedBy: in.Principal.Actor(),
	})
	if err != nil {
		return DirectRun{}, err
	}
	return s.StartDirectRun(ctx, DirectRunInput{
		ProjectID: in.ProjectID, Thread: thread, Principal: in.Principal,
		Content: in.Content, Stream: in.Stream, Locale: in.Locale,
	})
}
