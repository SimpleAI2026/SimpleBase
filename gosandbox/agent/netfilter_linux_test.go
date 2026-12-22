//go:build linux

// 文件说明：netfilter_linux_test.go — gosandbox/agent 的黑洞路由 netlink dump 解析单元测试
//
// 用法
//
//	go test ./agent -run TestCollectBlackholeCIDRs
//
// 调用架构
//
//	[上游] go test
//	         ▼
//	[本文件] gosandbox/agent/netfilter_linux_test.go
//	         ▼
//	[同包] netfilter_linux.go
//
// 主要符号
//
//	TestCollectBlackholeCIDRs(t *testing.T)

package agent

import (
	"encoding/binary"
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

func routeMsg(t *testing.T, family, dstLen uint8, rtmType uint8, dst []byte) []byte {
	t.Helper()
	body := make([]byte, 12)
	body[0], body[1], body[7] = family, dstLen, rtmType
	if len(dst) > 0 {
		attr := make([]byte, 4+len(dst))
		binary.NativeEndian.PutUint16(attr[0:2], uint16(len(attr)))
		binary.NativeEndian.PutUint16(attr[2:4], unix.RTA_DST)
		copy(attr[4:], dst)
		body = append(body, attr...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	msg := make([]byte, 16+len(body))
	binary.NativeEndian.PutUint32(msg[0:4], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:6], unix.RTM_NEWROUTE)
	copy(msg[16:], body)
	return msg
}

func TestCollectBlackholeCIDRs(t *testing.T) {
	var part1, part2 []byte
	part1 = append(part1, routeMsg(t, unix.AF_INET, 16, unix.RTN_BLACKHOLE, net.ParseIP("169.254.0.0").To4())...)
	// 同前缀但普通 unicast 路由不应计入。
	part1 = append(part1, routeMsg(t, unix.AF_INET, 16, unix.RTN_UNICAST, net.ParseIP("10.0.0.0").To4())...)
	part2 = append(part2, routeMsg(t, unix.AF_INET6, 128, unix.RTN_BLACKHOLE, net.ParseIP("::1").To16())...)
	doneMsg := make([]byte, 16)
	binary.NativeEndian.PutUint32(doneMsg[0:4], 16)
	binary.NativeEndian.PutUint16(doneMsg[4:6], unix.NLMSG_DONE)
	part2 = append(part2, doneMsg...)

	found := make(map[string]bool)
	done, err := collectBlackholeCIDRs(part1, found)
	if err != nil || done {
		t.Fatalf("part1 must not be done: done=%v err=%v", done, err)
	}
	done, err = collectBlackholeCIDRs(part2, found)
	if err != nil || !done {
		t.Fatalf("part2: done=%v err=%v", done, err)
	}
	for _, want := range []string{"169.254.0.0/16", "::1/128"} {
		if !found[want] {
			t.Fatalf("missing %s in %v", want, found)
		}
	}
	if found["10.0.0.0/16"] {
		t.Fatalf("unicast route must not count as blackhole: %v", found)
	}

	bad := make([]byte, 16)
	binary.NativeEndian.PutUint32(bad[0:4], 999)
	binary.NativeEndian.PutUint16(bad[4:6], unix.RTM_NEWROUTE)
	if _, err := collectBlackholeCIDRs(bad, make(map[string]bool)); err == nil {
		t.Fatal("truncated message must return error")
	}
}
