// 文件说明：question.go — 用户提问的进程内等待表（QuestionHub）与 AnswerQuestion 用例
//
// 用法
//
//	questions := NewQuestionHub()                                       // app 先构造，注入 Runtime.Questions 与 RuntimeProvider.Questions
//	ans, err := questions.Ask(ctx, runID, callID, initiator, q, timeout) // 实现 cloudagent.QuestionWaiter
//	err := svc.AnswerQuestion(ctx, projectID, principal, runID, callID, ans) // HTTP 接口提交答案或拒绝
//
// 调用架构
//
//	[上游] internal/app（装配）、internal/api（AnswerQuestion）、gocloudagent/cloudagent（Ask / Prepare）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentrun/question.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent（QuestionWaiter 契约）、internal/auth
//	[同包] service.go, run.go, errors.go
//
// 主要符号
//
//	type QuestionHub struct{…}
//	func NewQuestionHub() *QuestionHub
//	func (h *QuestionHub) Prepare(runID, callID, initiator string)
//	func (h *QuestionHub) Ask(ctx, runID, callID, initiator string, q cloudagent.Question, timeout time.Duration) (cloudagent.Answer, error)
//	func (h *QuestionHub) Answer(runID, callID string, ans cloudagent.Answer, caller string, admin bool) error
//	func (h *QuestionHub) DropRun(runID string)
//	func (s *Service) AnswerQuestion(ctx, projectID string, principal auth.Principal, runID, callID string, ans cloudagent.Answer) error

package agentrun

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/auth"
)

// QuestionHub 是用户提问的进程内等待表：Ask 登记等待，Answer 投递用户回答或拒绝。
// 实现 cloudagent.QuestionWaiter 与 cloudagent.QuestionPreparer。
type QuestionHub struct {
	mu         sync.Mutex
	pending    map[string]chan cloudagent.Answer
	answered   map[string]bool
	initiators map[string]string
}

func NewQuestionHub() *QuestionHub {
	return &QuestionHub{
		pending:    map[string]chan cloudagent.Answer{},
		answered:   map[string]bool{},
		initiators: map[string]string{},
	}
}

func questionKey(runID, callID string) string { return runID + "\n" + callID }

// Prepare 在 question_required 事件发出前预登记等待通道，消除「回答先于 Ask 到达」竞态。
func (h *QuestionHub) Prepare(runID, callID, initiator string) {
	if h == nil {
		return
	}
	h.prepare(runID, callID, initiator)
}

func (h *QuestionHub) prepare(runID, callID, initiator string) chan cloudagent.Answer {
	key := questionKey(runID, callID)
	h.mu.Lock()
	if h.pending == nil {
		h.pending = map[string]chan cloudagent.Answer{}
	}
	if h.answered == nil {
		h.answered = map[string]bool{}
	}
	if h.initiators == nil {
		h.initiators = map[string]string{}
	}
	delete(h.answered, key)
	ch, ok := h.pending[key]
	if !ok {
		ch = make(chan cloudagent.Answer, 1)
		h.pending[key] = ch
	}
	if initiator != "" {
		h.initiators[runID] = initiator
	}
	h.mu.Unlock()
	return ch
}

// Ask 阻塞等待用户回答直到收到答案、超过 timeout 或 ctx 取消。
func (h *QuestionHub) Ask(ctx context.Context, runID, callID, initiator string, _ cloudagent.Question, timeout time.Duration) (cloudagent.Answer, error) {
	if h == nil {
		return cloudagent.Answer{Declined: true}, cloudagent.ErrQuestionUnavailable
	}
	ch := h.prepare(runID, callID, initiator)
	defer h.releasePending(runID, callID)

	if timeout <= 0 {
		timeout = cloudagent.DefaultQuestionTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case ans := <-ch:
		return ans, nil
	case <-timer.C:
		h.markExpired(runID, callID)
		return cloudagent.Answer{TimedOut: true}, cloudagent.ErrQuestionTimeout
	case <-ctx.Done():
		h.markExpired(runID, callID)
		return cloudagent.Answer{}, ctx.Err()
	}
}

func (h *QuestionHub) releasePending(runID, callID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	delete(h.pending, questionKey(runID, callID))
	h.mu.Unlock()
}

func (h *QuestionHub) markExpired(runID, callID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	if h.answered == nil {
		h.answered = map[string]bool{}
	}
	h.answered[questionKey(runID, callID)] = true
	h.mu.Unlock()
}

// Answer 投递一次用户回答或拒绝；校验发起人（或项目管理员）、未重复且未过期。
func (h *QuestionHub) Answer(runID, callID string, ans cloudagent.Answer, caller string, admin bool) error {
	if h == nil {
		return ErrQuestionNotFound
	}
	key := questionKey(runID, callID)
	h.mu.Lock()
	ch := h.pending[key]
	already := h.answered[key]
	initiator := h.initiators[runID]
	h.mu.Unlock()

	if ch == nil {
		if already {
			return ErrQuestionExpired
		}
		return ErrQuestionNotFound
	}
	if !admin && initiator != "" && caller != "" && initiator != caller {
		return ErrQuestionDenied
	}
	h.mu.Lock()
	if h.answered[key] || h.pending[key] != ch {
		h.mu.Unlock()
		return ErrQuestionExpired
	}
	select {
	case ch <- ans:
		h.answered[key] = true
		delete(h.pending, key)
		h.mu.Unlock()
		return nil
	default:
		h.mu.Unlock()
		return ErrQuestionExpired
	}
}

// DropRun 在 run 结束或取消时清理该 run 的全部提问记录，避免内存增长。
func (h *QuestionHub) DropRun(runID string) {
	if h == nil || runID == "" {
		return
	}
	prefix := runID + "\n"
	h.mu.Lock()
	delete(h.initiators, runID)
	for k := range h.pending {
		if strings.HasPrefix(k, prefix) {
			delete(h.pending, k)
		}
	}
	for k := range h.answered {
		if strings.HasPrefix(k, prefix) {
			delete(h.answered, k)
		}
	}
	h.mu.Unlock()
}

// AnswerQuestion 校验项目归属、run 运行态与主体权限，并放行等待中的提问。
func (s *Service) AnswerQuestion(ctx context.Context, projectID string, principal auth.Principal, runID, callID string, ans cloudagent.Answer) error {
	if s.ports.Runs == nil {
		return ErrStoreUnavailable
	}
	run, err := s.ports.Runs.GetAgentRun(ctx, projectID, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunNotFound
	}
	if err != nil {
		return err
	}
	isAdmin := principal.HasPermission(auth.ProjectAdmin)
	actor := principal.Actor()
	if !isAdmin && run.InitiatorID != "" && actor != "" && run.InitiatorID != actor {
		return ErrQuestionDenied
	}
	if isTerminalRunStatus(run.Status) {
		return ErrQuestionExpired
	}
	if s.questions == nil {
		return ErrQuestionNotFound
	}
	return s.questions.Answer(runID, callID, ans, actor, isAdmin)
}
