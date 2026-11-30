// 文件说明：boot.go — gosandbox/vm/applevm 的引导产物校验与内核命令行拼装（平台无关）
//
// 用法
//
//	type Options struct{…}  // Options 是 applevm 驱动的显式配置
//	ValidateBoot(o Options) error  // ValidateBoot 校验内核 / initrd / rootfs 与规格
//	BuildCmdline(o Options, mounts []GuestMount) string  // BuildCmdline 拼装传给 guest init 的内核命令行
//	GuestMounts(ms []vm.Mount) ([]GuestMount, error)  // GuestMounts 把 vm.Mount 映射为 virtiofs tag
//
// 调用架构
//
//	[上游] driver_darwin.go，单测
//	         │
//	         ▼
//	[本文件] gosandbox/vm/applevm/boot.go
//	         │ 依赖
//	         ▼
//	[下游] gosandbox/vm，标准库

// Package applevm 是 macOS 上的 vm.Driver：用 Apple Virtualization.framework 跑一台
// Linux 虚拟机，宿主目录只读共享进去（virtiofs），写只落在虚拟机自己的磁盘上。
// 虚拟机里的 PID 1 是 gosandbox-inner --guest-init，它挂好文件系统后 exec 成
// gosandbox-inner --agent --vsock，经 vsock 回连宿主；之后的帧协议与 vm/box 完全相同。
//
// 参考实现：thirdparty/kiri/crates/kiri-vmm/src/apple.rs（Rust + objc2）。
package applevm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

// AgentPort 是 guest agent 回连宿主的 vsock 端口（与 kiri 一样由宿主先监听）。
const AgentPort = 1024

// MountRoot 是只读共享在 guest 内的父目录：guest init 在这里挂一层 tmpfs 用来建挂载点，
// 因为 rootfs 是只读的，任意路径都建不了目录。
const MountRoot = "/mnt"

// arm64Magic 是 arm64 Linux Image 头里 0x38 处的魔数 "ARM\x64"。
const arm64Magic = 0x644d5241

// 引导产物与规格的上限，防止误把整块盘当内核传进来。
const (
	maxKernelBytes = 256 << 20
	maxInitrdBytes = 1 << 30
)

// Options 是 applevm 驱动的显式配置，不依赖调用方的配置结构。
type Options struct {
	// Root 是所有沙盒目录的父目录，绝对路径；每个沙盒在 Root/<name>/ 下放 disk.img、
	// console.log 与 logs/。
	Root string
	// Kernel / Initrd / Rootfs 是本地引导产物的绝对路径。Rootfs 以只读方式挂给虚拟机。
	Kernel string
	Initrd string
	Rootfs string
	// CPUs / MemoryMiB 是整台虚拟机的规格；0 取 4 / 4096。
	CPUs      int
	MemoryMiB int
	// DiskMiB 是每个沙盒稀疏可写盘的大小；0 取 16384。
	DiskMiB int
	// Workdir 是沙盒内逻辑工作目录；空 = /workspace（可写盘挂在这里）。
	Workdir string
	// MaxFileBytes 是 ReadFile 的读取上限；<=0 取 1 MiB。
	MaxFileBytes int
	// MaxOutputBytes 是单次命令输出的内存上限；<=0 不限。
	MaxOutputBytes int
	// Rosetta 为真时把 Rosetta 共享进虚拟机并注册 binfmt，让 x86-64 Linux 程序可运行
	// （宿主没装 Rosetta 时忽略）。
	Rosetta bool
	// Log 接收驱动日志；nil 表示不输出。
	Log vm.LogFunc
}

func (o Options) withDefaults() Options {
	if o.CPUs <= 0 {
		o.CPUs = 4
	}
	if o.MemoryMiB <= 0 {
		o.MemoryMiB = 4096
	}
	if o.DiskMiB <= 0 {
		o.DiskMiB = 16384
	}
	if o.Workdir == "" {
		o.Workdir = "/workspace"
	}
	return o
}

// ValidateBoot 校验 Options 中的产物与规格：路径绝对且存在、内核是 arm64 Image、
// 大小在上限之内。错误消息可直接展示给用户。
func ValidateBoot(o Options) error {
	o = o.withDefaults()
	var errs []string
	if o.Root == "" || !filepath.IsAbs(o.Root) {
		errs = append(errs, "root must be an absolute path")
	}
	var missing []string
	check := func(name, p string, max int64) {
		if p == "" || !filepath.IsAbs(p) {
			errs = append(errs, name+" must be an absolute path")
			return
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			missing = append(missing, name+"="+p)
			return
		}
		if max > 0 && fi.Size() > max {
			errs = append(errs, fmt.Sprintf("%s is too large (%d bytes)", name, fi.Size()))
		}
	}
	check("kernel", o.Kernel, maxKernelBytes)
	check("initrd", o.Initrd, maxInitrdBytes)
	check("rootfs", o.Rootfs, 0)
	if len(missing) > 0 {
		errs = append(errs, "boot artifacts missing: "+strings.Join(missing, ", "))
	} else if o.Kernel != "" {
		if err := checkArm64Image(o.Kernel); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if o.CPUs > 16 {
		errs = append(errs, "cpus must be 1-16")
	}
	if o.MemoryMiB < 512 || o.MemoryMiB > 65536 {
		errs = append(errs, "memory_mib must be 512-65536")
	}
	if o.DiskMiB < 512 || o.DiskMiB > 262144 {
		errs = append(errs, "disk_mib must be 512-262144")
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: applevm: %s", vm.ErrUnavailable, strings.Join(errs, "; "))
	}
	return nil
}

// checkArm64Image 读内核头 0x38 处的魔数。Virtualization.framework 在 arm64 上只接受
// 未压缩的 Image；传 vmlinuz（gzip / EFI stub）会在启动时才失败，且错误不可读。
func checkArm64Image(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("kernel: %v", err)
	}
	defer f.Close()
	var hdr [0x40]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return errors.New("kernel is not an arm64 Linux Image (file too short)")
	}
	if binary.LittleEndian.Uint32(hdr[0x38:]) != arm64Magic {
		return errors.New("kernel is not an uncompressed arm64 Linux Image (missing ARM\\x64 magic; gunzip vmlinuz first)")
	}
	return nil
}

// GuestMount 是一条只读共享在 virtiofs 上的落地：Tag 是设备标签，Guest 是 guest 内路径。
type GuestMount struct {
	Tag   string
	Host  string
	Guest string
}

// GuestMounts 校验并把 vm.Mount 映射为 virtiofs 标签。Guest 必须位于 MountRoot 之下
// （rootfs 只读，只有那里有可写的 tmpfs 来建挂载点）。
func GuestMounts(ms []vm.Mount) ([]GuestMount, error) {
	if err := vm.ValidateMounts(ms); err != nil {
		return nil, err
	}
	out := make([]GuestMount, 0, len(ms))
	for i, m := range ms {
		g := filepath.Clean(m.Guest)
		if !strings.HasPrefix(g, MountRoot+"/") {
			return nil, fmt.Errorf("%w: mount %d: applevm guest path must be under %s/", vm.ErrInvalid, i, MountRoot)
		}
		if strings.ContainsAny(g, " ,:\t\n") {
			return nil, fmt.Errorf("%w: mount %d: guest path must not contain spaces, commas or colons", vm.ErrInvalid, i)
		}
		out = append(out, GuestMount{Tag: "ro" + strconv.Itoa(i), Host: filepath.Clean(m.Host), Guest: g})
	}
	return out, nil
}

// BuildCmdline 拼装内核命令行。guest init（gosandbox-inner --guest-init）只认
// gosandbox.* 键；其余是内核自己的参数。根盘以只读挂载，可写盘是 vdb。
func BuildCmdline(o Options, mounts []GuestMount) string {
	o = o.withDefaults()
	parts := []string{
		"console=hvc0", "root=/dev/vda", "ro", "rootwait", "quiet", "panic=-1",
		"init=/usr/local/bin/gosandbox-inner",
		"gosandbox.init=1",
		"gosandbox.port=" + strconv.Itoa(AgentPort),
		"gosandbox.disk=/dev/vdb",
		"gosandbox.workdir=" + o.Workdir,
	}
	sorted := append([]GuestMount(nil), mounts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Tag < sorted[j].Tag })
	for _, m := range sorted {
		parts = append(parts, "gosandbox.mount="+m.Tag+":"+m.Guest)
	}
	if o.Rosetta {
		parts = append(parts, "gosandbox.rosetta=1")
	}
	return strings.Join(parts, " ")
}
