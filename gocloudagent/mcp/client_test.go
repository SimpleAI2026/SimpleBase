// 文件说明：client_test.go — MCP 客户端 fail-closed（缺 HTTP client / command）、已关闭会话调用与 SessionSet 关闭错误
//
// 用法
//
//	GOWORK=off go test ./mcp -run 'TestConnectHTTP|TestSDKSessionClosed|TestSessionSetClose'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/mcp/client_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 client.go

package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestConnectHTTPFailsClosedWithoutClientOrEndpoint(t *testing.T) {
	if _, err := ConnectHTTP(context.Background(), "srv", HTTPOptions{}); err == nil || !strings.Contains(err.Error(), "endpoint is required") {
		t.Fatalf("missing endpoint = %v", err)
	}
	if _, err := ConnectHTTP(context.Background(), "srv", HTTPOptions{Endpoint: "https://example.invalid/mcp"}); err == nil || !strings.Contains(err.Error(), "http client is required") {
		t.Fatalf("missing HTTPClient = %v, want fail-closed error", err)
	}
}

func TestSDKSessionClosedErrors(t *testing.T) {
	var nilSession *sdkSession
	if err := nilSession.Close(); err != nil {
		t.Fatalf("nil Close = %v", err)
	}
	if _, err := nilSession.ListTools(context.Background()); err == nil || !strings.Contains(err.Error(), "session is closed") {
		t.Fatalf("nil ListTools = %v", err)
	}
	if _, err := nilSession.CallTool(context.Background(), "echo", nil); err == nil || !strings.Contains(err.Error(), "session is closed") {
		t.Fatalf("nil CallTool = %v", err)
	}
	closed := &sdkSession{id: "srv"}
	if err := closed.Close(); err != nil {
		t.Fatalf("unconnected Close = %v", err)
	}
	if _, err := closed.ListTools(context.Background()); err == nil {
		t.Fatal("unconnected ListTools should fail")
	}
	if _, err := closed.CallTool(context.Background(), "echo", []byte(`{}`)); err == nil {
		t.Fatal("unconnected CallTool should fail")
	}
}

type fakeSession struct {
	id       string
	closed   int
	closeErr error
}

func (f *fakeSession) ServerID() string { return f.id }
func (f *fakeSession) ListTools(context.Context) ([]ToolInfo, error) {
	return nil, nil
}
func (f *fakeSession) CallTool(context.Context, string, []byte) (CallResult, error) {
	return CallResult{}, nil
}
func (f *fakeSession) Close() error {
	f.closed++
	return f.closeErr
}

func TestSessionSetCloseClosesAllAndReturnsFirstError(t *testing.T) {
	first := &fakeSession{id: "a", closeErr: errors.New("close a failed")}
	second := &fakeSession{id: "b", closeErr: errors.New("close b failed")}
	third := &fakeSession{id: "c"}
	set := NewSessionSet([]Session{first, second, third})
	if got := set.Sessions(); len(got) != 3 {
		t.Fatalf("Sessions = %d, want 3", len(got))
	}
	err := set.Close()
	if err == nil || err.Error() != "close a failed" {
		t.Fatalf("Close error = %v, want first error", err)
	}
	for _, s := range []*fakeSession{first, second, third} {
		if s.closed != 1 {
			t.Fatalf("session %s Close calls = %d, want 1", s.id, s.closed)
		}
	}
}
