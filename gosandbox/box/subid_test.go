//go:build linux

// 文件说明：subid_test.go — gosandbox/box 的单元测试（TestSubIDMapSingleSegment、TestSubIDMapMultiSegment 等）
//
// 用法
//
//	go test ./gosandbox/box -run 'TestSubIDMapSingleSegment|TestSubIDMapMultiSegment|TestSubIDMapCapsTotal|TestSubIDMapRangesAreContiguous'
//
// 调用架构
//
//	[上游] gosandbox/cmd, gosandbox/vm/box
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/box/subid_test.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] backpressure_test.go, copytree.go, deadline.go, egress_e2e_test.go, files.go 等 26 个
//
// 主要符号
//
//	TestSubIDMapSingleSegment(t *testing.T)
//	TestSubIDMapMultiSegment(t *testing.T)
//	TestSubIDMapCapsTotal(t *testing.T)
//	TestSubIDMapRangesAreContiguous(t *testing.T)
//	TestSubIDSpec(t *testing.T)
//	TestBuildArgsBwrapIDMapCapability(t *testing.T)
//	TestBuildArgsBwrapIDMapProbeCachedPerPath(t *testing.T)

package box

// subid_test.go：多段 uid 映射的计划生成与 bwrap 参数能力门禁。
//
// 这部分错了会让沙盒里的服务用户「看起来存在但 setuid 失败」，
// 或者反过来把系统 uid 段也映射进去。所以计划本身要钉住；
// bwrap 不支持 --uidmap/--gidmap 时宿主参数与 agent 规格必须一起退回单段。

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// 单段模式：不产生任何映射参数。
func TestSubIDMapSingleSegment(t *testing.T) {
	m := SubIDMap{Reason: "no subuid"}
	if m.MultiSegment() {
		t.Fatal("must not be multi-segment")
	}
	if args := m.IDMapArgs(); len(args) != 0 {
		t.Fatalf("args = %v", args)
	}
	uids, gids := m.MappedRanges()
	if len(uids) != 0 || len(gids) != 0 {
		t.Fatalf("uids=%v gids=%v", uids, gids)
	}
	if spec := subIDSpec(m); spec != "" {
		t.Fatalf("spec = %q", spec)
	}
}

// 多段模式：第一段是 0→宿主 uid，之后从 1000 起铺开。
func TestSubIDMapMultiSegment(t *testing.T) {
	m := SubIDMap{
		UID: 1000, GID: 1000,
		UIDs:           []SubID{{Start: 100000, Count: 65536}},
		GIDs:           []SubID{{Start: 100000, Count: 65536}},
		SandboxUIDBase: 1000, SandboxGIDBase: 1000,
	}
	if !m.MultiSegment() {
		t.Fatal("must be multi-segment")
	}
	args := m.IDMapArgs()
	if len(args) == 0 {
		t.Fatal("no args")
	}
	// 参数是键值成对出现。
	if len(args)%2 != 0 {
		t.Fatalf("args must be key/value pairs: %v", args)
	}
	joined := strings.Join(args, " ")
	// 沙盒内 0 → 宿主 1000。
	if !strings.Contains(joined, "--uidmap 0:1000:1") {
		t.Errorf("missing root mapping: %s", joined)
	}
	// 沙盒内 1000 起的一段 → 宿主 100000 起。
	if !strings.Contains(joined, "--uidmap 1000:100000:") {
		t.Errorf("missing service-user range: %s", joined)
	}
	if !strings.Contains(joined, "--gidmap 0:1000:1") {
		t.Errorf("missing gid root mapping: %s", joined)
	}
}

// 映射总量截到 maxMappedIDs。
func TestSubIDMapCapsTotal(t *testing.T) {
	m := SubIDMap{
		UID: 1000, GID: 1000,
		UIDs:           []SubID{{Start: 100000, Count: 1 << 20}}, // 一百万，远超上限
		GIDs:           []SubID{{Start: 100000, Count: 1 << 20}},
		SandboxUIDBase: 1000, SandboxGIDBase: 1000,
	}
	uids, _ := m.MappedRanges()
	var total uint32
	for _, r := range uids {
		total += r.Count
	}
	if total > maxMappedIDs {
		t.Fatalf("mapped %d ids, want <= %d", total, maxMappedIDs)
	}
	if total == 0 {
		t.Fatal("should map something")
	}
}

// 区间不重叠、连续。
func TestSubIDMapRangesAreContiguous(t *testing.T) {
	m := SubIDMap{
		UID: 1000, GID: 1000,
		UIDs:           []SubID{{Start: 100000, Count: 500}, {Start: 200000, Count: 500}},
		GIDs:           []SubID{{Start: 100000, Count: 500}},
		SandboxUIDBase: 1000, SandboxGIDBase: 1000,
	}
	uids, _ := m.MappedRanges()
	if len(uids) != 2 {
		t.Fatalf("uids = %v", uids)
	}
	if uids[0].Start != 1000 || uids[0].Count != 500 {
		t.Fatalf("first = %+v", uids[0])
	}
	if uids[1].Start != 1500 {
		t.Fatalf("second must start right after the first: %+v", uids[1])
	}
	// 沙盒内不该出现 0（那是 agent 自己的 root，单独映射）。
	for _, r := range uids {
		if r.Start == 0 {
			t.Fatal("mapped range must not start at 0")
		}
	}
}

// 启动参数规格：只有多段模式才生成。
func TestSubIDSpec(t *testing.T) {
	m := SubIDMap{
		UID: 1000, GID: 1000,
		UIDs:           []SubID{{Start: 100000, Count: 1000}},
		GIDs:           []SubID{{Start: 100000, Count: 1000}},
		SandboxUIDBase: 1000, SandboxGIDBase: 1000,
	}
	spec := subIDSpec(m)
	if spec == "" {
		t.Fatal("no spec")
	}
	if !strings.Contains(spec, "uid=1000-1999") {
		t.Errorf("spec = %q", spec)
	}
	if !strings.Contains(spec, "gid=1000-1999") {
		t.Errorf("spec = %q", spec)
	}
	// 格式必须与 agent 的 parseUserMapping 一致：
	// `uid=lo-hi,lo-hi;gid=lo-hi`（agent 侧有对应的解析测试）。
	if !strings.HasPrefix(spec, "uid=") {
		t.Errorf("spec must start with uid=: %q", spec)
	}
	if !strings.Contains(spec, "uid=1000-1999;gid=") {
		t.Errorf("spec separators look wrong: %q", spec)
	}
}

func testMultiSubIDMap() SubIDMap {
	return SubIDMap{
		UID: 1000, GID: 1000,
		UIDs:           []SubID{{Start: 100000, Count: 65536}},
		GIDs:           []SubID{{Start: 100000, Count: 65536}},
		SandboxUIDBase: 1000, SandboxGIDBase: 1000,
		Newuidmap: "/usr/bin/newuidmap", Newgidmap: "/usr/bin/newgidmap",
	}
}

func stubProbeSubIDs(t *testing.T, m SubIDMap) {
	t.Helper()
	prevMap := subidMap
	subidMap = m
	subidOnce = sync.Once{}
	subidOnce.Do(func() {})
	t.Cleanup(func() {
		subidMap = prevMap
		subidOnce = sync.Once{}
	})
}

func writeFakeBwrapHelp(t *testing.T, dir, help string, fail bool) string {
	t.Helper()
	bwrap := filepath.Join(dir, "bwrap")
	counter := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho call >> '" + counter + "'\n"
	if fail {
		script += "echo 'simulated bwrap failure' >&2\nexit 1\n"
	} else {
		script += "cat <<'BWRAP_HELP_EOF'\n" + help + "\nBWRAP_HELP_EOF\n"
	}
	if err := os.WriteFile(bwrap, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bwrap
}

func argValue(args []string, flag string) (string, bool) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func TestBuildArgsBwrapIDMapCapability(t *testing.T) {
	const bothFlags = "Usage: bwrap [OPTIONS...]\n  --uidmap FD:UID:COUNT\n  --gidmap FD:GID:COUNT\n"
	cases := []struct {
		name          string
		help          string
		fail          bool
		wantMulti     bool
		wantReasonHas string
	}{
		{name: "both flags supported", help: bothFlags, wantMulti: true},
		{name: "missing uidmap", help: "Usage: bwrap\n  --gidmap GID:HOST:COUNT\n", wantReasonHas: "--uidmap"},
		{name: "missing gidmap", help: "Usage: bwrap\n  --uidmap UID:HOST:COUNT\n", wantReasonHas: "--gidmap"},
		{name: "help command fails", fail: true, wantReasonHas: "--help"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := testMultiSubIDMap()
			stubProbeSubIDs(t, base)
			bwrap := writeFakeBwrapHelp(t, t.TempDir(), tc.help, tc.fail)
			t.Cleanup(func() {
				idMapProbeMu.Lock()
				delete(idMapProbeCache, bwrap)
				idMapProbeMu.Unlock()
			})
			var logs []string
			cfg := Config{
				Helper: "/bin/true", Bwrap: bwrap, Root: t.TempDir(), Workspace: "/workspace",
				Log: func(level, msg string, kv ...any) {
					if level == "warn" {
						logs = append(logs, msg+" "+fmt.Sprint(kv...))
					}
				},
			}
			argv, _, err := buildArgs(cfg)
			if err != nil {
				t.Fatal(err)
			}
			sep := slices.Index(argv, "--")
			if sep < 0 {
				t.Fatalf("missing argv separator: %v", argv)
			}
			bwrapArgs, agentArgs := argv[:sep], argv[sep+1:]
			hasBwrapUID := slices.Contains(bwrapArgs, "--uidmap")
			hasBwrapGID := slices.Contains(bwrapArgs, "--gidmap")
			agentSpec, hasAgentSpec := argValue(agentArgs, "--uidmap")
			innerUID, hasInnerUID := argValue(bwrapArgs, "--uid")
			innerGID, hasInnerGID := argValue(bwrapArgs, "--gid")
			if !hasInnerUID || innerUID != "0" || !hasInnerGID || innerGID != "0" {
				t.Fatalf("bwrap must pin inner uid/gid to 0: uid=%q gid=%q argv=%v", innerUID, innerGID, bwrapArgs)
			}
			if tc.wantMulti {
				if !hasBwrapUID || !hasBwrapGID || !hasAgentSpec {
					t.Fatalf("multi-segment mapping must drive both exits: bwrap=%v agentSpec=%q", bwrapArgs, agentSpec)
				}
				if want := subIDSpec(base); agentSpec != want {
					t.Fatalf("agent spec = %q, want %q", agentSpec, want)
				}
				if len(logs) != 0 {
					t.Fatalf("unexpected downgrade logs: %v", logs)
				}
				return
			}
			if hasBwrapUID || hasBwrapGID || hasAgentSpec {
				t.Fatalf("degraded mapping must clear both bwrap args and agent spec: bwrap=%v spec=%q", bwrapArgs, agentSpec)
			}
			if len(logs) == 0 || !strings.Contains(logs[0], tc.wantReasonHas) {
				t.Fatalf("missing explicit single-segment downgrade reason %q in logs: %v", tc.wantReasonHas, logs)
			}
		})
	}
}

func TestBuildArgsBwrapIDMapProbeCachedPerPath(t *testing.T) {
	stubProbeSubIDs(t, testMultiSubIDMap())
	dir := t.TempDir()
	bwrap := writeFakeBwrapHelp(t, dir, "--uidmap\n--gidmap\n", false)
	t.Cleanup(func() {
		idMapProbeMu.Lock()
		delete(idMapProbeCache, bwrap)
		idMapProbeMu.Unlock()
	})
	cfg := Config{Helper: "/bin/true", Bwrap: bwrap, Workspace: "/workspace"}
	for i := 0; i < 3; i++ {
		// 每个沙盒使用独立 Root：policy.json 权限为 0400，不能在同一 Root 下重复覆盖。
		cfg.Root = t.TempDir()
		if _, _, err := buildArgs(cfg); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "call"); got != 1 {
		t.Fatalf("bwrap --help ran %d times for one path, want 1", got)
	}
}
