// 文件说明：zaplog_test.go — internal/observability 的日志构造与级别测试
//
// 用法
//
//	go test ./internal/observability -run 'TestNewLogger|TestNewConsoleLogger|TestLogLevels|TestZapLevels'
//
// 调用架构
//
//	[上游] 无（包内测试）
//	         │ 调用本包内部构造函数
//	         ▼
//	[本文件] internal/observability/zaplog_test.go
//	         │ 依赖
//	         ▼
//	[下游] go.uber.org/zap
//	[同包] logger.go, logger_edge_test.go, metrics.go, observability_test.go, zaplog.go
//
// 主要符号
//
//	TestNewLogger(t *testing.T)
//	TestNewConsoleLogger(t *testing.T)
//	TestLogLevels(t *testing.T)
//	TestZapLevels(t *testing.T)

package observability

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestNewLogger(t *testing.T) {
	var buf bytes.Buffer
	l := newZapLogger(&buf, DebugLevel)

	l.Info("info message", zap.String("key", "value"))
	l.Debug("debug message")
	l.Error("error message")

	output := buf.String()
	assert.Contains(t, output, "info message")
	assert.Contains(t, output, "debug message")
	assert.Contains(t, output, "error message")
	assert.Contains(t, output, "value")
}

func TestNewConsoleLogger(t *testing.T) {
	var buf bytes.Buffer
	l := newZapConsole(&buf, InfoLevel)
	l.Info("console-line", zap.String("k", "v"))
	out := buf.String()
	assert.Contains(t, out, "console-line")
	assert.NotEqual(t, '{', out[0])
}

func TestLogLevels(t *testing.T) {
	var buf bytes.Buffer
	l := newZapLogger(&buf, ErrorLevel)

	l.Info("info message")   // Should be ignored
	l.Debug("debug message") // Should be ignored
	l.Error("error message") // Should be logged

	output := buf.String()
	assert.NotContains(t, output, "info message")
	assert.NotContains(t, output, "debug message")
	assert.Contains(t, output, "error message")
}

func TestZapLevels(t *testing.T) {
	assert.True(t, ErrorLevel > InfoLevel)
	assert.True(t, InfoLevel > DebugLevel)
	assert.Equal(t, zapcore.InfoLevel, Level(0))
	assert.Equal(t, zapcore.ErrorLevel, Level(2))
}
