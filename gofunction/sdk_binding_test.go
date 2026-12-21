// 文件说明：sdk_binding_test.go — gofunction 宿主数据 SDK 的绑定测试
//
// 用法
//
//	go test ./gofunction -run TestHostSDK
//
// 调用架构
//
//	[上游] 仅测试引用：无
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gofunction/sdk_binding_test.go
//	         │ 依赖
//	         ▼
//	[下游] gofunction/host, gofunction/internal/interp
//	[同包] facade_test.go
//
// 主要符号
//
//	type stubHost
//	TestHostSDKQueryAndExec(t *testing.T)
//	TestHostSDKUnavailable(t *testing.T)
//	TestHostSDKCacheIsolation(t *testing.T)

package gofunction

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/linkxzhou/SimpleBase/gofunction/host"
	_ "github.com/linkxzhou/SimpleBase/gofunction/packages"
)

// stubHost 记录调用参数并返回固定结果，用于断言绑定透传。
type stubHost struct {
	mu        sync.Mutex
	project   string
	queries   []string
	execs     []string
	kv        map[string]string
	objects   map[string][]byte
	forbidden bool
}

func newStubHost(project string) *stubHost {
	return &stubHost{project: project, kv: map[string]string{}, objects: map[string][]byte{}}
}

func (s *stubHost) ProjectID() string { return s.project }

func (s *stubHost) Query(_ context.Context, sql string, _ []any) (host.Rows, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forbidden {
		return nil, host.ErrForbidden
	}
	s.queries = append(s.queries, sql)
	return host.Rows{{"id": "row-" + s.project}}, nil
}

func (s *stubHost) Exec(_ context.Context, sql string, _ []any) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forbidden {
		return 0, host.ErrForbidden
	}
	s.execs = append(s.execs, sql)
	return 1, nil
}

func (s *stubHost) KVGet(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.kv[key]
	return v, ok, nil
}

func (s *stubHost) KVSet(_ context.Context, key, value string, _ int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kv[key] = value
	return nil
}

func (s *stubHost) PutObject(_ context.Context, key string, data []byte, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = data
	return nil
}

func (s *stubHost) GetObject(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, host.ErrForbidden
	}
	return data, nil
}

func TestHostSDKQueryAndExec(t *testing.T) {
	h := newStubHost("proj-a")
	src := `package main

import "simplebase/sdk"

type Req struct{ Q string }
type Resp struct {
	Rows []map[string]interface{}
	N    int64
	KV   string
	Obj  string
	Proj string
}

func Handler(req Req) Resp {
	rows, err := sdk.Query(req.Q, nil)
	if err != nil {
		panic(err)
	}
	n, _ := sdk.Exec("UPDATE t SET a = 1", nil)
	_ = sdk.KVSet("k", "v", 0)
	kv, _, _ := sdk.KVGet("k")
	_ = sdk.PutObject("o.json", []byte("payload"), "application/json")
	obj, _ := sdk.GetObject("o.json")
	return Resp{Rows: rows, N: n, KV: kv, Obj: string(obj), Proj: sdk.ProjectID()}
}
`
	out, err := RunJSONWithOptions(context.Background(), "sdk-1", "main", src, "Handler",
		[]byte(`{"Q":"SELECT 1"}`), Options{Host: h})
	if err != nil {
		t.Fatalf("run: %v\nout=%s", err, out)
	}
	got := string(out)
	for _, want := range []string{`"Rows":[{"id":"row-proj-a"}]`, `"N":1`, `"KV":"v"`, `"Obj":"payload"`, `"Proj":"proj-a"`} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %s:\n%s", want, got)
		}
	}
	if len(h.queries) != 1 || h.queries[0] != "SELECT 1" {
		t.Errorf("queries = %v", h.queries)
	}
	if len(h.execs) != 1 {
		t.Errorf("execs = %v", h.execs)
	}
}

func TestHostSDKUnavailable(t *testing.T) {
	src := `package main

import "simplebase/sdk"

func Handler(req map[string]interface{}) interface{} {
	_, err := sdk.Query("SELECT 1", nil)
	return err.Error()
}
`
	out, err := RunJSON(context.Background(), "sdk-2", "main", src, "Handler", []byte(`{}`))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(string(out), "data binding unavailable") {
		t.Fatalf("expected unavailable error, got %s", out)
	}
}

// TestHostSDKCacheIsolation 锁定：同一源码先后以不同绑定执行，互不串项目。
// 这是 programCache.fork 共享 importer 时的关键回归点。
func TestHostSDKCacheIsolation(t *testing.T) {
	src := `package main

import "simplebase/sdk"

func Handler(req map[string]interface{}) interface{} {
	rows, _ := sdk.Query("SELECT id", nil)
	return rows[0]["id"]
}
`
	a := newStubHost("proj-a")
	b := newStubHost("proj-b")
	for i, h := range []*stubHost{a, b, a} {
		out, err := RunJSONWithOptions(context.Background(), "iso", "main", src, "Handler", []byte(`{}`), Options{Host: h})
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		want := `"row-proj-` + h.project[5:] + `"`
		if !strings.Contains(string(out), want) {
			t.Errorf("run %d: got %s, want %s", i, out, want)
		}
	}
}

func TestHostSDKForbidden(t *testing.T) {
	h := newStubHost("proj-a")
	h.forbidden = true
	src := `package main

import "simplebase/sdk"

func Handler(req map[string]interface{}) interface{} {
	_, err := sdk.Query("SELECT 1", nil)
	return err.Error()
}
`
	out, err := RunJSONWithOptions(context.Background(), "sdk-3", "main", src, "Handler", []byte(`{}`), Options{Host: h})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(string(out), "permission denied") {
		t.Fatalf("expected forbidden error, got %s", out)
	}
}
