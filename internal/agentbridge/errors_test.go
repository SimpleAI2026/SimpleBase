// 文件说明：errors_test.go — 最终出口错误分类的回归测试（ACP 错误码透传与密钥不落文案）
//
// 用法
//
//	go test ./internal/agentbridge -run 'TestClassifyError'
//
// 调用架构
//
//	[本文件] internal/agentbridge/errors_test.go
//	         │ 依赖
//	         ▼
//	[下游] gocloudagent/cloudagent
//	[同包] errors.go, modelendpoint.go
//
// 主要符号
//
//	TestClassifyErrorKeepsACPCodes
//	TestClassifyErrorMapsHostSentinels
//	TestClassifyErrorNeverLeaksUpstreamText

package agentbridge

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gocloudagent/cloudagent"
)

// ACP 错误码必须原样透出（run 落库与前端提示依赖稳定值）。
func TestClassifyErrorKeepsACPCodes(t *testing.T) {
	for _, code := range []string{
		ErrCodeACPUnavailable,
		ErrCodeACPHandshakeFailed,
		ErrCodeSubprocessExit,
		ErrCodeQueueTimeout,
		ErrCodeGuardrailPaused,
		ErrCodeProviderIncompatible,
	} {
		wrapped := fmt.Errorf("run failed: %w", &cloudagent.RunError{Code: code, Message: "fixed"})
		got := ClassifyError(wrapped)
		if got == nil || got.Code != code {
			t.Fatalf("code %q 被改写为 %+v", code, got)
		}
	}
}

// 宿主哨兵先于模块分类：模型未配置归一为 llm_not_configured。
func TestClassifyErrorMapsHostSentinels(t *testing.T) {
	if got := ClassifyError(ErrLLMNotConfigured); got == nil || got.Code != "llm_not_configured" {
		t.Fatalf("ErrLLMNotConfigured → %+v", got)
	}
	if got := ClassifyError(nil); got != nil {
		t.Fatalf("nil error → %+v", got)
	}
}

// 未知上游错误只出固定文案，不透传原文（原文可能含密钥）。
func TestClassifyErrorNeverLeaksUpstreamText(t *testing.T) {
	secret := "sk-live-should-never-appear"
	got := ClassifyError(errors.New("upstream 401 for key " + secret))
	if got == nil || strings.Contains(got.Message, secret) {
		t.Fatalf("错误文案泄漏上游原文：%+v", got)
	}
}
