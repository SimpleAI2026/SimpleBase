// 文件说明：mount.go — gosandbox/vm 中 Mount、ValidateMounts 等符号的实现
//
// 用法
//
//	type Mount struct{…}  // Mount 把宿主目录共享进沙盒
//	ValidateMounts(ms []Mount) error  // ValidateMounts 校验挂载列表（所有后端共用）
//	RejectMounts(ms []Mount) error  // RejectMounts 供不支持挂载的后端在非空时返回 ErrNotSupported
//
// 调用架构
//
//	[上游] gosandbox/vm/applevm, gosandbox/vm/local, gosandbox/vm/box, gosandbox/vm/fake
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/vm/mount.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库

package vm

import (
	"fmt"
	"path/filepath"
	"strings"
)

// MaxMounts 是单个沙盒允许的共享挂载条数上限。
const MaxMounts = 16

// Mount 把宿主目录共享进沙盒。首版只支持只读共享（ReadOnly 必须为 true）：
// 隔离边界是「写」，读可以复用宿主；读写共享会引入宿主侧一致性问题。
type Mount struct {
	// Host 是宿主绝对路径，必须是已存在的目录（存在性由后端在 Ensure 时检查）。
	Host string `json:"host"`
	// Guest 是沙盒内绝对路径。
	Guest string `json:"guest"`
	// ReadOnly 必须为 true。
	ReadOnly bool `json:"read_only"`
}

// ValidateMounts 校验挂载列表本身：路径绝对且规范、无 .. 逃逸、Guest 互不重叠、
// 只读、条数不超过 MaxMounts。不检查宿主路径是否存在。
func ValidateMounts(ms []Mount) error {
	if len(ms) > MaxMounts {
		return fmt.Errorf("%w: too many mounts (%d > %d)", ErrInvalid, len(ms), MaxMounts)
	}
	guests := make([]string, 0, len(ms))
	for i, m := range ms {
		if !m.ReadOnly {
			return fmt.Errorf("%w: mount %d: only read-only mounts are supported", ErrNotSupported, i)
		}
		for _, p := range []struct{ name, v string }{{"host", m.Host}, {"guest", m.Guest}} {
			if !filepath.IsAbs(p.v) {
				return fmt.Errorf("%w: mount %d: %s path must be absolute", ErrInvalid, i, p.name)
			}
			if hasDotDot(p.v) {
				return fmt.Errorf("%w: mount %d: %s path must not contain ..", ErrInvalid, i, p.name)
			}
		}
		g := filepath.Clean(m.Guest)
		if g == "/" {
			return fmt.Errorf("%w: mount %d: guest path must not be /", ErrInvalid, i)
		}
		for _, prev := range guests {
			if within(g, prev) || within(prev, g) {
				return fmt.Errorf("%w: mount %d: guest path %s overlaps %s", ErrInvalid, i, g, prev)
			}
		}
		guests = append(guests, g)
	}
	return nil
}

// Mounter 是可选能力：实现它且 ReadOnlyMounts() 返回 true 的驱动支持
// Spec.ReadOnlyMounts。未实现的驱动一律视为不支持（上层 capabilities 据此标注）。
type Mounter interface {
	ReadOnlyMounts() bool
}

// SupportsReadOnlyMounts 报告驱动是否支持只读共享挂载。
func SupportsReadOnlyMounts(d any) bool {
	m, ok := d.(Mounter)
	return ok && m.ReadOnlyMounts()
}

// RejectMounts 供不支持共享挂载的后端使用：非空即 ErrNotSupported，
// 避免「配了但没生效」。
func RejectMounts(ms []Mount) error {
	if len(ms) > 0 {
		return fmt.Errorf("%w: readonly mounts", ErrNotSupported)
	}
	return nil
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// within 报告 a 是否等于 b 或位于 b 之下（两者均已 Clean）。
func within(a, b string) bool {
	if a == b {
		return true
	}
	return strings.HasPrefix(a, strings.TrimSuffix(b, "/")+"/")
}
