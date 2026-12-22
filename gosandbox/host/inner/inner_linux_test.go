//go:build linux

// 文件说明：inner_linux_test.go — gosandbox/host/inner 的单元测试（TestApplyABIGate、TestApplyOrder 等）
//
// 用法
//
//	go test ./gosandbox/host/inner -run 'TestApplyABIGate|TestApplyOrder|TestApplyStopsOnFailure|TestApplyRejectsUnknownMode'
//
// 调用架构
//
//	[上游] gosandbox/cmd
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/host/inner/inner_linux_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库 / 第三方
//	[同包] inner_linux.go
//
// 主要符号
//
//	stub(t *testing.T) (restricted *int, loaded *int)
//	TestApplyABIGate(t *testing.T)
//	TestApplyOrder(t *testing.T)
//	TestApplyStopsOnFailure(t *testing.T)
//	TestApplyRejectsUnknownMode(t *testing.T)
//	TestLandlockRulesByMode(t *testing.T)
//	ruleStrings(rules []landlock.Rule) []string
//	TestParseArgs(t *testing.T)
//	TestSetCttyHandlesSessionLeader(t *testing.T)
//	... 另有 6 个顶层符号

package inner

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	seccomp "github.com/elastic/go-seccomp-bpf"
	"github.com/landlock-lsm/go-landlock/landlock"
	"golang.org/x/sys/unix"

	"github.com/linkxzhou/SimpleBase/gosandbox/host/spec"
)

func stub(t *testing.T) (restricted *int, loaded *int) {
	t.Helper()
	oldABI, oldRestrict, oldLoad := abiFn, restrictPathsFn, loadSeccompFn
	t.Cleanup(func() { abiFn, restrictPathsFn, loadSeccompFn = oldABI, oldRestrict, oldLoad })
	restricted, loaded = new(int), new(int)
	restrictPathsFn = func(landlock.Config, ...landlock.Rule) error { *restricted++; return nil }
	loadSeccompFn = func(seccomp.Filter) error { *loaded++; return nil }
	return
}

// TestLandlockGate：ABI < 3 在装任何规则之前就失败；ABI >= 3 才进入 V3。
func TestApplyABIGate(t *testing.T) {
	for abi, wantErr := range map[int]bool{0: true, 1: true, 2: true, 3: false, 6: false, 10: false} {
		restricted, loaded := stub(t)
		abiFn = func() int { return abi }
		err := Apply(spec.Spec{Mode: "workspace-write", Workspace: "/w"})
		if (err != nil) != wantErr {
			t.Fatalf("abi %d: err = %v, wantErr %v", abi, err, wantErr)
		}
		if wantErr && (*restricted != 0 || *loaded != 0) {
			t.Fatalf("abi %d: nothing may be installed on failure", abi)
		}
	}
}

// Landlock 先于 seccomp：顺序反了 seccomp 会拒绝 Landlock 需要的 syscall。
func TestApplyOrder(t *testing.T) {
	var order []string
	stub(t)
	abiFn = func() int { return 6 }
	restrictPathsFn = func(landlock.Config, ...landlock.Rule) error { order = append(order, "landlock"); return nil }
	loadSeccompFn = func(seccomp.Filter) error { order = append(order, "seccomp"); return nil }
	if err := Apply(spec.Spec{Mode: "read-only"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "landlock,seccomp" {
		t.Fatalf("order = %v", order)
	}
}

// 任一步失败都不继续，也不降级。
func TestApplyStopsOnFailure(t *testing.T) {
	stub(t)
	abiFn = func() int { return 6 }
	restrictPathsFn = func(landlock.Config, ...landlock.Rule) error { return errors.New("boom") }
	called := false
	loadSeccompFn = func(seccomp.Filter) error { called = true; return nil }
	if err := Apply(spec.Spec{Mode: "workspace-write"}); err == nil || !strings.Contains(err.Error(), "landlock") {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("seccomp must not load after landlock failed")
	}
}

func TestApplyRejectsUnknownMode(t *testing.T) {
	stub(t)
	abiFn = func() int { return 6 }
	for _, m := range []string{"", "danger-full-access", "bogus"} {
		if err := Apply(spec.Spec{Mode: m}); err == nil {
			t.Fatalf("mode %q must be rejected", m)
		}
	}
}

// read-only 不给工作区写权限；workspace-write 给。
func TestLandlockRulesByMode(t *testing.T) {
	ro := LandlockRules(spec.Spec{Mode: "read-only", Workspace: "/w", ScratchDirs: []string{"/tmp"}})
	rw := LandlockRules(spec.Spec{Mode: "workspace-write", Workspace: "/w", ScratchDirs: []string{"/tmp"}})
	if len(rw) <= len(ro) && strings.Join(ruleStrings(ro), "|") == strings.Join(ruleStrings(rw), "|") {
		t.Fatalf("workspace-write must differ from read-only:\nro=%v\nrw=%v", ruleStrings(ro), ruleStrings(rw))
	}
	for _, r := range ruleStrings(ro) {
		if strings.Contains(r, "/w") && strings.Contains(strings.ToLower(r), "write") {
			t.Fatalf("read-only must not grant workspace write: %s", r)
		}
	}
}

func ruleStrings(rules []landlock.Rule) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = fmt.Sprint(r)
	}
	return out
}

func TestParseArgs(t *testing.T) {
	p, ctty, argv, err := parseArgs([]string{"--policy", "/p.json", "--", "/bin/sh", "-c", "echo"})
	if err != nil || p != "/p.json" || ctty || strings.Join(argv, " ") != "/bin/sh -c echo" {
		t.Fatalf("%q %v %v %v", p, ctty, argv, err)
	}
	for _, bad := range [][]string{nil, {"--policy"}, {"--policy", "p"}, {"--", "x"}, {"--bogus"}, {"--policy", "p", "--"}} {
		if _, _, _, err := parseArgs(bad); err == nil {
			t.Fatalf("%v must be rejected", bad)
		}
	}
}

func TestParseArgsCtty(t *testing.T) {
	_, ctty, argv, err := parseArgs([]string{"--policy", "/p.json", "--ctty", "--", "/bin/sh"})
	if err != nil || !ctty || len(argv) != 1 {
		t.Fatalf("%v %v %v", ctty, argv, err)
	}
}

func TestSetCttyHandlesSessionLeader(t *testing.T) {
	oldIoctl, oldSetsid := ioctlSetIntFn, setsidFn
	t.Cleanup(func() { ioctlSetIntFn, setsidFn = oldIoctl, oldSetsid })

	t.Run("already session leader", func(t *testing.T) {
		calls, sessions := 0, 0
		ioctlSetIntFn = func(fd int, req uint, arg int) error { calls++; return nil }
		setsidFn = func() (int, error) { sessions++; return 123, nil }
		if err := setCtty(); err != nil || calls != 1 || sessions != 0 {
			t.Fatalf("err=%v ioctlCalls=%d setsidCalls=%d", err, calls, sessions)
		}
	})

	t.Run("not session leader retries after setsid", func(t *testing.T) {
		calls, sessions := 0, 0
		ioctlSetIntFn = func(fd int, req uint, arg int) error {
			calls++
			if calls == 1 {
				return unix.EPERM
			}
			return nil
		}
		setsidFn = func() (int, error) { sessions++; return 123, nil }
		if err := setCtty(); err != nil || calls != 2 || sessions != 1 {
			t.Fatalf("err=%v ioctlCalls=%d setsidCalls=%d", err, calls, sessions)
		}
	})

	t.Run("setsid failure is returned", func(t *testing.T) {
		want := errors.New("setsid denied")
		ioctlSetIntFn = func(fd int, req uint, arg int) error { return unix.EPERM }
		setsidFn = func() (int, error) { return 0, want }
		if err := setCtty(); !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
	})

	t.Run("non EPERM is not retried", func(t *testing.T) {
		calls, sessions := 0, 0
		ioctlSetIntFn = func(fd int, req uint, arg int) error { calls++; return unix.ENOTTY }
		setsidFn = func() (int, error) { sessions++; return 0, nil }
		if err := setCtty(); !errors.Is(err, unix.ENOTTY) || calls != 1 || sessions != 0 {
			t.Fatalf("err=%v ioctlCalls=%d setsidCalls=%d", err, calls, sessions)
		}
	})
}

// 装载失败：固定前缀 + 退出码 71，供父进程区分。
func TestMainSetupFailureSignal(t *testing.T) {
	stub(t)
	abiFn = func() int { return 0 }
	code := Main([]string{"--policy", "/nonexistent", "--", "/bin/true"}, nil)
	if code != spec.ExitSetupFailed {
		t.Fatalf("code = %d", code)
	}
}

func TestSeccompFilterAssembles(t *testing.T) {
	f := SeccompFilter()
	if _, err := f.Policy.Assemble(); err != nil {
		t.Fatalf("filter must assemble on this arch: %v", err)
	}
	if !f.NoNewPrivs {
		t.Fatal("no_new_privs must be set")
	}
}

// default 档对齐 Docker 默认 profile：不含 AF_UNIX 拒绝，但保留 vsock / io_uring。
func TestSeccompDefaultFilter(t *testing.T) {
	f := SeccompDefaultFilter()
	if _, err := f.Policy.Assemble(); err != nil {
		t.Fatalf("default filter must assemble on this arch: %v", err)
	}
	if !f.NoNewPrivs {
		t.Fatal("no_new_privs must be set")
	}
	var names []string
	var socketConds []uint64
	for _, g := range f.Policy.Syscalls {
		names = append(names, g.Names...)
		for _, c := range g.NamesWithCondtions {
			if c.Name == "socket" && len(c.Conditions) == 1 {
				socketConds = append(socketConds, c.Conditions[0].Value)
			}
		}
	}
	// 只允许本地 socket 的那种「放开」：条件是 AF_VSOCK，不是 AF_UNIX。
	for _, v := range socketConds {
		if v == uint64(unix.AF_UNIX) {
			t.Fatal("default filter must not refuse AF_UNIX")
		}
	}
	if len(socketConds) == 0 || socketConds[0] != uint64(unix.AF_VSOCK) {
		t.Fatalf("default filter must refuse AF_VSOCK, got %v", socketConds)
	}
	for _, want := range []string{
		"io_uring_setup", "io_uring_enter", "io_uring_register",
		"add_key", "keyctl", "request_key", "syslog",
		"bpf", "perf_event_open", "userfaultfd",
		"mount", "umount2", "pivot_root", "unshare", "setns",
		"init_module", "kexec_load", "reboot", "swapon", "clock_settime",
	} {
		if !slices.Contains(names, want) {
			t.Errorf("default filter must deny %s", want)
		}
	}
	// 网络调用不在拒绝清单里：网络由 netns 隔离，不是 seccomp 的职责。
	for _, allowed := range []string{"connect", "accept", "listen", "bind", "sendto"} {
		if slices.Contains(names, allowed) {
			t.Errorf("%s is namespaced by the netns, not seccomp", allowed)
		}
	}
}

// 未知档位按 host 处理（保守），且两个档位的拒绝清单不同。
func TestFilterFor(t *testing.T) {
	if filterFor(spec.SeccompDefault).Policy.DefaultAction != SeccompDefaultFilter().Policy.DefaultAction {
		t.Fatal("default kind must select the default filter")
	}
	hostNames, defNames := countDenied(SeccompFilter()), countDenied(SeccompDefaultFilter())
	if hostNames == defNames {
		t.Fatal("host and default filters must differ")
	}
	if countDenied(filterFor("bogus")) != hostNames {
		t.Fatal("unknown kind must fall back to the host filter")
	}
}

func countDenied(f seccomp.Filter) int {
	n := 0
	for _, g := range f.Policy.Syscalls {
		n += len(g.Names) + len(g.NamesWithCondtions)
	}
	return n
}
