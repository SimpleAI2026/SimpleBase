//go:build darwin

// 文件说明：probe_darwin.go — gosandbox/vm/applevm 的可用性探测
//
// 用法
//
//	Probe(opts Options) error  // 检查虚拟化 entitlement、引导产物与磁盘空间
//
// 调用架构
//
//	[上游] New、internal/app 装配
//	         │
//	         ▼
//	[本文件] gosandbox/vm/applevm/probe_darwin.go
//	         │ 依赖
//	         ▼
//	[下游] Virtualization.framework / Security.framework、boot.go、x/sys/unix

package applevm

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"golang.org/x/sys/unix"
)

var (
	probeVirtualization = nativeVirtualizationCheck
	probeStatfs         = unix.Statfs
)

// Probe 在创建任何虚拟机之前检查运行条件。错误都属于 vm.ErrUnavailable，
// 调用方不得因此退回 local / Seatbelt 或裸执行。
func Probe(opts Options) error {
	opts = opts.withDefaults()
	if err := probeVirtualization(); err != nil {
		return fmt.Errorf("%w: applevm: virtualization unsupported: %v; sign the executable with the com.apple.security.virtualization entitlement", vm.ErrUnavailable, err)
	}
	if err := ValidateBoot(opts); err != nil {
		return err
	}
	if err := os.MkdirAll(opts.Root, 0o700); err != nil {
		return fmt.Errorf("%w: applevm: create sandbox root: %v", vm.ErrUnavailable, err)
	}
	var st unix.Statfs_t
	if err := probeStatfs(opts.Root, &st); err != nil {
		return fmt.Errorf("%w: applevm: check free disk: %v", vm.ErrUnavailable, err)
	}
	available := uint64(st.Bavail) * uint64(st.Bsize)
	required := uint64(opts.DiskMiB) << 20
	if available < required {
		return fmt.Errorf("%w: applevm: insufficient disk: need %d MiB, only %d MiB available", vm.ErrUnavailable, opts.DiskMiB, available>>20)
	}
	return nil
}

func isBootArtifactsMissing(err error) bool {
	return err != nil && strings.Contains(err.Error(), "boot artifacts missing:")
}

func isInsufficientDisk(err error) bool {
	return err != nil && strings.Contains(err.Error(), "insufficient disk:")
}

func isVirtualizationUnsupported(err error) bool {
	return err != nil && errors.Is(err, vm.ErrUnavailable) && strings.Contains(err.Error(), "virtualization unsupported:")
}
