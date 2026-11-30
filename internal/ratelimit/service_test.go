// 文件说明：service_test.go — internal/ratelimit 的双窗口限频服务单元测试
//
// 用法
//
//	go test ./internal/ratelimit -run 'TestService'

package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeLoader struct {
	mu    sync.Mutex
	rules []Rule
	err   error
}

func (f *fakeLoader) ListRateLimitRules(context.Context) ([]Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rules, f.err
}

type blockingLoader struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *blockingLoader) ListRateLimitRules(context.Context) ([]Rule, error) {
	f.once.Do(func() { close(f.started) })
	<-f.release
	return nil, nil
}

// setRules 在后台 Run 可能并发读取时安全地替换规则。
func (f *fakeLoader) setRules(rules []Rule, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules, f.err = rules, err
}

func newTestService(cfg Config, loader RuleLoader) (*Service, *time.Time) {
	current := time.Unix(0, 0)
	clock := &current
	svc := NewService(cfg, 0, loader)
	// 测试用可控时钟替换 Service 自建 Store 的时钟。
	svc.store = NewStore(0, func() time.Time { return *clock })
	return svc, clock
}

var testAPI = APIKey{ProjectID: "p1", Method: "POST", Path: "/v1/projects/{projectID}/kv"}

func TestServiceDisabled(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: false, DefaultPerSecond: 60, DefaultPerMinute: 300}, nil)
	if svc.Enabled() {
		t.Fatal("want disabled")
	}
}

func TestServiceDefaultsFallback(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: true}, nil)
	if got := svc.Defaults(); got != (Limit{PerSecond: 60, PerMinute: 300}) {
		t.Fatalf("defaults = %+v, want 60/300", got)
	}
	svc, _ = newTestService(Config{Enabled: true, DefaultPerSecond: 100, DefaultPerMinute: 0}, nil)
	if got := svc.Defaults(); got != (Limit{PerSecond: 100, PerMinute: 500}) {
		t.Fatalf("defaults = %+v, want 100/500", got)
	}
}

func TestServicePerSecondLimit(t *testing.T) {
	svc, clock := newTestService(Config{Enabled: true, DefaultPerSecond: 3, DefaultPerMinute: 300}, nil)
	for i := 0; i < 3; i++ {
		if retry := svc.Allow(testAPI, "tok"); retry != 0 {
			t.Fatalf("call %d: want allowed, got %v", i, retry)
		}
	}
	if retry := svc.Allow(testAPI, "tok"); retry == 0 {
		t.Fatal("4th call: want limited by per-second window")
	}
	*clock = clock.Add(time.Second)
	if retry := svc.Allow(testAPI, "tok"); retry != 0 {
		t.Fatalf("after 1s: want allowed, got %v", retry)
	}
}

func TestServicePerMinuteLimit(t *testing.T) {
	// 每秒 10、每分钟 12：秒窗口始终够，分钟窗口在第 13 次拒绝。
	svc, clock := newTestService(Config{Enabled: true, DefaultPerSecond: 10, DefaultPerMinute: 12}, nil)
	for i := 0; i < 4; i++ {
		if retry := svc.Allow(testAPI, "tok"); retry != 0 {
			t.Fatalf("round %d: want allowed, got %v", i, retry)
		}
		*clock = clock.Add(time.Second)
	}
	// 累计 4 次后每秒回 10 个令牌但分钟桶只回 0.2 个：再调 8 次耗尽分钟桶。
	for i := 0; i < 8; i++ {
		if retry := svc.Allow(testAPI, "tok"); retry != 0 {
			t.Fatalf("fill call %d: want allowed, got %v", i, retry)
		}
	}
	if retry := svc.Allow(testAPI, "tok"); retry == 0 {
		t.Fatal("13th call: want limited by per-minute window")
	}
}

func TestServiceTokensIndependent(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 1, DefaultPerMinute: 60}, nil)
	if retry := svc.Allow(testAPI, "a"); retry != 0 {
		t.Fatal("token a: want allowed")
	}
	if retry := svc.Allow(testAPI, "b"); retry != 0 {
		t.Fatalf("token b must be independent, got %v", retry)
	}
	if retry := svc.Allow(testAPI, "a"); retry == 0 {
		t.Fatal("token a: want limited")
	}
}

func TestServiceAPIsIndependent(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 1, DefaultPerMinute: 60}, nil)
	other := APIKey{ProjectID: "p1", Method: "GET", Path: "/v1/projects/{projectID}/kv"}
	if retry := svc.Allow(testAPI, "tok"); retry != 0 {
		t.Fatal("api 1: want allowed")
	}
	if retry := svc.Allow(other, "tok"); retry != 0 {
		t.Fatalf("api 2 must be independent, got %v", retry)
	}
}

func TestServiceEffectiveAndOverride(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, nil)
	if limit, source := svc.Effective(testAPI); limit != (Limit{60, 300}) || source != SourceDefault {
		t.Fatalf("effective = %+v / %s, want default", limit, source)
	}
	svc.Put(Rule{APIKey: testAPI, Limit: Limit{PerSecond: 2, PerMinute: 5}})
	if limit, source := svc.Effective(testAPI); limit != (Limit{2, 5}) || source != SourceProject {
		t.Fatalf("effective = %+v / %s, want project override", limit, source)
	}
	svc.Delete(testAPI)
	if _, source := svc.Effective(testAPI); source != SourceDefault {
		t.Fatalf("after delete source = %s, want default", source)
	}
}

func TestServiceAllowUsesOverride(t *testing.T) {
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, nil)
	svc.Put(Rule{APIKey: testAPI, Limit: Limit{PerSecond: 1, PerMinute: 60}})
	if retry := svc.Allow(testAPI, "tok"); retry != 0 {
		t.Fatal("call 1: want allowed")
	}
	if retry := svc.Allow(testAPI, "tok"); retry == 0 {
		t.Fatal("call 2: want limited by project override")
	}
}

func TestServiceReloadReplacesCache(t *testing.T) {
	loader := &fakeLoader{rules: []Rule{{APIKey: testAPI, Limit: Limit{PerSecond: 7, PerMinute: 70}}}}
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, loader)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if limit, source := svc.Effective(testAPI); limit != (Limit{7, 70}) || source != SourceProject {
		t.Fatalf("after reload = %+v / %s", limit, source)
	}
	// 规则被清空后，重载应恢复默认值。
	loader.setRules(nil, nil)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("reload 2: %v", err)
	}
	if _, source := svc.Effective(testAPI); source != SourceDefault {
		t.Fatalf("after empty reload source = %s, want default", source)
	}
}

func TestServiceReloadFailureKeepsCache(t *testing.T) {
	loader := &fakeLoader{rules: []Rule{{APIKey: testAPI, Limit: Limit{PerSecond: 7, PerMinute: 70}}}}
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, loader)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("reload: %v", err)
	}
	loader.setRules(nil, errors.New("boom"))
	if err := svc.Reload(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if limit, _ := svc.Effective(testAPI); limit != (Limit{7, 70}) {
		t.Fatalf("cache must survive reload failure, got %+v", limit)
	}
}

func TestServiceReloadSkipsInvalidRules(t *testing.T) {
	loader := &fakeLoader{rules: []Rule{
		{APIKey: APIKey{ProjectID: "p", Method: "GET", Path: "/x"}, Limit: Limit{PerSecond: 0, PerMinute: 10}},
		{APIKey: APIKey{ProjectID: "p", Method: "GET", Path: "/y"}, Limit: Limit{PerSecond: 10, PerMinute: 0}},
		{APIKey: APIKey{ProjectID: "p", Method: "GET", Path: "/z"}, Limit: Limit{PerSecond: 1, PerMinute: 10}},
	}}
	svc, _ := newTestService(Config{Enabled: true}, loader)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, source := svc.Effective(APIKey{ProjectID: "p", Method: "GET", Path: "/x"}); source != SourceDefault {
		t.Fatal("invalid rule /x must be skipped")
	}
	if _, source := svc.Effective(APIKey{ProjectID: "p", Method: "GET", Path: "/y"}); source != SourceDefault {
		t.Fatal("invalid rule /y must be skipped")
	}
	if _, source := svc.Effective(APIKey{ProjectID: "p", Method: "GET", Path: "/z"}); source != SourceProject {
		t.Fatal("valid rule /z must be loaded")
	}
}

func TestServiceReloadDoesNotOverwriteConcurrentPut(t *testing.T) {
	loader := &blockingLoader{started: make(chan struct{}), release: make(chan struct{})}
	svc, _ := newTestService(Config{Enabled: true, DefaultPerSecond: 60, DefaultPerMinute: 300}, loader)
	reloadDone := make(chan error, 1)
	go func() { reloadDone <- svc.Reload(context.Background()) }()
	<-loader.started

	putDone := make(chan struct{})
	go func() {
		svc.Put(Rule{APIKey: testAPI, Limit: Limit{PerSecond: 7, PerMinute: 70}})
		close(putDone)
	}()
	close(loader.release)

	select {
	case err := <-reloadDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reload did not finish")
	}
	select {
	case <-putDone:
	case <-time.After(2 * time.Second):
		t.Fatal("put did not finish")
	}
	if limit, source := svc.Effective(testAPI); limit != (Limit{PerSecond: 7, PerMinute: 70}) || source != SourceProject {
		t.Fatalf("concurrent put was overwritten by reload: %+v / %s", limit, source)
	}
}

func TestServiceRunReloads(t *testing.T) {
	loader := &fakeLoader{}
	svc, _ := newTestService(Config{Enabled: true}, loader)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx, time.Millisecond, nil)
	loader.setRules([]Rule{{APIKey: testAPI, Limit: Limit{PerSecond: 9, PerMinute: 90}}}, nil)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, source := svc.Effective(testAPI); source == SourceProject {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("Run did not pick up new rules")
}
