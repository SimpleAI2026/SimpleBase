// 文件说明：errors.go — 云端运行错误：ErrThreadBusy、RunError 与 ClassifyError

package cloudagent

import (
	"context"
	"errors"
	"net"

	"github.com/voocel/litellm/providers"
)

// ErrThreadBusy 表示同一会话已有运行中的 Agent。
var ErrThreadBusy = errors.New("cloud agent: thread busy")

// RunError 不包含上游原始错误内容，避免 SSE 与审计泄漏凭据。
//
// Retryable 表示「原样重试有可能成功」（瞬时错误）；Resumable 表示「可以基于已有进度继续」
// （瞬时错误与预算耗尽）。两者的区别决定 UI 给「重试」还是「继续」：
// 一次性错误（鉴权失败、模型未配置、策略不可用）两个都不给。
type RunError struct {
	Code      string
	Message   string
	Retryable bool
	Resumable bool
}

func (e *RunError) Error() string { return e.Message }

// RunErrorCodeRunTimeout 是 run 级超时（空闲超时或硬上限）的稳定错误码。
// 与 llm_timeout 分开：后者只表示上游模型/网络调用自身的超时，处理方式不同。
const RunErrorCodeRunTimeout = "run_timeout"

// ClassifyError 把运行内部错误归一化为可安全展示的分类。
//
// 只处理模块自有语义：调用链上游的 llmgateway 哨兵由宿主的
// internal/agentbridge.ClassifyError 先行匹配，再把剩余错误交给这里。
// 注意：本函数只在最终出口调用（HTTP/SSE/任务落库）。agentcore 的
// native→text 回退与 stream→chat 退化依赖原始错误类型与文案，
// 在运行内部提前归一化会让回退失效。
func ClassifyError(err error) *RunError {
	if err == nil {
		return nil
	}
	var re *RunError
	if errors.As(err, &re) {
		return re
	}
	var le *providers.LiteLLMError
	switch {
	case errors.Is(err, ErrThreadBusy):
		return &RunError{Code: "agent_thread_busy", Message: "当前会话仍在运行", Retryable: true}
	case errors.Is(err, errRunIdle):
		return &RunError{Code: RunErrorCodeRunTimeout, Message: "任务运行超时", Retryable: true, Resumable: true}
	case errors.Is(err, context.DeadlineExceeded):
		return &RunError{Code: "llm_timeout", Message: "模型响应超时", Retryable: true, Resumable: true}
	case errors.As(err, &le):
		switch {
		case le.StatusCode == 401 || le.StatusCode == 403 || le.Type == providers.ErrorTypeAuth:
			return &RunError{Code: "llm_auth_failed", Message: "模型服务鉴权失败"}
		case le.StatusCode == 400 || le.StatusCode == 422 || le.Type == providers.ErrorTypeValidation:
			// 请求本身不合法（上下文超长、消息结构错误等）：原样重试只会再失败。
			return &RunError{Code: "llm_upstream_error", Message: "模型请求被上游拒绝"}
		case le.StatusCode == 429 || le.Type == providers.ErrorTypeRateLimit:
			return &RunError{Code: "llm_rate_limited", Message: "模型服务限流，请稍后重试", Retryable: true, Resumable: true}
		case le.Type == providers.ErrorTypeTimeout:
			return &RunError{Code: "llm_timeout", Message: "模型响应超时", Retryable: true, Resumable: true}
		}
	default:
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return &RunError{Code: "llm_timeout", Message: "模型响应超时", Retryable: true, Resumable: true}
		}
	}
	return &RunError{Code: "llm_upstream_error", Message: "模型服务暂时不可用", Retryable: true, Resumable: true}
}
