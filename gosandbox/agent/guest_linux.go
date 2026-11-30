//go:build linux

// 文件说明：guest_linux.go — gosandbox/agent 中 GuestInit、MainVsock 的实现
//
// 用法
//
//	GuestInit(cmdline string) int  // 虚拟机 PID 1：挂文件系统与只读共享，拉起 agent 并回收孤儿进程
//	GuestAgent(args []string) int  // 虚拟机里的 agent：经 vsock 回连宿主并服务
//	ParseGuestCmdline(s string) (GuestConfig, error)  // 解析 gosandbox.* 内核参数（平台无关，见 guest_cmdline.go）
//
// 调用架构
//
//	[上游] gosandbox/cmd（gosandbox-inner --guest-init / 内核 init= 直接拉起）
//	         │
//	         ▼
//	[本文件] gosandbox/agent/guest_linux.go
//	         │ 依赖
//	         ▼
//	[下游] golang.org/x/sys/unix
//	[同包] agent.go（Serve）、loopback_linux.go（bringUpLoopback）

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// guestHostCID 是 vsock 上宿主的固定 CID。
const guestHostCID = unix.VMADDR_CID_HOST

// GuestInit 是 applevm 虚拟机里的 PID 1：
//  1. 挂 proc / sys / dev / tmp，把可写盘挂到工作目录，在 /mnt 上建 tmpfs 并挂好只读 virtiofs 共享；
//  2. 拉起回环；
//  3. 以子进程拉起 GuestAgent（经 vsock 跑与 box 完全相同的 agent 协议），自己只回收进程。
//
// 任何一步失败都直接关机（返回非零后内核 panic=-1 会重启 → 宿主看到虚拟机停止），
// 绝不在「共享没挂成只读」的状态下继续服务。
func GuestInit(cmdline string) int {
	cfg, err := ParseGuestCmdline(cmdline)
	if err != nil {
		return guestFail("cmdline", err)
	}
	if err := guestMountBase(); err != nil {
		return guestFail("mount base", err)
	}
	if err := guestMountDisk(cfg.Disk, cfg.Workdir); err != nil {
		return guestFail("mount disk", err)
	}
	if err := guestMountShares(cfg.Mounts); err != nil {
		return guestFail("mount shares", err)
	}
	if cfg.Rosetta {
		guestRegisterRosetta()
	}
	if err := bringUpLoopback(); err != nil {
		fmt.Fprintf(os.Stderr, "gosandbox-init: loopback: %v\n", err)
	}
	// PID 1 只做回收：agent 作为子进程运行，它自己的子进程由 exec.Cmd.Wait 回收；
	// 被 reparent 到 PID 1 的孙进程（Chromium 会派生大量）在这里统一回收，
	// 两者不会争抢同一个退出状态。
	self, err := os.Executable()
	if err != nil {
		self = "/usr/local/bin/gosandbox-inner"
	}
	agent := exec.Command(self, "--guest-agent", "--port", strconv.FormatUint(uint64(cfg.Port), 10))
	agent.Stdin, agent.Stdout, agent.Stderr = nil, os.Stdout, os.Stderr
	agent.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LANG=C.UTF-8"}
	if err := agent.Start(); err != nil {
		return guestFail("start agent", err)
	}
	agentPID := agent.Process.Pid
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil || pid == agentPID {
			break
		}
	}
	// agent 退出 = 宿主关闭了会话：关机。
	unix.Sync()
	_ = unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
	return 0
}

// GuestAgent 是虚拟机里的 agent 进程：经 vsock 回连宿主，在这条连接上服务到关闭。
func GuestAgent(args []string) int {
	port := uint32(AgentPortDefault)
	for i := 0; i < len(args); i++ {
		if args[i] == "--port" && i+1 < len(args) {
			n, err := strconv.ParseUint(args[i+1], 10, 32)
			if err != nil {
				fmt.Fprintf(os.Stderr, "gosandbox-inner: invalid --port %q\n", args[i+1])
				return 2
			}
			port = uint32(n)
			i++
		}
	}
	conn, err := guestDial(port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gosandbox-inner: %v\n", err)
		return 1
	}
	if err := Serve(conn, conn, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "gosandbox-inner: agent: %v\n", err)
		return 1
	}
	return 0
}

func guestFail(step string, err error) int {
	fmt.Fprintf(os.Stderr, "gosandbox-init: %s: %v\n", step, err)
	unix.Sync()
	_ = unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
	return 1
}

func guestMountBase() error {
	type m struct {
		src, dst, fs string
		flags        uintptr
		data         string
	}
	for _, x := range []m{
		{"proc", "/proc", "proc", unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC, ""},
		{"sysfs", "/sys", "sysfs", unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC, ""},
		{"devtmpfs", "/dev", "devtmpfs", unix.MS_NOSUID, "mode=0755"},
		{"tmpfs", "/tmp", "tmpfs", unix.MS_NOSUID | unix.MS_NODEV, "mode=1777"},
		{"tmpfs", "/run", "tmpfs", unix.MS_NOSUID | unix.MS_NODEV, "mode=0755"},
		// /mnt 是只读共享的父目录：rootfs 只读，挂载点只能建在 tmpfs 上。
		{"tmpfs", "/mnt", "tmpfs", unix.MS_NOSUID | unix.MS_NODEV, "mode=0755"},
	} {
		if err := unix.Mount(x.src, x.dst, x.fs, x.flags, x.data); err != nil && err != unix.EBUSY {
			return fmt.Errorf("%s: %w", x.dst, err)
		}
	}
	// Chromium 需要 /dev/shm 与 /dev/pts。
	for _, d := range []string{"/dev/shm", "/dev/pts"} {
		_ = os.MkdirAll(d, 0o755)
	}
	if err := unix.Mount("tmpfs", "/dev/shm", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777"); err != nil {
		return fmt.Errorf("/dev/shm: %w", err)
	}
	if err := unix.Mount("devpts", "/dev/pts", "devpts", unix.MS_NOSUID|unix.MS_NOEXEC, "mode=0620,ptmxmode=0666"); err != nil {
		return fmt.Errorf("/dev/pts: %w", err)
	}
	return nil
}

// guestMountDisk 把可写盘挂到工作目录。首次启动是空盘：先 mkfs.ext4。
// 工作目录必须事先存在于只读 rootfs 中（镜像约定 /workspace）。
func guestMountDisk(dev, workdir string) error {
	if dev == "" {
		return nil
	}
	if err := waitForDevice(dev, 10*time.Second); err != nil {
		return err
	}
	if err := unix.Mount(dev, workdir, "ext4", unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
		out, ferr := exec.Command("/sbin/mkfs.ext4", "-q", "-F", dev).CombinedOutput()
		if ferr != nil {
			return fmt.Errorf("mkfs.ext4 %s: %v: %s", dev, ferr, strings.TrimSpace(string(out)))
		}
		if err := unix.Mount(dev, workdir, "ext4", unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
			return fmt.Errorf("mount %s on %s: %w", dev, workdir, err)
		}
	}
	return nil
}

// guestMountShares 挂只读 virtiofs 共享，并在挂上之后再 remount 一次只读：
// 即使宿主侧 VZSharedDirectory 的 readOnly 因为某种原因没生效，guest 内也写不进去。
func guestMountShares(ms []GuestShare) error {
	for _, m := range ms {
		if err := os.MkdirAll(m.Guest, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", m.Guest, err)
		}
		flags := uintptr(unix.MS_RDONLY | unix.MS_NOSUID | unix.MS_NODEV)
		if err := unix.Mount(m.Tag, m.Guest, "virtiofs", flags, ""); err != nil {
			return fmt.Errorf("virtiofs %s on %s: %w", m.Tag, m.Guest, err)
		}
		if err := unix.Mount("", m.Guest, "", flags|unix.MS_REMOUNT|unix.MS_BIND, ""); err != nil {
			return fmt.Errorf("remount ro %s: %w", m.Guest, err)
		}
	}
	return nil
}

// guestRegisterRosetta 照 kiri-init 的做法注册 x86-64 binfmt；失败只警告。
func guestRegisterRosetta() {
	_ = os.MkdirAll("/run/rosetta", 0o755)
	if err := unix.Mount("rosetta", "/run/rosetta", "virtiofs", unix.MS_RDONLY, ""); err != nil {
		fmt.Fprintf(os.Stderr, "gosandbox-init: rosetta share unavailable: %v\n", err)
		return
	}
	if err := unix.Mount("binfmt_misc", "/proc/sys/fs/binfmt_misc", "binfmt_misc", 0, ""); err != nil && err != unix.EBUSY {
		fmt.Fprintf(os.Stderr, "gosandbox-init: no binfmt_misc: %v\n", err)
		return
	}
	const x8664 = ":rosetta:M::" +
		`\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02\x00\x3e\x00` + ":" +
		`\xff\xff\xff\xff\xff\xfe\xfe\x00\xff\xff\xff\xff\xff\xff\xff\xff\xfe\xff\xff\xff` +
		":/run/rosetta/rosetta:CF"
	if err := os.WriteFile("/proc/sys/fs/binfmt_misc/register", []byte(x8664), 0o200); err != nil {
		fmt.Fprintf(os.Stderr, "gosandbox-init: registering rosetta: %v\n", err)
	}
}

func waitForDevice(dev string, d time.Duration) error {
	deadline := time.Now().Add(d)
	for {
		if _, err := os.Stat(dev); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("device %s did not appear", dev)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// guestDial 经 vsock 回连宿主。宿主在启动虚拟机前已经监听，正常首次即成功；
// 设备探测偶有延迟，短暂重试。
func guestDial(port uint32) (*os.File, error) {
	var last error
	for i := 0; i < 100; i++ {
		fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return nil, fmt.Errorf("vsock socket: %w", err)
		}
		if err = unix.Connect(fd, &unix.SockaddrVM{CID: guestHostCID, Port: port}); err == nil {
			return os.NewFile(uintptr(fd), "vsock-ctrl"), nil
		}
		_ = unix.Close(fd)
		last = err
		time.Sleep(50 * time.Millisecond)
	}
	return nil, fmt.Errorf("vsock connect to host:%d: %w", port, last)
}
