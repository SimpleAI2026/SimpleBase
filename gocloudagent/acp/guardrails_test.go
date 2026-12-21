// 文件说明：guardrails_test.go — 护栏默认阈值、边界、指纹归一化与告警/暂停事件语义
//
// 用法
//
//	GOWORK=off go test ./acp -run 'TestGuardLimits|TestGuardObserve|TestFingerprint'
//
// 调用架构
//
//	[上游] go test（本包）
//	         ▼
//	[本文件] gocloudagent/acp/guardrails_test.go
//	         │ 依赖
//	         ▼
//	[下游] 同包 guardrails.go

package acp

import "testing"

func TestGuardLimitsNormalizeDefaultsAndBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   GuardLimits
		want GuardLimits
	}{
		{"zero uses 4/8", GuardLimits{}, GuardLimits{Warn: 4, Pause: 8}},
		{"negative uses defaults", GuardLimits{Warn: -1, Pause: -1}, GuardLimits{Warn: 4, Pause: 8}},
		{"warn kept pause default", GuardLimits{Warn: 2}, GuardLimits{Warn: 2, Pause: 8}},
		{"pause below warn is raised", GuardLimits{Warn: 3, Pause: 2}, GuardLimits{Warn: 3, Pause: 3}},
		{"warn default raises pause below it", GuardLimits{Pause: 3}, GuardLimits{Warn: 4, Pause: 4}},
		{"warn above default pause", GuardLimits{Warn: 10}, GuardLimits{Warn: 10, Pause: 10}},
		{"explicit values kept", GuardLimits{Warn: 2, Pause: 5}, GuardLimits{Warn: 2, Pause: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.normalize(); got != tc.want {
				t.Fatalf("normalize(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestGuardObserveDefaultThresholds(t *testing.T) {
	g := newGuard(GuardLimits{})
	if _, stop := g.observe("read", `{"path":"a"}`); stop {
		t.Fatal("first call must not stop")
	}
	for i := 2; i <= 3; i++ {
		if ev, stop := g.observe("read", `{"path":"a"}`); ev.Kind != "" || stop {
			t.Fatalf("call %d: event=%+v stop=%v, want none", i, ev, stop)
		}
	}
	ev, stop := g.observe("read", `{"path":"a"}`)
	if ev.Kind != "warn" || ev.Count != 4 || ev.Tool != "read" || stop {
		t.Fatalf("4th call = %+v stop=%v, want warn at 4", ev, stop)
	}
	for i := 5; i <= 7; i++ {
		if ev, stop := g.observe("read", `{"path":"a"}`); ev.Kind != "" || stop {
			t.Fatalf("call %d: event=%+v stop=%v, want none (warn already fired)", i, ev, stop)
		}
	}
	ev, stop = g.observe("read", `{"path":"a"}`)
	if ev.Kind != "pause" || ev.Count != 8 || !stop {
		t.Fatalf("8th call = %+v stop=%v, want pause at 8", ev, stop)
	}
}

func TestGuardObserveBoundaryPauseEqualsWarn(t *testing.T) {
	g := newGuard(GuardLimits{Warn: 3, Pause: 3})
	g.observe("read", `{}`)
	g.observe("read", `{}`)
	ev, stop := g.observe("read", `{}`)
	if ev.Kind != "pause" || ev.Count != 3 || !stop {
		t.Fatalf("pause threshold equal warn = %+v stop=%v, want pause at 3", ev, stop)
	}
}

func TestGuardObserveResetsOnDifferentToolOrArguments(t *testing.T) {
	g := newGuard(GuardLimits{Warn: 2, Pause: 4})
	g.observe("read", `{"path":"a"}`)
	if ev, stop := g.observe("read", `{"path":"a"}`); ev.Kind != "warn" || ev.Count != 2 || stop {
		t.Fatalf("repeat = %+v stop=%v", ev, stop)
	}
	// 同一工具不同入参立即清零。
	if ev, stop := g.observe("read", `{ "path" : "b" }`); ev.Kind != "" || stop {
		t.Fatalf("different args = %+v stop=%v, want reset", ev, stop)
	}
	if ev, stop := g.observe("read", `{"path":"b"}`); ev.Kind != "warn" || ev.Count != 2 || stop {
		t.Fatalf("new-args repeat = %+v stop=%v, want warn at 2", ev, stop)
	}
	// 不同工具同样清零。
	if ev, stop := g.observe("write", `{"path":"b"}`); ev.Kind != "" || stop {
		t.Fatalf("different tool = %+v stop=%v, want reset", ev, stop)
	}
	// 键顺序不同但语义相同视为同一调用。
	if ev, stop := g.observe("read", `{"path":"a","offset":1}`); ev.Kind != "" || stop {
		t.Fatalf("first with offset = %+v stop=%v", ev, stop)
	}
	if ev, stop := g.observe("read", `{"offset":1,"path":"a"}`); ev.Kind != "warn" || ev.Count != 2 || stop {
		t.Fatalf("key-order equivalent args = %+v stop=%v, want warn", ev, stop)
	}
}

func TestGuardResetClearsState(t *testing.T) {
	g := newGuard(GuardLimits{Warn: 2, Pause: 3})
	g.observe("read", `{}`)
	g.observe("read", `{}`) // warn
	g.reset()
	if ev, stop := g.observe("read", `{}`); ev.Kind != "" || stop {
		t.Fatalf("after reset = %+v stop=%v, want fresh count", ev, stop)
	}
	if ev, stop := g.observe("read", `{}`); ev.Kind != "warn" || ev.Count != 2 || stop {
		t.Fatalf("after reset second call = %+v stop=%v", ev, stop)
	}
}

func TestFingerprintNormalizesJSON(t *testing.T) {
	if fingerprint("read", `{"a":1,"b":2}`) != fingerprint("read", `{ "b" : 2, "a" : 1 }`) {
		t.Fatal("key order/whitespace should not change fingerprint")
	}
	if fingerprint("read", `{"a":1}`) == fingerprint("write", `{"a":1}`) {
		t.Fatal("tool name must be part of the fingerprint")
	}
	if got := canonicalJSON("not-json"); got != "not-json" {
		t.Fatalf("canonicalJSON(invalid) = %q", got)
	}
}

// reset 在新一轮开始时清零（run 内多轮 prompt 时使用）。
func (g *guard) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last, g.count, g.warned = "", 0, false
}
