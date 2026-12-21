// 文件说明：linefilter.go — ACP stdout 行过滤：10 MiB 透传、≤32 MiB 截断工具输出、超限合成错误响应
//
// 用法
//
//	f := newLineFilter(reader, warn)
//	bufio.Scanner 直接读 f；超过 maxLineBytes 的行会被丢弃或缩减，
//	并以 `-32603` 错误响应(请求) / 空(通知) 代替，保证连接不被一行撑死。
//
// 调用架构
//
//	[上游] gocloudagent/acp/process.go（stdout 管道）
//	         │
//	         ▼
//	[本文件] gocloudagent/acp/linefilter.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] conn.go, protocol.go
//
// 主要符号
//
//	const passLineBytes / maxLineBytes / envelopeHeadBytes
//	type lineFilter struct{…}
//	func newLineFilter(r io.Reader, warn func(string, error)) *lineFilter
//	func (f *lineFilter) Read(p []byte) (int, error)
//	func shrinkLine(line []byte, limit int) ([]byte, error)
//	func capText(v any, limit int) any

package acp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// passLineBytes 以内的行原样透传（10 MiB）。
	passLineBytes = 10 << 20
	// maxLineBytes 以上的行不再尝试缩减，直接丢弃并合成错误（32 MiB）。
	maxLineBytes = 32 << 20
	// envelopeHeadBytes 是从被丢弃的行里保留的头部长度，用于找出 id 与 method。
	envelopeHeadBytes = 64 << 10
	readBufferBytes   = 64 << 10
)

var (
	errLineTooLong    = errors.New("acp line exceeds the line cap")
	errLineNotShrunk  = errors.New("acp line has no tool output to truncate")
	errLineStillLarge = errors.New("acp line still too large after truncating tool output")
)

// lineFilter 位于 Agent stdout 与读循环之间。
//
// out 保存尚未交付的字节：一行可能远大于调用方给的缓冲（bufio.Scanner 每次 64 KiB），
// 因此必须跨多次 Read 保留剩余部分，否则超长行会被截断成半行 JSON。
type lineFilter struct {
	src     *bufio.Reader
	maxLine int
	warn    func(string, error)
	out     []byte
	err     error
}

// newLineFilter 构造过滤器。
func newLineFilter(r io.Reader, warn func(string, error)) *lineFilter {
	if warn == nil {
		warn = func(string, error) {}
	}
	return &lineFilter{src: bufio.NewReaderSize(r, readBufferBytes), maxLine: maxLineBytes, warn: warn}
}

// Read 逐行产出：透传、截断或替换。
func (f *lineFilter) Read(p []byte) (int, error) {
	for len(f.out) == 0 {
		if f.err != nil {
			return 0, f.err
		}
		line, head, err := f.readLine()
		if len(line) > 0 || head != nil {
			f.out = f.filter(line, head)
		}
		if err != nil {
			f.err = err
		}
		if len(f.out) == 0 && f.err != nil {
			return 0, f.err
		}
	}
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

// readLine 返回下一行（含换行）。超过 maxLine 时只保留行首。
func (f *lineFilter) readLine() (line, head []byte, err error) {
	for {
		chunk, readErr := f.src.ReadSlice('\n')
		if head == nil {
			line = append(line, chunk...)
			if len(line) > f.maxLine {
				head, line = line[:min(len(line), envelopeHeadBytes)], nil
			}
		}
		if !errors.Is(readErr, bufio.ErrBufferFull) {
			if len(line) > 0 && line[len(line)-1] != '\n' {
				line = append(line, '\n')
			}
			return line, head, readErr
		}
	}
}

// filter 透传、缩减或替换一行。
func (f *lineFilter) filter(line, head []byte) []byte {
	if head == nil && len(line) < passLineBytes {
		if bytes.Contains(line, []byte(`"subagent_update"`)) {
			return rewriteSubagentLine(line)
		}
		return line
	}
	if head == nil {
		out, err := shrinkLine(line, passLineBytes)
		if err == nil {
			f.warn("acp: tool output truncated to fit the line cap", nil)
			return out
		}
		line = append([]byte(nil), line...)
		head = line[:min(len(line), envelopeHeadBytes)]
		f.warn("acp: line dropped", fmt.Errorf("%d bytes: %w", len(line), err))
	} else {
		f.warn("acp: line dropped", fmt.Errorf("%w: longer than %d bytes", errLineTooLong, f.maxLine))
	}
	return droppedLine(head)
}

// rewriteSubagentLine 把携带 subagent_update 的 session/update 改写为模块私有方法，
// 避免 SDK 解码未知 sessionUpdate 变体失败，同时保证顺序与通知队列一致。
func rewriteSubagentLine(line []byte) []byte {
	var msg struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	var p struct {
		Update struct {
			SessionUpdate string `json:"sessionUpdate"`
		} `json:"update"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Method != MethodSessionUpdate ||
		json.Unmarshal(msg.Params, &p) != nil || p.Update.SessionUpdate != UpdateSubagent {
		return line
	}
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": MethodSubagent, "params": msg.Params})
	if err != nil {
		return line
	}
	return append(b, '\n')
}

// droppedLine 为被丢弃的行生成替身：响应 → 错误响应；请求 → 内部错误请求；
// 通知 → 空（直接丢弃）。
func droppedLine(head []byte) []byte {
	id, method := envelopeOf(head)
	if len(id) == 0 || string(id) == "null" {
		return nil
	}
	var msg any = map[string]any{"jsonrpc": "2.0", "id": id, "method": "_filter/oversized"}
	if method == "" {
		msg = map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": rpcInternalError, "message": "response exceeded the line cap"}}
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return nil
	}
	return append(b, '\n')
}

// envelopeOf 读取一行的顶层 id 与 method，遇到不可读的值即停止（可能被截断）。
func envelopeOf(b []byte) (id json.RawMessage, method string) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, ""
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return id, method
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return id, method
		}
		switch tok {
		case "id":
			id = v
		case "method":
			_ = json.Unmarshal(v, &method)
		}
	}
	return id, method
}

// shrinkLine 把 tool_call / tool_call_update 的 content / rawOutput 文本逐步截断，
// 直到整行短于 limit。
func shrinkLine(line []byte, limit int) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var msg map[string]any
	if err := dec.Decode(&msg); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	params, _ := msg["params"].(map[string]any)
	update, _ := params["update"].(map[string]any)
	if kind, _ := update["sessionUpdate"].(string); kind != UpdateToolCall && kind != UpdateToolCallUpdate {
		return nil, errLineNotShrunk
	}
	content, rawOutput := update["content"], update["rawOutput"]
	for limitText := limit / 2; limitText >= 1<<10; limitText /= 2 {
		if content != nil {
			update["content"] = capText(content, limitText)
		}
		if rawOutput != nil {
			update["rawOutput"] = capText(rawOutput, limitText)
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(msg); err != nil {
			return nil, fmt.Errorf("encode: %w", err)
		}
		if buf.Len() < limit {
			return buf.Bytes(), nil
		}
	}
	return nil, errLineStillLarge
}

// capText 把 v 中每个超过 limit 的字符串截断并标记。
func capText(v any, limit int) any {
	switch t := v.(type) {
	case string:
		if len(t) > limit {
			return strings.ToValidUTF8(t[:limit], "") + fmt.Sprintf("\n[truncated %d bytes]", len(t)-limit)
		}
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = capText(e, limit)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = capText(e, limit)
		}
		return out
	}
	return v
}
