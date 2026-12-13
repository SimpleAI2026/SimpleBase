// 文件说明：session.go — 本地会话记录（~/.gocloudagent/sessions/<id>.jsonl，append-only）
//
// 用法
//
//	s, err := NewSession(env, cfg, cwd)   // 建会话并写首行元信息
//	s, err := OpenSession(path)            // 打开已存在的会话文件
//	path, err := FindSession(env, prefix)  // 按 id 前缀定位会话文件
//	_ = s.AppendMessage("user", "hi")      // 追加一条消息
//
// 调用架构
//
//	[上游] gocloudagent/cli（command.go / repl.go）
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gocloudagent/cli/session.go
//	         │
//	         ▼
//	[下游] 仅标准库
//	[同包] command.go, repl.go, group_runner.go
//
// 主要符号
//
//	const SessionVersion
//	type EntryType string
//	type Entry struct{…}
//	type Session struct{…}
//	func NewSession(env []string, cfg Config, cwd string) (*Session, error)
//	func OpenSession(path string) (*Session, error)
//	func FindSession(env []string, prefix string) (string, error)
//	func ListSessions(env []string) ([]Entry, error)
//
// 格式：一行一条 entry。首行是 session 元信息，其后是 message / tool_call /
// tool_result；ACP 会话 id 单独用 session_id 行记录，便于 /resume 恢复对话。

package cli

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SessionVersion 是 jsonl 格式版本；只加字段不改格式时保持 1。
const SessionVersion = 1

// EntryType 是 jsonl 行的类型。
type EntryType string

const (
	// EntrySession 是首行，记录会话元信息。
	EntrySession EntryType = "session"
	// EntryMessage 是一条会话消息（user / assistant）。
	EntryMessage EntryType = "message"
	// EntryToolCall 是一次工具调用。
	EntryToolCall EntryType = "tool_call"
	// EntryToolResult 是一次工具结果。
	EntryToolResult EntryType = "tool_result"
	// EntrySessionID 记录 ACP 会话 id（/resume 用它恢复对话）。
	EntrySessionID EntryType = "session_id"
)

// Entry 是 jsonl 的一行。
type Entry struct {
	Type EntryType `json:"type"`
	ID   string    `json:"id"`
	// Parent 是上一条的 ID，形成可回溯的线性链。
	Parent string `json:"parent,omitempty"`
	// Version 仅 session 行有值。
	Version int `json:"v,omitempty"`
	// Role 仅 message 行有值（user / assistant）。
	Role string `json:"role,omitempty"`
	// Content 是消息正文或工具结果正文。
	Content string `json:"content,omitempty"`
	// CallID / Name / Arguments 仅 tool_call 行有值。
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	// IsError 仅 tool_result 行有值。
	IsError bool `json:"is_error,omitempty"`
	// ACPSessionID 仅 session_id 行有值。
	ACPSessionID string `json:"acp_session_id,omitempty"`
	// 以下仅 session 行有值。
	Cwd   string `json:"cwd,omitempty"`
	Model string `json:"model,omitempty"`
	// CreatedAt 是写入时刻。
	CreatedAt time.Time `json:"created_at"`
}

// Session 是一个本地会话：一行一条 entry 的 append-only jsonl。
type Session struct {
	ID    string
	Path  string
	Meta  Entry
	Lines []Entry
}

// NewSession 创建会话文件并写入首行。
func NewSession(env []string, cfg Config, cwd string) (*Session, error) {
	dir := filepath.Join(HomeDir(env), "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	id := time.Now().UTC().Format("20060102T150405") + "-" + newID()[:8]
	meta := Entry{
		Type: EntrySession, ID: newID(), Version: SessionVersion,
		Cwd: cwd, Model: cfg.Model, CreatedAt: time.Now().UTC(),
	}
	s := &Session{ID: id, Path: filepath.Join(dir, id+".jsonl"), Meta: meta}
	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(meta); err != nil {
		return nil, err
	}
	s.Lines = append(s.Lines, meta)
	return s, nil
}

// OpenSession 打开已存在的会话文件。
func OpenSession(path string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("corrupt session line in %s: %w", path, err)
		}
		lines = append(lines, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(lines) == 0 || lines[0].Type != EntrySession {
		return nil, fmt.Errorf("not a session file: %s", path)
	}
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if id == "" {
		id = lines[0].ID
	}
	return &Session{ID: id, Path: path, Meta: lines[0], Lines: lines}, nil
}

// FindSession 按 id 前缀在当前用户的 sessions 目录里定位会话文件。
func FindSession(env []string, prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return "", errors.New("session id must not be empty")
	}
	dir := filepath.Join(HomeDir(env), "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var hits []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".jsonl")
		if id == prefix || strings.HasPrefix(id, prefix) {
			hits = append(hits, filepath.Join(dir, e.Name()))
		}
	}
	switch len(hits) {
	case 0:
		return "", fmt.Errorf("session %q not found", prefix)
	case 1:
		return hits[0], nil
	default:
		return "", fmt.Errorf("session prefix %q is ambiguous (%d matches)", prefix, len(hits))
	}
}

// ListSessions 返回按创建时间倒序的会话摘要。
func ListSessions(env []string) ([]Entry, error) {
	dir := filepath.Join(HomeDir(env), "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		if sc.Scan() {
			var meta Entry
			if json.Unmarshal(sc.Bytes(), &meta) == nil && meta.Type == EntrySession {
				meta.ID = strings.TrimSuffix(e.Name(), ".jsonl")
				out = append(out, meta)
			}
		}
		f.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RemoveSession 真删除会话文件（不做墓碑）。
func RemoveSession(path string) error { return os.Remove(path) }

// Append 追加一条 entry 并以追加模式落盘。
func (s *Session) Append(e Entry) error {
	if s == nil || s.Path == "" {
		return errors.New("session is not initialized")
	}
	if e.ID == "" {
		e.ID = newID()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Parent == "" && len(s.Lines) > 0 {
		e.Parent = s.Lines[len(s.Lines)-1].ID
	}
	f, err := os.OpenFile(s.Path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(e); err != nil {
		return err
	}
	s.Lines = append(s.Lines, e)
	return nil
}

// AppendMessage 追加一条消息行。
func (s *Session) AppendMessage(role, content string) error {
	return s.Append(Entry{Type: EntryMessage, Role: role, Content: content})
}

// AppendToolCall 追加一次工具调用。
func (s *Session) AppendToolCall(callID, name, arguments string) error {
	return s.Append(Entry{Type: EntryToolCall, CallID: callID, Name: name, Arguments: arguments})
}

// AppendToolResult 追加一次工具结果。
func (s *Session) AppendToolResult(callID, name, content string, isErr bool) error {
	return s.Append(Entry{Type: EntryToolResult, CallID: callID, Name: name, Content: content, IsError: isErr})
}

// AppendACPSessionID 记录 ACP 会话 id（/resume 用它恢复对话）。
func (s *Session) AppendACPSessionID(id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return s.Append(Entry{Type: EntrySessionID, ACPSessionID: id})
}

// ACPSessionID 返回最近一次记录的 ACP 会话 id。
func (s *Session) ACPSessionID() string {
	for i := len(s.Lines) - 1; i >= 0; i-- {
		if s.Lines[i].Type == EntrySessionID && s.Lines[i].ACPSessionID != "" {
			return s.Lines[i].ACPSessionID
		}
	}
	return ""
}

// Messages 返回会话里的消息行（不含 session / session_id / 工具行）。
func (s *Session) Messages() []Entry {
	if s == nil {
		return nil
	}
	out := make([]Entry, 0, len(s.Lines))
	for _, e := range s.Lines {
		if e.Type == EntryMessage {
			out = append(out, e)
		}
	}
	return out
}

// newID 生成一个随机 ID（十六进制）。本模块不引入 uuid 依赖。
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}
