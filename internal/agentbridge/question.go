// 文件说明：question.go — 宿主 run 级 MCP 工具 ask_user：供没有原生提问能力的执行内核向用户提问
//
// 用法
//
//	tools = append(tools, askUserTool(r, req)) // 在 run_tools.go 注册
//
// 调用架构
//
//	[上游] internal/agentbridge/run_tools.go（MCPTools）
//	         ▼
//	[本文件] internal/agentbridge/question.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent（AwaitQuestion / QuestionWaiter）
//	[同包] mcptool.go, runtime_provider.go

package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

type askUserOptionInput struct {
	ID          string `json:"id" jsonschema:"Option identifier"`
	Label       string `json:"label" jsonschema:"Display label for the option"`
	Description string `json:"description,omitempty" jsonschema:"Optional option description"`
}

type askUserInput struct {
	Question      string               `json:"question" jsonschema:"Question to ask the user"`
	Title         string               `json:"title,omitempty" jsonschema:"Optional short title for the question card"`
	Options       []askUserOptionInput `json:"options,omitempty" jsonschema:"Optional structured choices for the user"`
	AllowFreeText *bool                `json:"allow_free_text,omitempty" jsonschema:"Whether free-form text is allowed (defaults to true when no options)"`
	Context       string               `json:"context,omitempty" jsonschema:"Optional background context shown alongside the question"`
}

func askUserTool(r *RuntimeProvider, req cloudagent.RunRequest) MCPTool {
	return newMCPTool("ask_user",
		"Ask the user a clarifying question or request missing inputs/decisions and pause until they answer. Use this instead of guessing when requirements, credentials, target environment, or preferences are unclear.",
		true,
		func(ctx context.Context, in askUserInput) (string, error) {
			question := strings.TrimSpace(in.Question)
			if question == "" {
				return "", errors.New("question is required")
			}
			body := question
			if extra := strings.TrimSpace(in.Context); extra != "" {
				body += "\n\n" + extra
			}
			allowFreeText := len(in.Options) == 0
			if in.AllowFreeText != nil {
				allowFreeText = *in.AllowFreeText
			}
			opts := make([]cloudagent.QuestionOption, 0, len(in.Options))
			for _, o := range in.Options {
				id := strings.TrimSpace(o.ID)
				label := strings.TrimSpace(o.Label)
				if id == "" {
					id = label
				}
				if label == "" {
					label = id
				}
				if id == "" {
					continue
				}
				opts = append(opts, cloudagent.QuestionOption{
					ID:          id,
					Label:       label,
					Description: strings.TrimSpace(o.Description),
				})
			}

			rc, _ := hostContext(req.Context)
			var emit func(cloudagent.Event)
			if runCtx, ok := cloudagent.RunContextFrom(ctx); ok && runCtx.Emit != nil {
				emit = runCtx.Emit
			} else if rc.Emit != nil {
				emit = rc.Emit
			}
			callID := ToolCallIDFrom(ctx)
			if callID == "" {
				callID = "ask-" + uuid.NewString()
			}
			subject := strings.TrimSpace(req.Subject)
			if subject == "" {
				subject = rc.Principal.Actor()
			}

			ans, err := cloudagent.AwaitQuestion(ctx, cloudagent.AskQuestionRequest{
				RunID:    req.RunID,
				CallID:   callID,
				Subject:  subject,
				Headless: req.Headless || rc.Headless,
				Timeout:  r.questionTimeout(),
				Waiter:   r.Questions,
				Emit:     emit,
				Question: cloudagent.Question{
					CallID:        callID,
					Title:         strings.TrimSpace(in.Title),
					Body:          body,
					Options:       opts,
					AllowFreeText: allowFreeText,
				},
			})
			switch {
			case errors.Is(err, cloudagent.ErrQuestionUnavailable):
				return marshalAskResult(map[string]any{
					"declined":    true,
					"unavailable": true,
					"reason":      "question_unavailable",
				}), nil
			case errors.Is(err, cloudagent.ErrQuestionTimeout):
				return marshalAskResult(map[string]any{
					"timed_out": true,
					"reason":    "question_timeout",
				}), nil
			case err != nil:
				return "", err
			case ans.Declined:
				return marshalAskResult(map[string]any{"declined": true}), nil
			default:
				out := map[string]any{}
				if ans.Text != "" {
					out["answer"] = ans.Text
				}
				if ans.OptionID != "" {
					out["option_id"] = ans.OptionID
				}
				return marshalAskResult(out), nil
			}
		},
	)
}

func marshalAskResult(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
