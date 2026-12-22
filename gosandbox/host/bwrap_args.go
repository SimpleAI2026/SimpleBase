// 文件说明：bwrap_args.go — gosandbox/host 中 BwrapInput、BwrapArgs 等符号的实现
//
// 用法
//
//	type BwrapInput struct{…}  // BwrapInput 是生成 bwrap 参数所需的全部输入
//	BwrapArgs(in BwrapInput) ([]string, error)  // BwrapArgs 生成 bwrap 参数（不含 bwrap 本身）
//	ScratchDirs(p Policy) []string  // ScratchDirs 返回沙盒内需要 tmpfs 的目录
//
// 调用架构
//
//	[上游] gocloudagent/cli, gocloudagent/tools, gosandbox/box, gosandbox/vm/box 等 5 个
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/host/bwrap_args.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库
//	[同包] bwrap_args_extra_test.go, cgroup.go, cgroup_linux.go, cgroup_linux_test.go, glob.go 等 36 个
//	[关键引用] BwrapInput ← bwrap_args_extra_test.go, glob_test.go；BwrapArgs ← glob_test.go, policy_test.go；ScratchDirs ← run_linux.go
//
// 主要符号
//
//	const InnerPolicyPath
//	var MaskedPaths
//	var ReadonlyPaths
//	type BwrapInput struct{…}
//	BwrapArgs(in BwrapInput) ([]string, error)
//	policyMountArgs(in BwrapInput, exists, isDir func(string) bool) ([]string, error)
//	systemMountArgs(in BwrapInput, exists, isDir func(string) bool) []string
//	namespaceArgs(in BwrapInput) []string
//	innerPolicyArgs(in BwrapInput) []string
//	commandArgs(in BwrapInput) []string
//	sizeOrZero(supported bool, size int64) int64
//	tmpfsArgs(target string, size int64) []string
//	ScratchDirs(p Policy) []string

package host

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// InnerPolicyPath 是 helper 在沙盒内读取策略的位置（父进程经 --file 放入）。
//
// 放在 /tmp 而不是 /run：沙盒根是 `--ro-bind / /`，bwrap 无法在只读根上
// 新建 /run/gosandbox（报 "Can't create file ...: Read-only file system"）。
// /tmp 在参数里已被 tmpfs 覆盖，是沙盒里少数可写且必然存在的目录。
const InnerPolicyPath = "/tmp/gosandbox/policy.json"

// MaskedPaths 是 Docker 默认遮蔽的路径：文件盖 /dev/null，目录盖空 tmpfs，读不到内容。
// 这些文件或目录会泄露宿主内核信息（内存布局、密钥、调度器状态、固件）。
var MaskedPaths = []string{
	"/proc/kcore",
	"/proc/keys",
	"/proc/latency_stats",
	"/proc/timer_list",
	"/proc/timer_stats",
	"/proc/sched_debug",
	"/proc/scsi",
	"/sys/firmware",
}

// ReadonlyPaths 是 Docker 默认再盖成只读的路径：容器内可以读，不能改。
var ReadonlyPaths = []string{
	"/proc/bus",
	"/proc/fs",
	"/proc/irq",
	"/proc/sys",
	"/proc/sysrq-trigger",
}

// BwrapInput 是生成 bwrap 参数所需的全部输入。
type BwrapInput struct {
	Policy Policy
	// Dir 是命令的工作目录（已解析的绝对路径）。
	Dir string
	// Helper 是 gosandbox-inner 的绝对路径（沙盒内同路径可见，因为根是只读绑定）。
	Helper string
	// Argv 是沙盒内最终执行的命令，例如 {"/bin/sh","-c",cmd}。
	Argv []string
	// PolicyFD 是承载 policy.json 的 fd 号（ExtraFiles[0] 即 3）。
	PolicyFD int
	// DisableUserNS 为真时追加 --disable-userns（bwrap >= 0.8.0 且非 setuid）。
	DisableUserNS bool
	// SizesSupported 为真表示 bwrap 支持 --size（>= 0.9）。为假时忽略
	// Policy.ShmBytes / TmpBytes 的大小，退化成不限大小的 tmpfs，避免 bwrap 直接报错。
	SizesSupported bool
	// Exists 判断路径是否存在；nil 取 os.Lstat。用于只读子路径、强制 deny 表、deny_read 与 masked/readonly 路径，便于测试。
	Exists func(string) bool
	// IsDir 判断路径是否为目录；nil 取 os.Stat。用于 deny_read 与 masked 路径选择空 tmpfs 或 /dev/null。
	IsDir func(string) bool
	// Home 是用户 HOME，用于判断强制 deny 表是否要追加 HOME 下的 shell/git 配置；
	// 空串表示取 os.UserHomeDir()。测试可传入固定值。
	Home string
	// CTTY 为真时让 helper 把 stdin 设为控制终端（交互 PTY 会话）。
	CTTY bool
}

// BwrapArgs 生成 bwrap 参数（不含 bwrap 本身）。
//
// 顺序固定，后挂的更具体路径覆盖先挂的：
// 会话/退出 → 只读根 → /tmp tmpfs → 可写绑定 → 只读路径（含强制 deny 表）→ deny_read → /dev /proc →
// 命名空间 → cap-drop → 策略文件 → chdir → helper。
// 各段在同文件的 *Args 里生成，这里只负责校验、解析探针并按上述顺序拼接：
// 段落的先后就是挂载与隔离的语义，调整顺序前先确认后挂的仍然覆盖先挂的。
func BwrapArgs(in BwrapInput) ([]string, error) {
	p := in.Policy
	if !p.Isolates() {
		return nil, ErrNotIsolated
	}
	if err := Validate(p); err != nil {
		return nil, err
	}
	if in.Helper == "" || !filepath.IsAbs(in.Helper) {
		return nil, errors.New("host: helper path must be absolute")
	}
	if len(in.Argv) == 0 {
		return nil, errors.New("host: empty argv")
	}
	exists := in.Exists
	if exists == nil {
		exists = func(s string) bool { _, err := os.Lstat(s); return err == nil }
	}
	isDir := in.IsDir
	if isDir == nil {
		isDir = func(s string) bool { st, err := os.Stat(s); return err == nil && st.IsDir() }
	}

	// 会话/退出 → 只读根。
	args := []string{"--new-session", "--die-with-parent", "--ro-bind", "/", "/"}
	mounts, err := policyMountArgs(in, exists, isDir)
	if err != nil {
		return nil, err
	}
	args = append(args, mounts...)
	args = append(args, systemMountArgs(in, exists, isDir)...)
	args = append(args, namespaceArgs(in)...)
	args = append(args, innerPolicyArgs(in)...)
	args = append(args, commandArgs(in)...)
	return args, nil
}

// policyMountArgs 是由策略决定的挂载，顺序为：
// /tmp tmpfs → 可写绑定 → 只读路径（含强制 deny 表）→ deny_read。
func policyMountArgs(in BwrapInput, exists, isDir func(string) bool) ([]string, error) {
	p := in.Policy
	mode := p.EffectiveMode()
	var args []string

	// /tmp 用 tmpfs，否则编译器等写不了临时文件。必须在所有绑定之前挂：
	// 工作区或可写根可能位于 /tmp 之下（如 /tmp/ws），后挂的 tmpfs 会把它们整个盖掉。
	// /tmp 本身已被可写根覆盖时不再挂。
	for _, s := range ScratchDirs(p) {
		args = append(args, tmpfsArgs(s, sizeOrZero(in.SizesSupported, p.TmpBytes))...)
	}

	// 可写绑定。read-only 档不绑工作区。
	var writable []string
	if mode == ModeWorkspaceWrite {
		writable = append(writable, filepath.Clean(p.Workspace))
	}
	for _, r := range p.WritableRoots {
		writable = append(writable, filepath.Clean(r))
	}
	for _, w := range writable {
		args = append(args, "--bind", w, w)
	}

	// 工作区内的只读路径：用户配置的只读子路径加强制 deny 表。只在可写时才有意义，
	// 且仅覆盖存在的路径（--ro-bind 到不存在的路径会让 bwrap 启动失败）。
	// 文件与目录都用 --ro-bind 自身，不需要区分。
	home := in.Home
	if home == "" {
		home = userHome()
	}
	if mode == ModeWorkspaceWrite {
		for _, abs := range readOnlyPaths(p, home, exists) {
			args = append(args, "--ro-bind", abs, abs)
		}
	}

	// 不可读路径：目录盖空 tmpfs，文件盖 /dev/null。
	// glob 条目在这里展开为当下存在的路径（快照语义）。
	var denied []string
	for _, d := range p.DenyRead {
		if isGlobEntry(d) {
			path, _ := splitDenyEntry(d)
			matches, err := ExpandGlob(path)
			if err != nil {
				return nil, err
			}
			denied = append(denied, matches...)
			continue
		}
		path, _ := splitDenyEntry(d)
		denied = append(denied, path)
	}
	for _, d := range denied {
		d = filepath.Clean(d)
		if !exists(d) {
			continue
		}
		if isDir(d) {
			args = append(args, "--tmpfs", d)
		} else {
			args = append(args, "--ro-bind", "/dev/null", d)
		}
	}
	return args, nil
}

// systemMountArgs 是与策略无关的固定挂载（只有 /dev/shm 的大小取自策略），顺序为：
// /dev /proc → /dev/shm → Docker 默认的 masked / readonly 路径。
func systemMountArgs(in BwrapInput, exists, isDir func(string) bool) []string {
	p := in.Policy
	args := []string{"--dev", "/dev", "--proc", "/proc"}
	// /dev/shm 默认与宿主一致；显式给了大小就单独挂一个 tmpfs 盖上去。
	// 编译类任务（Go、Rust、Chromium）在 64MiB 下会失败。
	if p.ShmBytes > 0 {
		args = append(args, tmpfsArgs("/dev/shm", sizeOrZero(in.SizesSupported, p.ShmBytes))...)
	}
	// Docker 默认的 masked / readonly 路径：masked 文件盖 /dev/null、目录盖空 tmpfs，
	// readonly 文件与目录都再挂一次只读。只在路径存在时挂，否则 bwrap 会因目标不存在而启动失败。
	for _, m := range MaskedPaths {
		if !exists(m) {
			continue
		}
		if isDir(m) {
			args = append(args, "--tmpfs", m)
		} else {
			args = append(args, "--ro-bind", "/dev/null", m)
		}
	}
	for _, m := range ReadonlyPaths {
		if exists(m) {
			args = append(args, "--ro-bind", m, m)
		}
	}
	return args
}

// namespaceArgs 是命名空间：user / pid / ipc / net 全部隔离。
// DisableUserNS 为真时再追加 --disable-userns（bwrap >= 0.8.0 且非 setuid）。
func namespaceArgs(in BwrapInput) []string {
	args := []string{"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-net"}
	if in.DisableUserNS {
		args = append(args, "--disable-userns")
	}
	return args
}

// innerPolicyArgs 是沙盒内 helper 的权限与策略来源：收掉全部 capability，
// 再把 policy.json 经 --file 放到 InnerPolicyPath。PolicyFD 为 0 时取 ExtraFiles[0]（即 3）。
func innerPolicyArgs(in BwrapInput) []string {
	fd := in.PolicyFD
	if fd == 0 {
		fd = 3
	}
	return []string{"--cap-drop", "ALL",
		"--dir", filepath.Dir(InnerPolicyPath),
		"--perms", "0400", "--file", strconv.Itoa(fd), InnerPolicyPath}
}

// commandArgs 是 chdir 与最终命令：-- 之后是 helper 及其参数，再来一个 -- 之后才是沙盒内执行的 Argv。
// CTTY 为真时让 helper 把 stdin 设为控制终端（交互 PTY 会话）。
func commandArgs(in BwrapInput) []string {
	var args []string
	if in.Dir != "" {
		args = append(args, "--chdir", in.Dir)
	}
	args = append(args, "--", in.Helper, "--policy", InnerPolicyPath)
	if in.CTTY {
		args = append(args, "--ctty")
	}
	args = append(args, "--")
	args = append(args, in.Argv...)
	return args
}

// tmpfsArgs 返回挂一个 tmpfs 的参数。size > 0 时带 --size（bwrap >= 0.9）；
// 老版本 bwrap 不认 --size，所以只在显式配置时使用，由 Probe 的 BwrapSize 决定是否可用。
// sizeOrZero 在 bwrap 不支持 --size 时返回 0，让 tmpfs 退化为不限大小，
// 而不是让 bwrap 因为不认识的参数直接失败。
func sizeOrZero(supported bool, size int64) int64 {
	if !supported {
		return 0
	}
	return size
}

func tmpfsArgs(target string, size int64) []string {
	if size > 0 {
		return []string{"--size", strconv.FormatInt(size, 10), "--tmpfs", target}
	}
	return []string{"--tmpfs", target}
}

// ScratchDirs 返回沙盒内需要 tmpfs 的目录。工作区或可写根已经覆盖 /tmp 时不重复挂。
func ScratchDirs(p Policy) []string {
	covered := func(path string) bool {
		roots := append([]string{}, p.WritableRoots...)
		if p.EffectiveMode() == ModeWorkspaceWrite {
			roots = append(roots, p.Workspace)
		}
		for _, r := range roots {
			r = filepath.Clean(r)
			if path == r || strings.HasPrefix(path, r+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	if covered("/tmp") {
		return nil
	}
	return []string{"/tmp"}
}
