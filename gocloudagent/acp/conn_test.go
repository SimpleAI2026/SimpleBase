// 文件说明：conn_test.go — ACP JSON-RPC 通道行为测试：并发 id、超时/取消、关闭、通知顺序、反向请求与坏行
//
// 用法
//
//	GOWORK=off go test ./acp -run TestConn
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/conn_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 conn.go

package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type testEnvelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// connPipe 是一组连到 Conn 的内存管道：server 侧写 outW、读 inR。
type connPipe struct {
	conn *Conn
	inR  *io.PipeReader
	inW  *io.PipeWriter
	outR *io.PipeReader
	outW *io.PipeWriter

	writeMu sync.Mutex
}

func newConnPipe(t *testing.T, h Handler, warn func(string, error)) *connPipe {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := newConn(inW, outR, h, warn)
	c.start()
	p := &connPipe{conn: c, inR: inR, inW: inW, outR: outR, outW: outW}
	t.Cleanup(func() {
		c.close()
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
	})
	return p
}

// write 向 Agent stdout 写一行 JSON（并发安全）。
func (p *connPipe) write(t *testing.T, v any) bool {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Errorf("marshal: %v", err)
		return false
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.outW.Write(append(b, '\n'))
	return err == nil
}

// writeRaw 写原始行（可为非法 JSON）。
func (p *connPipe) writeRaw(s string) bool {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err := p.outW.Write([]byte(s + "\n"))
	return err == nil
}

// readRequests 持续读取客户端写到 stdin 的请求，交给 fn。
func (p *connPipe) readRequests(t *testing.T, fn func(testEnvelope)) {
	t.Helper()
	go func() {
		sc := bufio.NewScanner(p.inR)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var env testEnvelope
			if err := json.Unmarshal(sc.Bytes(), &env); err != nil {
				continue
			}
			fn(env)
		}
	}()
}

func TestConnConcurrentIDsMatchOutOfOrderResponses(t *testing.T) {
	p := newConnPipe(t, nil, nil)
	const n = 24
	type request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	requests := make(chan request, n)
	p.readRequests(t, func(env testEnvelope) {
		if env.Method == "" {
			return
		}
		requests <- request{ID: env.ID, Method: env.Method, Params: env.Params}
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		collected := make([]request, 0, n)
		for i := 0; i < n; i++ {
			collected = append(collected, <-requests)
		}
		// 故意逆序返回，验证每个调用方只收到自己的 id 对应结果。
		for i := len(collected) - 1; i >= 0; i-- {
			req := collected[i]
			var payload struct {
				I int `json:"i"`
			}
			_ = json.Unmarshal(req.Params, &payload)
			p.write(t, map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{"i": payload.I},
			})
		}
	}()

	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			params := map[string]any{"i": i}
			raw, err := p.conn.call(context.Background(), "echo", params)
			if err != nil {
				errs <- err
				return
			}
			want := `{"i":` + itoa(i) + `}`
			if !strings.Contains(string(raw), want) {
				errs <- errors.New("id mismatch: got " + string(raw) + " want " + want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("call failed: %v", err)
	}
	<-done
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestConnCallTimeoutAndCancel(t *testing.T) {
	p := newConnPipe(t, nil, nil)
	p.readRequests(t, func(testEnvelope) {})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.conn.call(ctx, "slow", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout call = %v, want DeadlineExceeded", err)
	}

	cctx, ccancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		ccancel()
	}()
	if _, err := p.conn.call(cctx, "slow", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call = %v, want Canceled", err)
	}
}

func TestConnCloseUnblocksCallAndRejectsNewCalls(t *testing.T) {
	p := newConnPipe(t, nil, nil)
	p.readRequests(t, func(testEnvelope) {})

	unblocked := make(chan error, 1)
	go func() {
		_, err := p.conn.call(context.Background(), "wait", nil)
		unblocked <- err
	}()
	time.Sleep(30 * time.Millisecond)
	p.conn.close()
	select {
	case err := <-unblocked:
		if !errors.Is(err, ErrConnClosed) {
			t.Fatalf("pending call after close = %v, want ErrConnClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call did not unblock on close")
	}
	if _, err := p.conn.call(context.Background(), "after", nil); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("call after close = %v, want ErrConnClosed", err)
	}
	if err := p.conn.notify("session/cancel", nil); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("notify after close = %v, want ErrConnClosed", err)
	}
	if err := p.conn.flush(context.Background()); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("flush after close = %v, want ErrConnClosed", err)
	}
}

func TestConnNotificationsOrderedBeforeCallReturns(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var mu sync.Mutex
	var got []string
	h := func(_ context.Context, method string, params json.RawMessage) (any, *rpcError) {
		var p struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ID == "a" {
			started <- struct{}{}
			<-release
		}
		mu.Lock()
		got = append(got, p.ID)
		mu.Unlock()
		return nil, nil
	}
	p := newConnPipe(t, h, nil)
	p.readRequests(t, func(env testEnvelope) {
		if env.Method == "go" {
			p.write(t, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"id": "a"}})
			p.write(t, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"id": "b"}})
			p.write(t, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"ok": true}})
		}
	})

	resCh := make(chan error, 1)
	go func() {
		_, err := p.conn.call(context.Background(), "go", nil)
		resCh <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("notification handler did not start")
	}
	select {
	case err := <-resCh:
		t.Fatalf("call returned before pre-response notifications drained: %v", err)
	case <-time.After(80 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-resCh:
		if err != nil {
			t.Fatalf("call: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("call did not return after notifications drained")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("notification order = %v, want [a b]", got)
	}
}

func TestConnReverseRequestResultsAndErrors(t *testing.T) {
	h := func(_ context.Context, method string, params json.RawMessage) (any, *rpcError) {
		if method != MethodSessionRequestPermission {
			return nil, &rpcError{Code: -32601, Message: "unknown"}
		}
		var p struct {
			Fail bool `json:"fail"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Fail {
			return nil, &rpcError{Code: -32000, Message: "denied"}
		}
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "reject-1"}}, nil
	}
	p := newConnPipe(t, h, nil)

	responses := make(chan testEnvelope, 2)
	go func() {
		sc := bufio.NewScanner(p.inR)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() && len(responses) < 2 {
			var env testEnvelope
			if json.Unmarshal(sc.Bytes(), &env) == nil {
				responses <- env
			}
		}
	}()

	p.write(t, map[string]any{"jsonrpc": "2.0", "id": "srv-1", "method": MethodSessionRequestPermission, "params": map[string]any{"fail": false}})
	p.write(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": MethodSessionRequestPermission, "params": map[string]any{"fail": true}})

	byID := map[string]testEnvelope{}
	for i := 0; i < 2; i++ {
		select {
		case env := <-responses:
			byID[string(env.ID)] = env
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for reverse request responses")
		}
	}
	if env := byID[`"srv-1"`]; len(env.Result) == 0 || !strings.Contains(string(env.Result), "reject-1") || env.Error != nil {
		t.Fatalf("result response = %+v", env)
	}
	if env := byID["2"]; env.Error == nil || env.Error.Code != -32000 || env.Error.Message != "denied" {
		t.Fatalf("error response = %+v", env)
	}
}

func TestConnIgnoresInvalidJSONAndKeepsReading(t *testing.T) {
	var warnsMu sync.Mutex
	var warns int
	p := newConnPipe(t, nil, func(string, error) {
		warnsMu.Lock()
		warns++
		warnsMu.Unlock()
	})
	p.readRequests(t, func(testEnvelope) {
		p.writeRaw("this is not json")
		// 注意：TestConnIgnoresInvalidJSONAndKeepsReading 需等收到任意请求才写响应。
	})
	// 改由读取请求的 id 返回合法响应。
	_ = p.inR.Close()
	_ = p.outW.Close()

	p2 := newConnPipe(t, nil, func(string, error) {
		warnsMu.Lock()
		warns++
		warnsMu.Unlock()
	})
	p2.readRequests(t, func(env testEnvelope) {
		if env.Method == "" {
			return
		}
		p2.writeRaw("this is not json")
		p2.write(t, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"ok": true}})
	})
	raw, err := p2.conn.call(context.Background(), "hello", nil)
	if err != nil {
		t.Fatalf("call after invalid line: %v", err)
	}
	if !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("result = %s", raw)
	}
	warnsMu.Lock()
	defer warnsMu.Unlock()
	if warns == 0 {
		t.Fatal("invalid JSON line did not warn")
	}
}

// call 发送一个请求并返回原始 JSON 结果。
func (c *Conn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return sendRequest[json.RawMessage](c, ctx, method, params)
}

// flush 校验连接仍未关闭。acp-go-sdk 的 SendRequest 已在返回前等待通知队列排空。
func (c *Conn) flush(_ context.Context) error {
	if c.disconnected() {
		return ErrConnClosed
	}
	return nil
}
