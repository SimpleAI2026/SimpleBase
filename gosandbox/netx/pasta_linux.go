//go:build linux

// 文件说明：pasta_linux.go — gosandbox/netx 中 Available、PastaPath 等符号的实现
//
// 用法
//
//	Available() bool  // Available 报告本机是否装了 pasta
//	PastaPath() string  // PastaPath 返回要用的 pasta 路径（空表示不可用）
//	type StartOptions struct{…}  // StartOptions 是出网配置
//	type Runner struct{…}  // Runner 是一个正在运行的 pasta 进程
//	Start(ctx context.Context, opt StartOptions) (*Runner, error)  // Start 给一个 netns 接上出网
//
// 调用架构
//
//	[上游] gosandbox/box, gosandbox/vm/box, internal/app
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/netx/pasta_linux.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] netx.go, netx_test.go, pasta_other.go
//
// 主要符号
//
//	var pastaCandidates
//	var pastaOnce / pastaPath
//	Available() bool
//	PastaPath() string
//	var nsenterCandidates
//	nsenterPath() (string, bool)
//	type StartOptions struct{…}
//	type Runner struct{…}
//	... 另有 8 个顶层符号

package netx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
)

// DefaultPastaPath 是 pasta 的常见安装位置（第一个存在的会被用）。
var pastaCandidates = []string{
	"/usr/bin/pasta",
	"/usr/local/bin/pasta",
	"/bin/pasta",
}

// pastaOnce 缓存「本机有没有 pasta」。
var (
	pastaOnce sync.Once
	pastaPath string
)

// Available 报告本机是否装了 pasta。
func Available() bool {
	pastaOnce.Do(func() {
		if p := os.Getenv("GOSANDBOX_PASTA"); p != "" {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				pastaPath = p
				return
			}
		}
		for _, c := range pastaCandidates {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				pastaPath = c
				return
			}
		}
	})
	return pastaPath != ""
}

// PastaPath 返回要用的 pasta 路径（空表示不可用）。
func PastaPath() string {
	if !Available() {
		return ""
	}
	return pastaPath
}

// nsenterCandidates 是 nsenter 的常见安装位置（util-linux）。
var nsenterCandidates = []string{"/usr/bin/nsenter", "/bin/nsenter", "/usr/sbin/nsenter"}

// nsenterPath 返回可用的 nsenter 路径（空表示没有）。
func nsenterPath() (string, bool) {
	for _, c := range nsenterCandidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c, true
		}
	}
	return "", false
}

// StartOptions 是出网配置。
type StartOptions struct {
	// NetnsPID 是沙盒 agent 的 pid：pasta 通过 /proc/<pid>/ns/net 找到 netns。
	NetnsPID int
	// Mode 是档位；ModeNone 直接返回 nil。
	Mode Mode
	// MTU 覆盖默认 MTU；0 取 65520（pasta 的默认，比宿主常见的 1500 大，
	// 但 pasta 自己做分片，所以不会出错）。
	MTU int
	// Log 接收 pasta 的 stderr；nil 表示丢弃。
	Log func(line string)
}

// Runner 是一个正在运行的 pasta 进程。
type Runner struct {
	cmd *exec.Cmd
	// done 在进程退出后关闭。
	done chan struct{}
	err  error
}

// Start 给一个 netns 接上出网。
//
// ModeNone 返回 (nil, nil)：没有出网就是没有，不需要进程。
func Start(ctx context.Context, opt StartOptions) (*Runner, error) {
	if opt.Mode == ModeNone {
		return nil, nil
	}
	bin := PastaPath()
	if bin == "" {
		return nil, fmt.Errorf("%w: pasta not found (install passt, or set GOSANDBOX_PASTA)", ErrUnsupported)
	}
	if opt.NetnsPID <= 0 {
		return nil, errors.New("netx: NetnsPID is required")
	}
	mtu := opt.MTU
	if mtu <= 0 {
		mtu = 65520
	}
	// --config-net：让 pasta 在 netns 里配好地址与默认路由。
	// --no-map-gw：不要把宿主的 127.0.0.1 映射进沙盒——那等于把宿主的
	//               本地服务直接暴露给沙盒，是最容易忽略的一处越权。
	// --foreground：保持前台进程，Runner 的 Wait/Stop 才能跟踪真正的 pasta 生命周期。
	pastaArgs := []string{
		"--config-net", "--no-map-gw", "--quiet",
		"--mtu", fmt.Sprint(mtu), "--foreground", "--ns-ifname", "tap0",
	}

	cmdPath, args := bin, pastaArgs
	if ns, ok := nsenterPath(); ok && os.Geteuid() == 0 {
		// 以 root 运行时先进入目标 netns 再让 pasta 配 /proc/self/ns/net；
		// --runas 0 仅在 init userns 的 root 下可用。
		args = append([]string{"-t", fmt.Sprint(opt.NetnsPID), "-n", "--", bin},
			append(append([]string{}, pastaArgs...), "--runas", "0", "--netns", "/proc/self/ns/net")...)
		cmdPath = ns
	} else {
		// 非 root 下必须同时传 --userns 与 --netns：单独 --netns 隐含 --netns-only，
		// 会以 init userns 身份 setns 被内核拒绝；进入目标 userns 后即有该 netns 的能力。
		// 此路径不能带 --runas 0（setgid 0 在未显式映射外部 gid 0 时 EPERM）。
		args = append(append([]string{}, pastaArgs...),
			"--userns", fmt.Sprintf("/proc/%d/ns/user", opt.NetnsPID),
			"--netns", fmt.Sprintf("/proc/%d/ns/net", opt.NetnsPID))
	}
	cmd := exec.CommandContext(ctx, cmdPath, args...)
	if opt.Log != nil {
		cmd.Stderr = lineWriter(opt.Log)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: start pasta: %v", ErrUnsupported, err)
	}
	r := &Runner{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		r.err = cmd.Wait()
	}()
	if err := waitDefaultRoute(ctx, opt.NetnsPID, r.done); err != nil {
		_ = r.Stop()
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return r, nil
}

// Done 在 pasta 退出后关闭。
func (r *Runner) Done() <-chan struct{} { return r.done }

// Err 返回 pasta 的退出原因（正常退出为 nil）。
func (r *Runner) Err() error {
	select {
	case <-r.done:
		return r.err
	default:
		return nil
	}
}

// Stop 停掉 pasta。netns 已被销毁时进程自己就退了，这里只做兜底。
func (r *Runner) Stop() error {
	if r == nil || r.cmd == nil || r.cmd.Process == nil {
		return nil
	}
	select {
	case <-r.done:
		return nil
	default:
	}
	_ = r.cmd.Process.Kill()
	<-r.done
	return nil
}

// lineWriter 把子进程输出按行回调。
func lineWriter(fn func(string)) *lineBuf {
	return &lineBuf{fn: fn}
}

// lineBuf 是按行切分的 io.Writer。
type lineBuf struct {
	fn  func(string)
	buf []byte
}

// Write 实现 io.Writer。
func (w *lineBuf) Write(p []byte) (int, error) {
	n := len(p)
	w.buf = append(w.buf, p...)
	for {
		i := indexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := string(w.buf[:i])
		w.buf = w.buf[i+1:]
		w.fn(line)
	}
	// 单行过长时截断，避免无限累积。
	if len(w.buf) > 64<<10 {
		w.fn(string(w.buf))
		w.buf = nil
	}
	return n, nil
}

// indexByte 是 bytes.IndexByte 的短名，避免为一行代码引入 bytes。
func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}
