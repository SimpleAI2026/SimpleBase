// 文件说明：validate_applevm.go — internal/config 中 validateAppleVM 的实现
//
// 用法
//
//	validateAppleVM(s SandboxConfig) []error  // 校验 sandbox.backend=applevm 的平台与引导产物
//
// 调用架构
//
//	[上游] validate.go（validateSandbox）
//	         │
//	         ▼
//	[本文件] internal/config/validate_applevm.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// appleVMPlatform 是 applevm 后端唯一支持的平台；测试可覆盖。
var appleVMPlatform = func() (goos, goarch string) { return runtime.GOOS, runtime.GOARCH }

// validateAppleVM 校验平台、产物路径与规格范围。产物缺失在启动期就报错，
// 不等到第一次创建沙盒才发现（spec：服务不进入就绪状态）。
func validateAppleVM(s SandboxConfig) []error {
	var errs []error
	if goos, goarch := appleVMPlatform(); goos != "darwin" || goarch != "arm64" {
		errs = append(errs, fmt.Errorf("sandbox.backend=applevm requires darwin/arm64 (got %s/%s)", goos, goarch))
	}
	a := s.AppleVM
	var missing []string
	for _, p := range []struct{ key, v string }{
		{"sandbox.applevm.kernel", a.Kernel},
		{"sandbox.applevm.initrd", a.Initrd},
		{"sandbox.applevm.rootfs", a.Rootfs},
	} {
		switch {
		case p.v == "":
			errs = append(errs, fmt.Errorf("%s is required for sandbox.backend=applevm", p.key))
		case !filepath.IsAbs(p.v):
			errs = append(errs, fmt.Errorf("%s must be an absolute path", p.key))
		default:
			if fi, err := os.Stat(p.v); err != nil || fi.IsDir() {
				missing = append(missing, p.key+"="+p.v)
			}
		}
	}
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("sandbox.applevm boot artifacts missing: %v", missing))
	}
	if a.CPUs != 0 && (a.CPUs < 1 || a.CPUs > 16) {
		errs = append(errs, fmt.Errorf("sandbox.applevm.cpus must be 1-16 (got %d)", a.CPUs))
	}
	if a.MemoryMiB != 0 && (a.MemoryMiB < 512 || a.MemoryMiB > 65536) {
		errs = append(errs, fmt.Errorf("sandbox.applevm.memory_mib must be 512-65536 (got %d)", a.MemoryMiB))
	}
	if a.DiskMiB != 0 && (a.DiskMiB < 512 || a.DiskMiB > 262144) {
		errs = append(errs, fmt.Errorf("sandbox.applevm.disk_mib must be 512-262144 (got %d)", a.DiskMiB))
	}
	if s.Root != "" && !filepath.IsAbs(s.Root) {
		errs = append(errs, errors.New("sandbox.root must be an absolute path"))
	}
	return errs
}
