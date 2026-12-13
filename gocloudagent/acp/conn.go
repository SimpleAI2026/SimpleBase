// 文件说明：conn.go — JSON-RPC 2.0 over stdio 的双向分发（请求/响应按 id 匹配、通知按序、服务端反向请求回调）
//
// 用法
//
//	c := newConn(stdin, stdout, handler, warn, queueSize)
//	c.start()                       // 启动读循环
//	res, err := c.call(ctx, "initialize", params)
//	c.notify("session/cancel", params)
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
//	[下游] 仅标准库
//	[同包] events.go, guardrails.go, linefilter.go, process.go, profile.go, runner.go
//
// 主要符号
//
//	type Handler func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError)
//	type Conn struct{…}
//	func newConn(stdin io.Writer, stdout io.Reader, h Handler, warn func(string, error), queueSize int) *Conn
//	func (c *Conn) start()
//	func (c *Conn) call(ctx context.Context, method string, params any) (json.RawMessage, error)
//	func (c *Conn) notify(method string, params any) error
//	func (c *Conn) close()
//	func (c *Conn) done() <-chan struct{}
//
// 并发约定：写端串行（writeMu），通知处理在独立 goroutine 串行执行，
// 队列满时关闭连接并报 queue_overflow（与 acp-go-sdk 的行为一致：
// 通知永远不阻塞 I/O，否则大工具输出会把 stdout 读死）。

package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ErrConnClosed 表示连接已关闭。
var ErrConnClosed = errors.New("acp: connection closed")

// ErrQueueOverflow 表示通知队列溢出，连接已被主动关闭。
var ErrQueueOverflow = errors.New("acp: notification queue overflow")

// Handler 处理 Agent → 客户端的反向请求（权限询问等），返回结果或 JSON-RPC 错误。
// ctx 在该请求自己的 goroutine 内可用，可阻塞等待人工确认。
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError)

// connQueueSize 是通知队列的默认容量。一次 run 的 tool_call_update 可能非常密集，
// 队列只吸收突发；持续溢出说明消费端卡死，此时切断连接比无限堆积更安全。
const connQueueSize = 1024

type connNotification struct {
	method  string
	params  json.RawMessage
	barrier chan struct{}
}

// Conn 是一条 JSON-RPC 2.0 通道。
type Conn struct {
	stdin   io.Writer
	stdout  io.Reader
	handler Handler
	warn    func(string, error)

	writeMu sync.Mutex
	enc     *json.Encoder

	mu      sync.Mutex
	pending map[string]chan rpcResponse
	nextID  atomic.Int64

	notifyCh  chan connNotification
	done      chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
	// overflow 标记连接因通知队列溢出被动关闭，runner 据此上报 queue_overflow。
	overflow atomic.Bool
}

type rpcResponse struct {
	result json.RawMessage
	err    *rpcError
}

// newConn 构造连接。queueSize <= 0 取默认容量。
func newConn(stdin io.Writer, stdout io.Reader, h Handler, warn func(string, error), queueSize int) *Conn {
	if queueSize <= 0 {
		queueSize = connQueueSize
	}
	if warn == nil {
		warn = func(string, error) {}
	}
	return &Conn{
		stdin:    stdin,
		stdout:   stdout,
		handler:  h,
		warn:     warn,
		enc:      json.NewEncoder(stdin),
		pending:  make(map[string]chan rpcResponse),
		notifyCh: make(chan connNotification, queueSize),
		done:     make(chan struct{}),
	}
}

// start 启动读循环与通知分发循环。
func (c *Conn) start() {
	go c.readLoop()
	go c.dispatchLoop()
}

// Done 在连接关闭后关闭。
func (c *Conn) Done() <-chan struct{} { return c.done }

// overflowed 报告连接是否因通知队列溢出关闭。
func (c *Conn) overflowed() bool { return c.overflow.Load() }

// call 发送一个请求并等待响应。ctx 取消时不再等待，但响应到达后会被丢弃。
func (c *Conn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	key := idKey(nextRPCID(id))
	ch := make(chan rpcResponse, 1)
	c.mu.Lock()
	c.pending[key] = ch
	c.mu.Unlock()

	if err := c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		c.forget(key)
		return nil, err
	}

	select {
	case resp := <-ch:
		if resp.err != nil {
			return nil, resp.err
		}
		return resp.result, nil
	case <-ctx.Done():
		c.forget(key)
		return nil, ctx.Err()
	case <-c.done:
		c.forget(key)
		return nil, ErrConnClosed
	}
}

// flush 等待通知队列中排在它之前的通知全部处理完。
//
// ACP 规定同一会话的更新先于响应到达，但读循环只把通知入队就继续读，
// 因此调用方在收到响应后必须经此屏障确认队列已排空，否则会与 endTurn 竞速。
func (c *Conn) flush(ctx context.Context) error {
	done := make(chan struct{})
	select {
	case c.notifyCh <- connNotification{barrier: done}:
	case <-c.done:
		return ErrConnClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-c.done:
		return ErrConnClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// notify 发送一条通知（无 id，不等待响应）。
func (c *Conn) notify(method string, params any) error {
	return c.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *Conn) send(v any) error {
	if c.closed.Load() {
		return ErrConnClosed
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.enc.Encode(v); err != nil {
		return fmt.Errorf("acp: write %v: %w", v, err)
	}
	return nil
}

func (c *Conn) sendResult(id json.RawMessage, result any) error {
	return c.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (c *Conn) sendError(id json.RawMessage, e *rpcError) error {
	return c.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": e})
}

func (c *Conn) forget(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *Conn) deliver(key string, resp rpcResponse) bool {
	c.mu.Lock()
	ch, ok := c.pending[key]
	if ok {
		delete(c.pending, key)
	}
	c.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- resp:
	default:
	}
	return true
}

// envelope 是读循环用到的报文外壳。
type envelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

func (c *Conn) readLoop() {
	defer c.close()
	sc := bufio.NewScanner(c.stdout)
	sc.Buffer(nil, maxLineBytes)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var env envelope
		if err := json.Unmarshal(line, &env); err != nil {
			c.warn("acp: dropped an unreadable line", err)
			continue
		}
		switch {
		case env.Method != "" && !parseRPCID(env.ID).valid():
			// 通知：只入队，绝不在读循环里处理。
			select {
			case c.notifyCh <- connNotification{method: env.Method, params: env.Params}:
			default:
				c.overflow.Store(true)
				c.warn("acp: notification queue overflow, closing connection", nil)
				return
			}
		case env.Method != "":
			// 反向请求：独立 goroutine，可阻塞等待人工确认。
			go c.handleRequest(env)
		default:
			// 响应：按 id 投递给等待方。
			c.deliver(idKey(env.ID), rpcResponse{result: env.Result, err: env.Error})
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		c.warn("acp: stdout read failed", err)
	}
}

func (c *Conn) dispatchLoop() {
	for {
		select {
		case n := <-c.notifyCh:
			if n.barrier != nil {
				close(n.barrier)
				continue
			}
			_, _ = c.handler(context.Background(), n.method, n.params)
		case <-c.done:
			return
		}
	}
}

func (c *Conn) handleRequest(env envelope) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, rerr := c.handler(ctx, env.Method, env.Params)
	if rerr != nil {
		_ = c.sendError(env.ID, rerr)
		return
	}
	_ = c.sendResult(env.ID, res)
}

// close 关闭连接：唤醒所有等待方，终止两个循环。
func (c *Conn) close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		close(c.done)
	})
}

// idKey 把 id 原文归一成 map 键（数字 1 与字符串 "1" 视为不同，故带类型前缀）。
func idKey(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	s := string(raw)
	if s[0] == '"' {
		return "s" + s
	}
	return "n" + s
}

// 保证相关接口被实现。
var _ = time.Second
