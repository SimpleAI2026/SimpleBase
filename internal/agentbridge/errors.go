// 文件说明：errors.go — internal/agentbridge 的最终出口错误分类（ClassifyError）
//
// 用法
//
//	ClassifyError(err error) *cloudagent.RunError  // 只在 HTTP 响应 / SSE 终态 / 任务落库处调用
//	同包调用：ClassifyError() → cron_agent.go
//
// 调用架构
//
//	[上游] internal/api, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/agentbridge/errors.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent, internal/llmgateway
//	[同包] cron_agent.go, modelendpoint.go, principal.go, runtime_provider.go
//	[关键引用] ClassifyError() ← cron_agent.go
//
// 主要符号
//
//	const ErrCodeACPUnavailable / ErrCodeACPHandshakeFailed / ErrCodeSubprocessExit /
//	      ErrCodeQueueTimeout / ErrCodeGuardrailPaused / ErrCodeProviderIncompatible
//	ClassifyError(err error) *cloudagent.RunError
//
// ACP 运行时的错误码由 gocloudagent/cloudagent 与 internal/agentrun 以 *cloudagent.RunError 产出，
// 本层只保证「不被改写、原样透出」；宿主自己的哨兵（llmgateway、模型未配置）先在此匹配。
package agentbridge

import (
	"errors"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
	"github.com/linkxzhou/SimpleBase/internal/llmgateway"
)

// ACP 运行时的稳定错误码：run 落库、SSE 终态与前端提示共用同一组值。
const (
	// ErrCodeACPUnavailable 表示本实例未启用 ACP 运行时（agent.acp.enabled=false 或缺二进制）。
	ErrCodeACPUnavailable = "acp_unavailable"
	// ErrCodeACPHandshakeFailed 表示 codex-acp 握手（initialize / session/new）失败或超时。
	ErrCodeACPHandshakeFailed = "acp_handshake_failed"
	// ErrCodeSubprocessExit 表示适配器子进程异常退出（stdout EOF）。
	ErrCodeSubprocessExit = "subprocess_exit"
	// ErrCodeQueueTimeout 表示排队等待超过 agent.acp.queue_timeout。
	ErrCodeQueueTimeout = "queue_timeout"
	// ErrCodeGuardrailPaused 表示连续重复调用触发护栏暂停阈值。
	ErrCodeGuardrailPaused = "guardrail_paused"
	// ErrCodeProviderIncompatible 表示供应商不支持 Responses API（需把 llm_mode 设为 gateway）。
	ErrCodeProviderIncompatible = "llm_provider_incompatible"
)

// ClassifyError 是最终出口的统一错误分类。
//
// 顺序有讲究：llmgateway 与本包的哨兵只在宿主侧可见，必须先匹配；剩余错误
// （供应商错误、ACP 运行时错误、上下文、网络超时、线程忙）交给 cloudagent.ClassifyError，
// 其中 *cloudagent.RunError 会原样透出（ACP 错误码因此不被改写）。两处都只产出固定文案，
// 不透传上游原文，也不含模型凭据。
//
// 本函数只用于「错误已经终结」的位置：HTTP 响应、SSE 终态、任务落库。运行内部必须保留
// 原始错误类型，否则「不得重试」判定会失效。
func ClassifyError(err error) *cloudagent.RunError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, llmgateway.ErrModelNotAllowed):
		return &cloudagent.RunError{Code: "llm_model_not_allowed", Message: "模型不在允许列表中"}
	case errors.Is(err, llmgateway.ErrNoProviders),
		errors.Is(err, llmgateway.ErrProviderNotFound),
		errors.Is(err, llmgateway.ErrModelNotConfigured),
		errors.Is(err, ErrLLMNotConfigured):
		// 一次性错误：重试与续跑都只会再失败，两个入口都不给。
		return &cloudagent.RunError{Code: "llm_not_configured", Message: "模型服务未配置"}
	}
	return cloudagent.ClassifyError(err)
}
