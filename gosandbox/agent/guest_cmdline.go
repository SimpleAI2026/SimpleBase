// 文件说明：guest_cmdline.go — gosandbox/agent 中 GuestConfig、ParseGuestCmdline 的实现（平台无关）
//
// 用法
//
//	type GuestConfig struct{…}  // GuestConfig 是从内核命令行解析出的 guest 配置
//	type GuestShare struct{…}  // GuestShare 是一条只读 virtiofs 共享
//	ParseGuestCmdline(s string) (GuestConfig, error)  // 解析 gosandbox.* 键
//
// 调用架构
//
//	[上游] guest_linux.go；单测
//	         │
//	         ▼
//	[本文件] gosandbox/agent/guest_cmdline.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库

package agent

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// AgentPortDefault 是 guest agent 回连宿主的默认 vsock 端口，与 vm/applevm.AgentPort 一致。
const AgentPortDefault = 1024

// GuestShare 是一条只读 virtiofs 共享：Tag 是设备标签，Guest 是挂载点。
type GuestShare struct {
	Tag   string
	Guest string
}

// GuestConfig 是 guest init 需要的全部配置，全部来自内核命令行的 gosandbox.* 键。
type GuestConfig struct {
	Port    uint32
	Disk    string
	Workdir string
	Mounts  []GuestShare
	Rosetta bool
}

// ParseGuestCmdline 解析内核命令行。只认 gosandbox.* 键；其余参数（console=、root= 等）忽略。
// 没有 gosandbox.init=1 视为不是 applevm guest，返回错误。
func ParseGuestCmdline(s string) (GuestConfig, error) {
	cfg := GuestConfig{Port: AgentPortDefault, Workdir: "/workspace"}
	isInit := false
	for _, f := range strings.Fields(s) {
		k, v, ok := strings.Cut(f, "=")
		if !ok || !strings.HasPrefix(k, "gosandbox.") {
			continue
		}
		switch strings.TrimPrefix(k, "gosandbox.") {
		case "init":
			isInit = v == "1"
		case "port":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil || n == 0 {
				return cfg, fmt.Errorf("invalid gosandbox.port %q", v)
			}
			cfg.Port = uint32(n)
		case "disk":
			if !strings.HasPrefix(v, "/dev/") {
				return cfg, fmt.Errorf("invalid gosandbox.disk %q", v)
			}
			cfg.Disk = v
		case "workdir":
			if !path.IsAbs(v) || path.Clean(v) == "/" {
				return cfg, fmt.Errorf("invalid gosandbox.workdir %q", v)
			}
			cfg.Workdir = path.Clean(v)
		case "mount":
			tag, guest, ok := strings.Cut(v, ":")
			guest = path.Clean(guest)
			if !ok || tag == "" || !strings.HasPrefix(guest, "/mnt/") {
				return cfg, fmt.Errorf("invalid gosandbox.mount %q (want tag:/mnt/...)", v)
			}
			cfg.Mounts = append(cfg.Mounts, GuestShare{Tag: tag, Guest: guest})
		case "rosetta":
			cfg.Rosetta = v == "1"
		}
	}
	if !isInit {
		return cfg, errors.New("not an applevm guest (gosandbox.init=1 missing)")
	}
	return cfg, nil
}
