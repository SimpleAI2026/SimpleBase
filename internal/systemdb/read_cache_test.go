// 文件说明：read_cache_test.go — 项目设置与函数触发器读缓存：写后立即可读、缺失值不被陈旧缓存遮蔽
//
// 用法
//
//	go test ./internal/systemdb -run 'TestProjectSettingCache|TestFunctionTriggerCache'
//
// 主要符号
//
//	TestProjectSettingCacheReadAfterWrite
//	TestFunctionTriggerCacheInvalidatedByWrites
//	TestCachedReadsSurviveCallerCancellation

package systemdb

import (
	"context"
	"testing"
)

func TestProjectSettingCacheReadAfterWrite(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	// 缺失值也会被缓存；随后的 Put 必须让下一次读立刻看到新值。
	if got, err := store.GetProjectSetting(ctx, "p1", "k"); err != nil || got.ValueJSON != "" {
		t.Fatalf("missing setting = %#v err=%v", got, err)
	}
	if err := store.PutProjectSetting(ctx, "p1", "k", `{"v":1}`); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetProjectSetting(ctx, "p1", "k"); got.ValueJSON != `{"v":1}` {
		t.Fatalf("read after first put = %q", got.ValueJSON)
	}
	if err := store.PutProjectSetting(ctx, "p1", "k", `{"v":2}`); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetProjectSetting(ctx, "p1", "k"); got.ValueJSON != `{"v":2}` {
		t.Fatalf("read after update = %q", got.ValueJSON)
	}
	// 不同项目同 key 互不串。
	if got, _ := store.GetProjectSetting(ctx, "p2", "k"); got.ValueJSON != "" {
		t.Fatalf("other project leaked value %q", got.ValueJSON)
	}
}

func TestFunctionTriggerCacheInvalidatedByWrites(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if items, err := store.ListFunctionTriggers(ctx, "p1"); err != nil || len(items) != 0 {
		t.Fatalf("initial list = %#v err=%v", items, err)
	}
	created, err := store.CreateFunctionTrigger(ctx, FunctionTrigger{ProjectID: "p1", Kind: "record_change", Target: "tasks", Events: []string{"create"}, FuncFile: "h", FuncExport: "Handle", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := store.ListFunctionTriggers(ctx, "p1")
	if len(items) != 1 {
		t.Fatalf("list after create = %d", len(items))
	}
	items[0].Target = "mutated-by-caller" // 调用方改返回切片不得污染缓存
	items[0].Events[0] = "mutated-event"
	if again, _ := store.ListFunctionTriggers(ctx, "p1"); again[0].Target != "tasks" || again[0].Events[0] != "create" {
		t.Fatalf("cache aliased caller slice: %q %q", again[0].Target, again[0].Events[0])
	}
	created.Enabled = false
	if _, err := store.UpdateFunctionTrigger(ctx, created); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.ListFunctionTriggers(ctx, "p1"); len(got) != 1 || got[0].Enabled {
		t.Fatalf("list after update = %#v", got)
	}
	if err := store.ArchiveFunctionTrigger(ctx, "p1", created.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.ListFunctionTriggers(ctx, "p1"); len(got) != 0 {
		t.Fatalf("list after archive = %#v", got)
	}
}

// 单飞共享同一次查询：发起查询的调用方 ctx 已取消，也不得让读取失败（否则并发等待者会被连带报错）。
func TestCachedReadsSurviveCallerCancellation(t *testing.T) {
	store := newTestStore(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.GetProjectSetting(cancelled, "p1", "k"); err != nil {
		t.Fatalf("GetProjectSetting with cancelled ctx: %v", err)
	}
	if _, err := store.ListFunctionTriggers(cancelled, "p1"); err != nil {
		t.Fatalf("ListFunctionTriggers with cancelled ctx: %v", err)
	}
}
