// 文件说明：question.go — 执行内核与宿主 ask_user 工具共用的提问等待编排
//
// 用法
//
//	ans, err := cloudagent.AwaitQuestion(ctx, cloudagent.AskQuestionRequest{
//		RunID: req.RunID, CallID: q.CallID, Subject: req.Subject,
//		Question: q, Headless: req.Headless, Timeout: timeout,
//		Waiter: waiter, Emit: emit,
//	})
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent/runtime.go（ACP 原生通道）、internal/agentbridge（ask_user 工具）
//	         ▼
//	[本文件] gocloudagent/cloudagent/question.go
//	         │ 依赖
//	         ▼
//	[同包] ports.go, run_types.go, confirmation.go
//
// 主要符号
//
//	const DefaultQuestionTimeout
//	type AskQuestionRequest struct{…}
//	func AwaitQuestion(ctx context.Context, req AskQuestionRequest) (Answer, error)

package cloudagent

import (
	"context"
	"errors"
	"strings"
	"time"
)

// DefaultQuestionTimeout 是单次提问的默认等待上限。
const DefaultQuestionTimeout = 30 * time.Minute

// AskQuestionRequest 描述一次向用户发起的提问。
type AskQuestionRequest struct {
	RunID    string
	CallID   string
	Subject  string
	Question Question
	Headless bool
	Timeout  time.Duration

	Waiter QuestionWaiter
	Emit   func(Event)
}

// AwaitQuestion 编排提问事件、预登记、等待用户回答与超时收口。
//
// headless 或无 Waiter 时立即返回 ErrQuestionUnavailable，不发出 question_required；
// 等待超时返回 ErrQuestionTimeout 并发出 question_resolved(resolved=false)，不判定 run 失败。
func AwaitQuestion(ctx context.Context, req AskQuestionRequest) (Answer, error) {
	if req.Headless || req.Waiter == nil {
		return Answer{Declined: true}, ErrQuestionUnavailable
	}
	callID := strings.TrimSpace(req.CallID)
	if callID == "" {
		callID = strings.TrimSpace(req.Question.CallID)
	}
	if callID == "" {
		return Answer{Declined: true}, ErrQuestionUnavailable
	}

	q := req.Question
	q.CallID = callID

	if p, ok := req.Waiter.(QuestionPreparer); ok {
		p.Prepare(req.RunID, callID, req.Subject)
	}
	if req.Emit != nil {
		req.Emit(Event{
			Type:          EventTypeQuestionRequired,
			RunID:         req.RunID,
			CallID:        callID,
			QuestionID:    callID,
			Title:         q.Title,
			Message:       q.Body,
			Options:       eventOptionsFrom(q.Options),
			AllowFreeText: q.AllowFreeText,
		})
	}

	emitResolved := func(resolved bool, answer, msg string) {
		if req.Emit == nil {
			return
		}
		req.Emit(Event{
			Type:       EventTypeQuestionResolved,
			RunID:      req.RunID,
			CallID:     callID,
			QuestionID: callID,
			Resolved:   boolPtr(resolved),
			Answer:     answer,
			Message:    msg,
		})
	}

	timeout := resolveTimeout(req.Timeout, DefaultQuestionTimeout)
	ans, err := req.Waiter.Ask(ctx, req.RunID, callID, req.Subject, q, timeout)
	switch {
	case errors.Is(err, ErrQuestionTimeout):
		ans.TimedOut = true
		emitResolved(false, "", "question_timeout")
		return ans, ErrQuestionTimeout
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		emitResolved(false, "", "canceled")
		return Answer{}, canceledError(ctx)
	case err != nil:
		emitResolved(false, "", err.Error())
		return Answer{Declined: true}, err
	}

	if ans.Declined {
		emitResolved(false, "", "declined")
	} else {
		summary := strings.TrimSpace(ans.Text)
		if summary == "" {
			summary = strings.TrimSpace(ans.OptionID)
		}
		emitResolved(true, summary, "")
	}
	return ans, nil
}

func eventOptionsFrom(in []QuestionOption) []EventOption {
	if len(in) == 0 {
		return nil
	}
	out := make([]EventOption, 0, len(in))
	for _, o := range in {
		out = append(out, EventOption{ID: o.ID, Label: o.Label, Description: o.Description})
	}
	return out
}
