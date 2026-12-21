// 文件说明：conn.go — 基于 github.com/coder/acp-go-sdk 的 JSON-RPC 2.0 over stdio 双向连接封装
//
// 用法
//
//	c := newConn(stdin, stdout, handler, warn)
//	c.start()
//	res, err := sendRequest[acpsdk.InitializeResponse](c, ctx, MethodInitialize, req)
//	c.notify(MethodSessionCancel, acpsdk.CancelNotification{SessionId: sid})
//	c.close()
//
// 调用架构
//
//	[上游] gocloudagent/acp/runner.go
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/acp/conn.go
//	         │ 依赖
//	         ▼
//	[下游] github.com/coder/acp-go-sdk
//	[同包] events.go, guardrails.go, linefilter.go, process.go, profile.go, protocol.go, runner.go
//
// 主要符号
//
//	type Handler func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError)
//	type Conn struct{…}
//	func newConn(stdin io.Writer, stdout io.Reader, h Handler, warn func(string, error)) *Conn
//	func sendRequest[T any](c *Conn, ctx context.Context, method string, params any) (T, error)

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	acpsdk "github.com/coder/acp-go-sdk"
)

// ErrConnClosed 表示连接已关闭。
var ErrConnClosed = errors.New("acp: connection closed")

// ErrQueueOverflow 表示通知队列溢出，连接已被主动关闭。
var ErrQueueOverflow = errors.New("acp: notification queue overflow")

// Handler 处理 Agent → 客户端的反向请求（权限询问 / elicitation 等）与通知。
// ctx 在反向请求自己的 goroutine 内可用，可阻塞等待人工输入或确认。
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError)

// Conn 包装 acpsdk.Connection，统一处理连接关闭、队列溢出检测与上下文错误映射。
type Conn struct {
	stdin   io.Writer
	stdout  io.Reader
	handler Handler
	warn    func(string, error)

	sdk      *acpsdk.Connection
	ctx      context.Context
	cancel   context.CancelCauseFunc
	done     chan struct{}
	once     sync.Once
	closed   atomic.Bool
	overflow atomic.Bool
}

// newConn 构造连接（通知队列容量由 acp-go-sdk 管理）。
func newConn(stdin io.Writer, stdout io.Reader, h Handler, warn func(string, error)) *Conn {
	if warn == nil {
		warn = func(string, error) {}
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Conn{
		stdin:   stdin,
		stdout:  stdout,
		handler: h,
		warn:    warn,
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
	}
}

// start 初始化底层 SDK 连接并监听连接结束。
func (c *Conn) start() {
	h := func(ctx context.Context, method string, params json.RawMessage) (any, *acpsdk.RequestError) {
		if c.handler == nil {
			return nil, acpsdk.NewMethodNotFound(method)
		}
		return c.handler(ctx, method, params)
	}
	sdk := acpsdk.NewConnection(h, c.stdin, c.stdout)
	sdk.SetLogger(slog.New(&sdkLogHandler{warn: c.warn, overflow: &c.overflow}))
	c.sdk = sdk
	go func() {
		<-sdk.Done()
		c.close()
	}()
}

// Done 在连接关闭后关闭。
func (c *Conn) Done() <-chan struct{} { return c.done }

// overflowed 报告连接是否因通知队列溢出关闭。
func (c *Conn) overflowed() bool { return c.overflow.Load() }

// disconnected 报告底层连接是否已断开或主动关闭。
func (c *Conn) disconnected() bool {
	if c.closed.Load() || c.sdk == nil {
		return true
	}
	select {
	case <-c.sdk.Done():
		return true
	default:
		return false
	}
}

// sendRequest 发送类型化 JSON-RPC 请求并等待响应（SDK 保证响应前到达的通知已处理完毕）。
func sendRequest[T any](c *Conn, ctx context.Context, method string, params any) (T, error) {
	var zero T
	if c == nil || c.closed.Load() || c.sdk == nil {
		return zero, ErrConnClosed
	}
	reqCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(c.ctx, func() { cancel(ErrConnClosed) })
	defer stop()

	res, err := acpsdk.SendRequest[T](c.sdk, reqCtx, method, params)
	if err != nil {
		return zero, c.mapError(ctx, reqCtx, err)
	}
	return res, nil
}

// mapError 将 SDK 层的连接断开 / ctx 取消转换为包内约定的哨兵与标准错误。
func (c *Conn) mapError(callerCtx, reqCtx context.Context, err error) error {
	if c.overflow.Load() || errors.Is(context.Cause(reqCtx), ErrConnClosed) {
		return ErrConnClosed
	}
	if c.disconnected() && isPeerDisconnectError(err) {
		return ErrConnClosed
	}
	var re *acpsdk.RequestError
	if errors.As(err, &re) && callerCtx.Err() != nil {
		if errors.Is(callerCtx.Err(), context.DeadlineExceeded) && re.Code == -32603 && strings.Contains(string(re.Data), "deadline exceeded") {
			return callerCtx.Err()
		}
		if errors.Is(callerCtx.Err(), context.Canceled) && re.Code == -32800 {
			return callerCtx.Err()
		}
	}
	return err
}

func isPeerDisconnectError(err error) bool {
	var re *acpsdk.RequestError
	if !errors.As(err, &re) || re.Code != -32603 {
		return false
	}
	return strings.Contains(string(re.Data), "peer disconnected")
}

// notify 发送一条通知（无 id，不等待响应）。
func (c *Conn) notify(method string, params any) error {
	if c.closed.Load() || c.sdk == nil {
		return ErrConnClosed
	}
	if err := c.sdk.SendNotification(c.ctx, method, params); err != nil {
		if c.disconnected() {
			return ErrConnClosed
		}
		return err
	}
	return nil
}

// close 关闭连接并唤醒所有等待方。
func (c *Conn) close() {
	c.once.Do(func() {
		c.closed.Store(true)
		c.cancel(ErrConnClosed)
		close(c.done)
	})
}

// sdkLogHandler 桥接 acpsdk.Connection 的 slog 诊断日志到 warn 回调并识别队列溢出。
type sdkLogHandler struct {
	warn     func(string, error)
	overflow *atomic.Bool
}

func (h *sdkLogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn
}

func (h *sdkLogHandler) Handle(_ context.Context, r slog.Record) error {
	var firstErr error
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "err" {
			if err, ok := a.Value.Any().(error); ok {
				firstErr = err
			}
		}
		return true
	})
	if strings.Contains(r.Message, "queue notification") || (firstErr != nil && strings.Contains(firstErr.Error(), "notification queue overflow")) {
		h.overflow.Store(true)
		h.warn("acp: notification queue overflow, closing connection", firstErr)
		return nil
	}
	if h.warn != nil {
		h.warn("acp: "+r.Message, firstErr)
	}
	return nil
}

func (h *sdkLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *sdkLogHandler) WithGroup(string) slog.Handler      { return h }
