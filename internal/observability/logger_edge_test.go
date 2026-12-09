// 文件说明：logger_edge_test.go — internal/observability 的日志边界测试（nil writer、panic、Sync）
//
// 用法
//
//	go test ./internal/observability -run 'TestNewNilWriterPanics|TestLoggerMethodsAndSync|TestPanicRecoverable'
//
// 调用架构
//
//	[上游] 无（包内测试）
//	         │ 调用本包内部构造函数
//	         ▼
//	[本文件] internal/observability/logger_edge_test.go
//	         │ 依赖
//	         ▼
//	[下游] go.uber.org/zap
//	[同包] logger.go, metrics.go, observability_test.go, stage_timing_metrics.go, zaplog.go
//
// 主要符号
//
//	TestNewNilWriterPanics(t *testing.T)
//	TestLoggerMethodsAndSync(t *testing.T)
//	TestPanicRecoverable(t *testing.T)

package observability

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewNilWriterPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	_ = newZapLogger(nil, InfoLevel)
}

func TestLoggerMethodsAndSync(t *testing.T) {
	var buf bytes.Buffer
	l := newZapLogger(&buf, DebugLevel)
	l.Debug("debug msg")
	l.Warn("warn msg", zap.String("k", "v"))
	l.DPanic("dpanic msg")
	require.NoError(t, l.Sync())
	out := buf.String()
	assert.Contains(t, out, "debug msg")
	assert.Contains(t, out, "warn msg")
	assert.Contains(t, out, "dpanic msg")
	assert.Contains(t, out, `"k":"v"`)
}

func TestPanicRecoverable(t *testing.T) {
	var buf bytes.Buffer
	l := newZapLogger(&buf, DebugLevel)
	require.Panics(t, func() { l.Panic("boom") })
}
