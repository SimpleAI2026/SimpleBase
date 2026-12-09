// 文件说明：runtime_wrapup.go — 模型调用轮数预算耗尽时的收尾调用
//
// 用法
//
//	tail, err := (r *Runtime) wrapUpBudget(ctx, req, chatModel, assistant, cards, tr)   // 由 StartRun 在 ErrExceedMaxIterations 后调用
//
// 调用架构
//
//	[上游] gocloudagent/cloudagent（runtime.StartRun）
//	         │ 同包调用
//	         ▼
//	[本文件] gocloudagent/cloudagent/runtime_wrapup.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/agentcore，eino schema
//
// 达到 MaxIterations 时模型本来没有机会基于最后一轮工具结果作答（第 N+1 次生成被拒），
// 用户只能拿到半句话加一行「已达到上限」。这里用本轮已登记的工具卡片拼一段文字纪要，
// 再做一次**不带工具**的生成，让助手给出结论、未完成事项与下一步。
// 取消 / 超时不触发；收尾失败只是没有尾段，不影响既有结果。

package cloudagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"

	"github.com/linkxzhou/SimpleBase/gocloudagent/agentcore"
)

// 收尾调用的规模上限：纪要单条与总量（字符）、输出 token 数。
const (
	wrapUpCardChars   = 1500
	wrapUpTotalChars  = 12000
	wrapUpMaxTokens   = 600
	wrapUpNoticeChars = 4000
)

// WrapUpNotice 是预算耗尽时追加在助手消息末尾的说明：N 是模型调用轮数预算（不是工具调用次数）。
// 措辞强调「已完成一部分、可以继续」，避免被读成失败。
func WrapUpNotice(iterations int) string {
	return fmt.Sprintf("本轮预算已用尽（%d 轮模型调用）。已完成上面的部分，发送「继续」可以从这里接着做。", iterations)
}

const wrapUpNudge = "本轮的工具调用预算已经用完，不能再调用任何工具。" +
	"请只基于上面已获得的工具结果，用用户的语言给出：1）目前已经完成的事实；2）尚未完成或失败的事项及原因；3）建议的下一步。" +
	"不要编造未出现在工具结果里的数据，不要输出工具调用。"

// wrapUpBudget 生成预算耗尽后的收尾正文；返回空串表示没有可用尾段。
func (r *Runtime) wrapUpBudget(ctx context.Context, req RunRequest, chatModel *agentcore.Model, assistant string, cards []map[string]any, tr Tracer) (string, error) {
	if chatModel == nil || ctx.Err() != nil {
		return "", ctx.Err()
	}
	msgs := historyToSchema(req.History)
	msgs = append(msgs, schema.UserMessage(agentcore.Truncate(req.UserText, maxUserChars)))
	if text := strings.TrimSpace(assistant); text != "" {
		msgs = append(msgs, schema.AssistantMessage(agentcore.Truncate(text, wrapUpNoticeChars), nil))
	}
	msgs = append(msgs, schema.UserMessage(toolTranscript(cards)+"\n\n"+wrapUpNudge))
	tokens := wrapUpMaxTokens
	started := time.Now()
	resp, err := chatModel.Generate(ctx, msgs, model.WithMaxTokens(tokens))
	if errors.Is(err, agentcore.ErrMaxTokensExceeded) && resp != nil && strings.TrimSpace(resp.Content) != "" {
		// 结论写到一半被 max_tokens 截断：仍然比没有尾段好，照常采用。
		err = nil
	}
	if err != nil {
		if ctx.Err() == nil {
			tr.Warn("gocloudagent: wrap-up after max iterations failed", zap.String("run_id", req.RunID), zap.String("err", agentcore.Truncate(err.Error(), 200)))
		}
		return "", err
	}
	tr.Meta("gocloudagent: wrap-up after max iterations",
		zap.String("run_id", req.RunID),
		zap.Int64("duration_ms", time.Since(started).Milliseconds()),
		zap.Int("cards", len(cards)),
	)
	return strings.TrimSpace(resp.Content), nil
}

// toolTranscript 把工具卡片拼成给模型看的文字纪要（按调用顺序；单条与总量截断）。
func toolTranscript(cards []map[string]any) string {
	if len(cards) == 0 {
		return "（本轮没有执行过任何工具。）"
	}
	var b strings.Builder
	b.WriteString("本轮已执行的工具调用与结果（按时间顺序）：\n")
	remaining := wrapUpTotalChars
	for i, card := range cards {
		content, _ := card["content"].(string)
		if strings.TrimSpace(content) == "" {
			continue
		}
		name, _ := card["name"].(string)
		args, _ := card["arguments"].(string)
		line := fmt.Sprintf("%d. %s %s → %s\n", i+1, name, agentcore.Truncate(args, 200), agentcore.Truncate(content, wrapUpCardChars))
		if n := utf8.RuneCountInString(line); n > remaining {
			b.WriteString("…（其余结果已省略）\n")
			break
		} else {
			remaining -= n
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}
