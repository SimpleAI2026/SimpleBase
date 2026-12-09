// 文件说明：context_test.go — internal/api 的单元测试（TestRequestIDContext、TestProjectContextRoundTrip 等）
//
// 用法
//
//	go test ./internal/api -run 'TestRequestIDContext|TestProjectContextRoundTrip|TestPrincipalContextRoundTrip|TestZapFields'
//
// 调用架构
//
//	[上游] internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] internal/api/context_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] adapter.go, adapters_test.go, agent_active_runs_test.go, agent_approval_handler.go, agent_crud_handler.go 等 207 个
//
// 主要符号
//
//	TestRequestIDContext(t *testing.T)
//	TestProjectContextRoundTrip(t *testing.T)
//	TestPrincipalContextRoundTrip(t *testing.T)
//	TestZapFields(t *testing.T)
//	TestNullWriter(t *testing.T)

package api

import (
	"context"
	"testing"
	"time"

	"github.com/linkxzhou/SimpleBase/internal/auth"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestRequestIDContext(t *testing.T) {
	if RequestIDFromContext(context.Background()) != "" {
		t.Fatal("empty context should yield empty rid")
	}
	ctx := WithRequestID(context.Background(), "abc-123")
	if got := RequestIDFromContext(ctx); got != "abc-123" {
		t.Fatalf("got %q", got)
	}
	// wrong type stored under key is treated as missing
	wrong := context.WithValue(context.Background(), requestIDKey, 99)
	if RequestIDFromContext(wrong) != "" {
		t.Fatal("non-string value should yield empty")
	}
}

func TestProjectContextRoundTrip(t *testing.T) {
	if _, ok := ProjectFromContext(context.Background()); ok {
		t.Fatal("expected missing")
	}
	want := ProjectContext{ID: "proj-1", TenantID: "ten-1"}
	ctx := WithProjectContext(context.Background(), want)
	got, ok := ProjectFromContext(ctx)
	if !ok || got != want {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestPrincipalContextRoundTrip(t *testing.T) {
	if _, ok := PrincipalFromContext(context.Background()); ok {
		t.Fatal("expected missing")
	}
	p := auth.Principal{APIKeyID: "key-1", TenantID: "t1"}
	ctx := WithPrincipal(context.Background(), p)
	got, ok := PrincipalFromContext(ctx)
	if !ok || got.APIKeyID != "key-1" || got.TenantID != "t1" {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestZapFields(t *testing.T) {
	sf := zap.String("k", "v")
	if sf.Key != "k" || sf.Type != zapcore.StringType || sf.String != "v" {
		t.Fatalf("zap.String=%+v", sf)
	}
	df := zap.Duration("d", 250*time.Millisecond)
	if df.Key != "d" || df.Type != zapcore.DurationType {
		t.Fatalf("zap.Duration=%+v", df)
	}
}

func TestNullWriter(t *testing.T) {
	var w nullWriter
	n, err := w.Write([]byte("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Write = %d, %v", n, err)
	}
	n, err = w.Write(nil)
	if err != nil || n != 0 {
		t.Fatalf("Write(nil) = %d, %v", n, err)
	}
}
