//go:build linux

// 文件说明：blackhole_linux.go — gosandbox/netx 中 InstallBlackholeRoutes 与路由探测的实现
//
// 用法
//
//	InstallBlackholeRoutes(ctx context.Context, pid int, prefixes []string) error  // 在目标 netns 安装黑洞路由
//
// 调用架构
//
//	[上游] gosandbox/box
//	         │
//	         ▼
//	[本文件] gosandbox/netx/blackhole_linux.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] netx.go, pasta_linux.go
//
// 主要符号
//
//	InstallBlackholeRoutes(ctx context.Context, pid int, prefixes []string) error
//	runInNetns(ctx context.Context, pid int, name string, args ...string) ([]byte, error)
//	ipCommandPath() (string, error)
//	waitDefaultRoute(ctx context.Context, pid int, done <-chan struct{}) error

package netx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// InstallBlackholeRoutes 在 pid 所在的沙盒 netns 安装全部黑洞路由（幂等）。
//
// 必须从 bwrap 之外的宿主侧进程执行：Ubuntu 等发行版的 bwrap AppArmor 子配置会拒绝
// 沙盒内进程的一切 capability（含 CAP_NET_ADMIN），但创建者先进入子 userns 再进入
// netns（nsenter --preserve-credentials --user --net）具备该 userns 内能力，可正常写路由。
func InstallBlackholeRoutes(ctx context.Context, pid int, prefixes []string) error {
	if pid <= 0 {
		return errors.New("netx: network namespace pid must be positive")
	}
	if len(prefixes) == 0 {
		return nil
	}
	ip, err := ipCommandPath()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var lastErr error
		for _, cidr := range prefixes {
			out, err := runInNetns(ctx, pid, ip, "route", "replace", "blackhole", cidr)
			if err != nil {
				lastErr = fmt.Errorf("netx: install blackhole %s in netns of pid %d: %w (%s)",
					cidr, pid, err, strings.TrimSpace(string(out)))
				break
			}
		}
		if lastErr == nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// runInNetns 先切到目标 userns 再切到目标 netns 执行命令（非 root 创建者也可进入）。
func runInNetns(ctx context.Context, pid int, name string, args ...string) ([]byte, error) {
	ns, ok := nsenterPath()
	if !ok {
		return nil, errors.New("netx: nsenter not found (install util-linux)")
	}
	cmdArgs := []string{
		"--preserve-credentials",
		"--user=" + fmt.Sprintf("/proc/%d/ns/user", pid),
		"--net=" + fmt.Sprintf("/proc/%d/ns/net", pid),
		"--", name,
	}
	cmd := exec.CommandContext(ctx, ns, append(cmdArgs, args...)...)
	return cmd.CombinedOutput()
}

func ipCommandPath() (string, error) {
	if p, err := exec.LookPath("ip"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/usr/sbin/ip", "/sbin/ip"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("netx: ip command not found (install iproute2)")
}

// waitDefaultRoute 等 pasta 的 --config-net 在目标 netns 配好默认路由；pasta 提前退出或超时返回错误。
func waitDefaultRoute(ctx context.Context, pid int, done <-chan struct{}) error {
	ip, err := ipCommandPath()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-done:
			return fmt.Errorf("pasta exited before configuring netns of pid %d", pid)
		default:
		}
		out, err := runInNetns(ctx, pid, ip, "route", "show", "default")
		if err == nil && strings.Contains(string(out), "default") {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("netx: default route not ready in netns of pid %d: %s", pid, strings.TrimSpace(string(out)))
		}
		select {
		case <-done:
			return fmt.Errorf("pasta exited before configuring netns of pid %d", pid)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
}
