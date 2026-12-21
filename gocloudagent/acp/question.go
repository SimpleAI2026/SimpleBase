// 文件说明：question.go — ACP 提问协议模型与回调：支持 elicitation/create 与提问型权限请求
//
// 用法
//
//	cfg := RunnerConfig{Profile: p, WorkDir: dir, OnQuestion: handler}
//	// handler 在需要用户输入时同步等待回答；Cancel / Close 时 ctx 被取消。
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent（Runtime.Questions 适配）、gocloudagent/acp/runner.go
//	         ▼
//	[本文件] gocloudagent/acp/question.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//
// 主要符号
//
//	var ErrQuestionUnavailable / ErrQuestionTimeout
//	type QuestionOption struct{…}
//	type Question struct{…}
//	type Answer struct{…}
//	type QuestionHandler func(ctx context.Context, q Question) (Answer, error)

package acp

import (
	"context"
	"errors"
)

var (
	// ErrQuestionUnavailable 表示当前运行不支持向用户提问（如 headless 或未配置等待器）。
	ErrQuestionUnavailable = errors.New("acp: question unavailable")
	// ErrQuestionTimeout 表示等待用户回答超过时限。
	ErrQuestionTimeout = errors.New("acp: question timed out")
)

// QuestionOption 是提问给用户的一个可选项。
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Question 描述一次执行内核向用户发起的提问。
type Question struct {
	CallID        string           `json:"call_id"`
	Title         string           `json:"title,omitempty"`
	Body          string           `json:"body"`
	Options       []QuestionOption `json:"options,omitempty"`
	AllowFreeText bool             `json:"allow_free_text"`
	Multi         bool             `json:"multi,omitempty"`
}

// Answer 是用户对一次提问的答复。
type Answer struct {
	Text     string `json:"text,omitempty"`
	OptionID string `json:"option_id,omitempty"`
	Declined bool   `json:"declined,omitempty"`
	TimedOut bool   `json:"timed_out,omitempty"`
}

// QuestionHandler 在执行内核请求用户输入时由宿主阻塞等待并给出答复。
// 返回 ErrQuestionUnavailable 表示无法提问；返回 ErrQuestionTimeout 表示等待超时。
type QuestionHandler func(ctx context.Context, q Question) (Answer, error)
