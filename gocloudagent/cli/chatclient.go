// 文件说明：chatclient.go — 最小的非流式 OpenAI 兼容 Chat 客户端（group.Planner 用）
//
// 用法
//
//	c := &chatClient{baseURL: cfg.BaseURL, apiKey: key, model: cfg.Model}
//	resp, err := c.Chat(ctx, "", agentcore.ChatRequest{Messages: msgs, Tools: specs})
//
// 调用架构
//
//	[上游] gocloudagent/cli（group_cmd.go → plan.Planner）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/chatclient.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore（ChatClient 契约）、github.com/voocel/litellm/providers
//	[同包] group_cmd.go, config.go
//
// 主要符号
//
//	type chatClient struct{…}
//	func (c *chatClient) Chat(ctx context.Context, scope string, req agentcore.ChatRequest) (agentcore.ChatResponse, error)
//
// 边界：只做「一次非流式补全」，不做多轮循环、不做流式合并。
// 模型不支持原生 tools 时返回 litellm 的结构化错误，让 plan.Planner 按
// 文本协议（TOOL_CALL 单行格式）回退。

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/voocel/litellm/providers"
)

// chatClient 是 OpenAI 兼容 /chat/completions 的最小实现。
type chatClient struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

// chatRequestBody 是请求体。
type chatRequestBody struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	MaxTokens   *int          `json:"max_tokens,omitempty"`
	Temperature *float64      `json:"temperature,omitempty"`
	Tools       []chatTool    `json:"tools,omitempty"`
}

// chatMessage 是一条消息。
type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

// chatTool 是原生 function calling 的工具声明。
type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

// chatFunction 是工具的函数声明。
type chatFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// chatToolCall 是模型发起的一次工具调用。
type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

// chatFunctionCall 是工具调用的名字与参数。
type chatFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// chatResponseBody 是响应体。
type chatResponseBody struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat 执行一次非流式补全。
func (c *chatClient) Chat(ctx context.Context, scope string, req agentcore.ChatRequest) (agentcore.ChatResponse, error) {
	if c == nil || strings.TrimSpace(c.baseURL) == "" {
		return agentcore.ChatResponse{}, fmt.Errorf("cli: chat client has no base_url")
	}
	body := chatRequestBody{
		Model:       req.Model,
		Messages:    make([]chatMessage, 0, len(req.Messages)),
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	if body.Model == "" {
		body.Model = c.model
	}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, chatMessage{
			Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID,
		})
	}
	for _, t := range req.Tools {
		body.Tools = append(body.Tools, chatTool{
			Type: "function",
			Function: chatFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return agentcore.ChatResponse{}, err
	}
	url := strings.TrimRight(c.baseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return agentcore.ChatResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	client := c.client
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return agentcore.ChatResponse{}, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return agentcore.ChatResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return agentcore.ChatResponse{}, chatError(resp.StatusCode, string(payload))
	}
	var out chatResponseBody
	if err := json.Unmarshal(payload, &out); err != nil {
		return agentcore.ChatResponse{}, fmt.Errorf("cli: decode chat response: %w", err)
	}
	result := agentcore.ChatResponse{
		Model:        out.Model,
		FinishReason: "",
		Usage: agentcore.ChatUsage{
			PromptTokens:     out.Usage.PromptTokens,
			CompletionTokens: out.Usage.CompletionTokens,
		},
	}
	if len(out.Choices) > 0 {
		choice := out.Choices[0]
		result.Content = choice.Message.Content
		result.FinishReason = choice.FinishReason
		for _, tc := range choice.Message.ToolCalls {
			result.ToolCalls = append(result.ToolCalls, agentcore.ChatToolCall{
				ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments,
			})
		}
	}
	return result, nil
}

// chatError 把上游错误转成 litellm 的结构化错误：
// 400/422 且文案含 tool/function 时，agentcore.ToolsUnsupported 会判定为
// 「模型不支持原生 tools」，plan.Planner 随即回退到文本协议。
func chatError(status int, body string) error {
	message := agentcore.RedactSecrets(agentcore.Truncate(strings.TrimSpace(body), 2000))
	kind := providers.ErrorTypeProvider
	if status == 400 || status == 422 {
		kind = providers.ErrorTypeValidation
	}
	return &providers.LiteLLMError{
		Type:       kind,
		StatusCode: status,
		Message:    message,
		Provider:   "cli",
		Model:      "",
	}
}
