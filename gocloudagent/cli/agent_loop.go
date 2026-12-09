// 文件说明：runner.go — gocloudagent/cli 中 CLIEvent、CLIUsage 等符号的实现
//
// 用法
//
//	(r *SessionRunner) Run(ctx context.Context, userText string, emit func(CLIEvent)) ...  // Run 执行一轮
//	type CLIEvent（导出类型，同包与上层均可使用）
//	type CLIUsage（导出类型，同包与上层均可使用）
//	同包调用：Run() → command.go, repl.go；SessionRunner → compaction.go, repl.go；historyMessages() → compaction.go
//
// 调用架构
//
//	[上游] gocloudagent
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/runner.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore, gocloudagent/tools
//	[同包] client.go, command.go, compaction.go, config.go, prompt.go 等 9 个
//	[关键引用] Run() ← command.go, repl.go
//
// 主要符号
//
//	type CLIEvent struct {…}
//	type CLIUsage struct {…}
//	type SessionRunner struct {…}
//	type RunResult struct {…}
//	(r *SessionRunner) Run(ctx context.Context, userText string, emit func(CLIEvent)) ...
//	... 另有 7 个顶层符号

package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
	"github.com/linkxzhou/SimpleBase/gocloudagent/tools"
)

// CLIEvent 是 CLI 的一次流式事件。Type 与云端 SSE 事件名保持一致（§13.8），
// 因此脚本可以复用同一套解析。
type CLIEvent struct {
	Type string `json:"type"`
	// 以下字段按 Type 取用。
	Content   string `json:"content,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Message   string `json:"message,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
	// end 事件补 usage/model/duration（planv6.1 O1-1）。
	Usage      *CLIUsage `json:"usage,omitempty"`
	Model      string    `json:"model,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}

// CLIUsage 是一次 run 的 token 统计。
type CLIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens,omitempty"`
}

// SessionRunner 跑一轮对话：装配 agent、消费事件、写 jsonl。
type SessionRunner struct {
	Session *Session
	Client  agentcore.ChatClient
	Tools   []tool.BaseTool
	// Model 是模型名；空表示用服务端默认。
	Model string
	// MaxIterations 是工具调用轮数上限；0 用默认。
	MaxIterations int
	// SystemPrompt 是本轮的系统提示词（CLI 的通用提示，不含项目快照）。
	SystemPrompt string
	// CompactTriggerTokens / CompactKeepTokens 覆盖压缩阈值；0 用默认值（见 compaction.go）。
	CompactTriggerTokens int
	CompactKeepTokens    int
	// Warn 记录降级路径。
	Warn func(msg string, fields ...zap.Field)
	// Redact 在落盘前脱敏；nil 时用 agentcore.RedactSecrets。
	Redact func(string) string
	// Close 在会话结束时回收外部资源（MCP 连接与 stdio 子进程，planv6.2 §5.2）。
	// nil 表示没有需要释放的资源。
	Close func()
}

// RunResult 是一轮的结果。
type RunResult struct {
	Content          string
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	ToolCalls        int
	DurationMS       int64
	Reason           string
	Model            string
}

// maxUserChars 是单条用户消息的字符上限。
const maxUserChars = 32 << 10

// defaultMaxIterations 是 CLI 未显式配置时的模型调用轮数预算，与宿主
// llm.agent_max_iterations 默认值（36）保持同一口径。
const defaultMaxIterations = 36

func (r *SessionRunner) redact(s string) string {
	if r.Redact != nil {
		return r.Redact(s)
	}
	return agentcore.RedactSecrets(s)
}

// Run 执行一轮。emit 可为 nil（headless）。
//
// 落盘的所有文本都经过 RedactSecrets（§5.2 决策）——CLI 是本地工具，
// 用户需要 resume 看到完整历史，所以是「脱敏但不截断」（云端是「不落正文又截断」）。
func (r *SessionRunner) Run(ctx context.Context, userText string, emit func(CLIEvent)) (RunResult, error) {
	if r == nil || r.Client == nil {
		return RunResult{}, errors.New("model client is not configured")
	}
	if r.Session == nil {
		return RunResult{}, errors.New("session is not initialized")
	}
	started := time.Now()
	// planv6.1 O3-7: 重复动作检测（窗口 12 次，同签名最多重复 4 次）。
	detector := newRepeatDetector(12, 4)
	model, usage := newCLIModel(r)
	iterations := resolveIterations(r.MaxIterations)
	// modelName 记录向上游的实际模型（run 结束后塞回 result）。
	modelName := strings.TrimSpace(r.Model)
	instruction := r.SystemPrompt
	if strings.TrimSpace(instruction) == "" {
		instruction = defaultInstruction
	}
	agent, err := newCLIAgent(ctx, instruction, model, r.Tools, iterations)
	if err != nil {
		return RunResult{}, err
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
	// 压缩在本轮历史投影之前：摘要一旦写入，historyMessages 就会只带上切点之后的消息。
	// §13.5 硬约束 3：摘要失败必须保留原路径——不丢历史、不改 Reason、不新增可见错误码，
	// 所以这里只记 warn 并照常继续。
	if _, cerr := r.Compact(ctx); cerr != nil {
		r.warn("gocloudagent: context compaction skipped", zap.String("err", cerr.Error()))
	}
	msgs := r.historyMessages()
	if _, err := r.Session.AppendMessage("user", r.redact(userText)); err != nil {
		return RunResult{}, err
	}
	msgs = append(msgs, agentcore.UserSchemaMessage(agentcore.Truncate(userText, maxUserChars)))

	assistant, toolCalls, runErr := r.consumeEvents(ctx, runner.Run(ctx, msgs), emit, detector)

	// 落盘本轮的最终助手回复（工具轮已在检测到调用时落盘）。
	// 无正文时不写空行——否则 resume 会看到一串空的 assistant 消息。
	// content 先脱敏：result 与落盘必须同一份文本（CLI 是本地工具，脱敏但不截断）。
	content := r.redact(assistant)
	if final := strings.TrimSpace(assistant); final != "" {
		if _, err := r.Session.AppendMessage("assistant", content); err != nil && runErr == nil {
			runErr = err
		}
	}
	return finishCLIRun(cliRunOutcome{
		content:    content,
		toolCalls:  toolCalls,
		usage:      *usage,
		runErr:     runErr,
		iterations: iterations,
		modelName:  modelName,
		started:    started,
	})
}

// newCLIModel 建 CLI 侧的模型适配器与 usage 累加器。
func newCLIModel(r *SessionRunner) (*agentcore.Model, *agentcore.ChatUsage) {
	model := agentcore.NewModel(r.Client, "", strings.TrimSpace(r.Model))
	// 优先走标准 function calling；供应商不支持 tools（400/422）时由 agentcore 自动降级为
	// 文本协议并缓存结论。此前 CLI 恒为文本协议，是因为旧端点的 HTTP DTO 根本没有 tools
	// 字段（被迫回退），不是设计选择；文本协议要求模型手写 TOOL_CALL，格式稍有偏差就会
	// 整轮失败。服务端 OpenAI 兼容出口补齐 tools 后，这里切回标准协议。
	model.Protocol = "auto"
	model.Warn = r.Warn
	usage := &agentcore.ChatUsage{}
	model.Usage = func(u agentcore.ChatUsage) {
		usage.PromptTokens += u.PromptTokens
		usage.CompletionTokens += u.CompletionTokens
		usage.ReasoningTokens += u.ReasoningTokens
	}
	return model, usage
}

// newCLIAgent 把指令、模型与本机工具装成一个可运行的 agent。
func newCLIAgent(ctx context.Context, instruction string, model *agentcore.Model, tools []tool.BaseTool, iterations int) (adk.Agent, error) {
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "gocloudagent-cli",
		Description: "Local coding assistant",
		Instruction: instruction,
		Model:       model,
		ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{
			Tools: tools, UnknownToolsHandler: unknownToolHandler,
			ExecuteSequentially: true,
		}},
		MaxIterations: iterations,
	})
	if err != nil {
		return nil, fmt.Errorf("create agent: %w", err)
	}
	return agent, nil
}

// consumeEvents 消费 agent 的事件流：正文累加进 assistant，工具调用与结果
// 立刻落盘（顺序决定 resume 能否按 user → assistant → tool 还原）。
func (r *SessionRunner) consumeEvents(ctx context.Context, iter *adk.AsyncIterator[*adk.AgentEvent], emit func(CLIEvent), detector *repeatDetector) (string, int, error) {
	var assistant strings.Builder
	var runErr error
	toolCalls := 0
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event == nil {
			continue
		}
		if event.Err != nil {
			runErr = event.Err
			break
		}
		if event.Output == nil {
			continue
		}
		if event.Output.MessageOutput == nil {
			continue
		}
		mv := event.Output.MessageOutput
		if mv.Role == schema.Tool {
			content, name := agentcore.ConsumeVariant(mv)
			name = cmp.Or(mv.ToolName, name)
			callID := ""
			if mv.Message != nil {
				callID = mv.Message.ToolCallID
			}
			content = agentcore.Truncate(content, tools.ShellOutputLimit)
			isErr := resultIsError(content)
			if _, err := r.Session.AppendToolResult(callID, name, r.redact(content), isErr); err != nil {
				runErr = err
				break
			}
			if emit != nil {
				emit(CLIEvent{Type: "tool_result", CallID: callID, Name: name, Content: r.redact(content), IsError: isErr})
			}
			continue
		}
		if mv.Role == schema.Assistant || mv.Role == "" {
			msg, err := agentcore.ConsumeAssistant(mv, func(ce agentcore.ConsumeEvent) {
				if emit != nil {
					emit(CLIEvent{Type: ce.Type, Content: ce.Content, CallID: ce.CallID, Name: ce.Name, Arguments: ce.Arguments})
				}
			}, &assistant)
			if err != nil {
				runErr = err
				break
			}
			if msg != nil && len(msg.ToolCalls) > 0 {
				// 立即落盘这一轮助手（含工具调用），必须在工具结果之前，
				// 否则 jsonl 里会变成 user → tool → assistant 的错误顺序。
				calls := make([]EntryToolCa, 0, len(msg.ToolCalls))
				for _, tc := range msg.ToolCalls {
					// O3-7: 检测重复工具调用（在落盘前检测，超限时终止循环）。
					if warn := detector.record(tc.Function.Name, tc.Function.Arguments); warn != "" {
						runErr = fmt.Errorf("%s", warn) // 变成 error 让上层拿到 reason="error"
						break
					}
					toolCalls++
					// 落盘与对外事件只用脱敏后的参数；工具本身仍按模型给出的原始参数执行。
					args := r.redact(tc.Function.Arguments)
					calls = append(calls, EntryToolCa{ID: tc.ID, Name: tc.Function.Name, Arguments: args})
					if emit != nil {
						emit(CLIEvent{Type: "tool_call", CallID: tc.ID, Name: tc.Function.Name, Arguments: args})
					}
				}
				if runErr != nil { // 重复超限，退出工具轮
					break
				}
				if _, err := r.Session.AppendToolCall(r.redact(assistant.String()), calls); err != nil {
					runErr = err
					break
				}
				assistant.Reset()
			}
		}
	}
	return assistant.String(), toolCalls, runErr
}

// resolveIterations 归一模型调用轮数预算：0 或负数取默认值 36。
func resolveIterations(n int) int {
	if n > 0 {
		return n
	}
	return defaultMaxIterations
}

// cliRunOutcome 是事件循环的产出，供 finishCLIRun 组装结果。
type cliRunOutcome struct {
	content    string
	toolCalls  int
	usage      agentcore.ChatUsage
	runErr     error
	iterations int
	modelName  string
	started    time.Time
}

// finishCLIRun 把产出与错误分类成 RunResult。判断顺序与拆分前一致：
// 取消与真错误要把 error 一并返回，否则上层会把中断当成正常结束。
func finishCLIRun(out cliRunOutcome) (RunResult, error) {
	result := RunResult{
		Content: out.content, PromptTokens: out.usage.PromptTokens,
		CompletionTokens: out.usage.CompletionTokens, ReasoningTokens: out.usage.ReasoningTokens,
		ToolCalls: out.toolCalls, DurationMS: time.Since(out.started).Milliseconds(),
		Reason: "stop", Model: out.modelName,
	}
	if errors.Is(out.runErr, adk.ErrExceedMaxIterations) {
		result.Content += fmt.Sprintf("\n本轮预算已用尽（%d 轮模型调用）。发送「继续」可以从这里接着做。", out.iterations)
		result.Reason = "max_iterations"
		return result, nil
	}
	// planv6.1 O2-5: 检测 max_tokens 截断（非流式路径）——输出不完整但非失败。
	if errors.Is(out.runErr, agentcore.ErrMaxTokensExceeded) {
		result.Content += "\n\n⚠️ 输出被 max_tokens 截断，内容可能不完整。可尝试拆分任务或提高 token 限额。"
		result.Reason = "length"
		return result, nil
	}
	if errors.Is(out.runErr, context.Canceled) {
		result.Reason = "canceled"
		return result, context.Canceled
	}
	if out.runErr != nil {
		result.Reason = "error"
		return result, out.runErr
	}
	return result, nil
}

// historyMessages 把会话历史投影成 eino 消息（含最近的压缩摘要）。
//
// 每条消息经 entryToSchema 还原：assistant 的 tool_calls 必须一并带上，
// 否则其后的 tool 结果在原生协议下是孤儿结果。
func (r *SessionRunner) historyMessages() []*schema.Message {
	msgs := r.Session.Messages()
	out := make([]*schema.Message, 0, len(msgs)+2)
	if compaction, ok := r.Session.LatestCompaction(); ok {
		out = append(out, agentcore.SystemSchemaMessage("[compacted]\n"+compaction.Summary))
	}
	for _, m := range msgs {
		out = append(out, entryToSchema(m))
	}
	return out
}

// warn 是降级路径的日志出口；未注入 Warn 时 no-op（不写 stderr，避免打扰终端输出）。
func (r *SessionRunner) warn(msg string, fields ...zap.Field) {
	if r != nil && r.Warn != nil {
		r.Warn(msg, fields...)
	}
}

// unknownToolHandler 把未注册工具名转成错误结果，而不是让整轮失败（§13.1）。
func unknownToolHandler(_ context.Context, name, _ string) (string, error) {
	return tools.ErrEnvelope("unknown_tool", "未知工具: "+name), nil
}

func resultIsError(content string) bool {
	var env struct {
		OK *bool `json:"ok"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(content)), &env) != nil {
		return false
	}
	return env.OK != nil && !*env.OK
}

// defaultInstruction 是 CLI 的通用系统提示。
const defaultInstruction = `You are a local coding assistant running on the user's machine.

Guidelines:
- Inspect before you change: prefer read, glob and grep to understand the code.
- Use bash for build, test and git inspection; avoid destructive commands.
- Keep answers short and concrete. Cite file:line when you reference code.
- Never print secrets, tokens or credentials, even if you find them.
- If a tool returns an error envelope, read the code field and adapt instead of repeating the same call.`
