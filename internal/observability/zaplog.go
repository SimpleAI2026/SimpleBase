// 文件说明：zaplog.go — internal/observability 中 Level、InfoLevel 等符号的实现
//
// 用法
//
//	newZapLogger(writer io.Writer, level Level, opts ...Option) *zapLogger
//	(l *zapLogger) Sync() error
//	同包调用：Level → logger.go；InfoLevel → logger.go
//
// 调用架构
//
//	[上游] internal/api, internal/app, internal/audit 等
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/observability/zaplog.go
//	         │
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] logger.go, metrics.go, stage_timing_metrics.go
//	[关键引用] Level ← logger.go
//
// 主要符号
//
//	type Level = zapcore.Level
//	const InfoLevel
//	const ErrorLevel
//	const DebugLevel
//	... 另有 14 个顶层符号

package observability

import (
	"io"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type Level = zapcore.Level

const (
	InfoLevel  Level = zap.InfoLevel
	ErrorLevel Level = zap.ErrorLevel
	DebugLevel Level = zap.DebugLevel
)

type Field = zap.Field

type Option = zap.Option

type zapLogger struct {
	l *zap.Logger // zap.Logger 是并发安全的
}

func newZapLogger(writer io.Writer, level Level, opts ...Option) *zapLogger {
	return newLogger(writer, level, false, opts...)
}

// newZapConsole 使用 zap console 编码器（非 JSON 行）。
func newZapConsole(writer io.Writer, level Level, opts ...Option) *zapLogger {
	return newLogger(writer, level, true, opts...)
}

func newLogger(writer io.Writer, level Level, console bool, opts ...Option) *zapLogger {
	if writer == nil {
		panic("writer is nil")
	}

	encCfg := zap.NewProductionEncoderConfig()
	encCfg.EncodeTime = func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString(t.Format("2006-01-02T15:04:05.000Z0700"))
	}
	encCfg.EncodeLevel = zapcore.CapitalLevelEncoder
	var encoder zapcore.Encoder
	if console {
		encCfg.EncodeDuration = zapcore.StringDurationEncoder
		encoder = zapcore.NewConsoleEncoder(encCfg)
	} else {
		encoder = zapcore.NewJSONEncoder(encCfg)
	}
	core := zapcore.NewCore(
		encoder,
		zapcore.AddSync(writer),
		zapcore.Level(level),
	)

	opts = append(opts, zap.WithCaller(true))
	return &zapLogger{l: zap.New(core, opts...)}
}

func (l *zapLogger) Sync() error { return l.l.Sync() }

func (l *zapLogger) Debug(msg string, field ...Field) {
	l.l.Debug(msg, field...)
}

func (l *zapLogger) Info(msg string, field ...Field) {
	l.l.Info(msg, field...)
}

func (l *zapLogger) Warn(msg string, field ...Field) {
	l.l.Warn(msg, field...)
}

func (l *zapLogger) Error(msg string, field ...Field) {
	l.l.Error(msg, field...)
}

func (l *zapLogger) DPanic(msg string, field ...Field) {
	l.l.DPanic(msg, field...)
}

func (l *zapLogger) Panic(msg string, field ...Field) {
	l.l.Panic(msg, field...)
}

func (l *zapLogger) Fatal(msg string, field ...Field) {
	l.l.Fatal(msg, field...)
}
