// 文件说明：fold.go — 沙盒逻辑路径与文件不存在判定的共用实现
//
// 用法
//
//	vm.ResolveCwd(workdir, cwd string) (string, error)  // 空 cwd 取 workdir，否则限定在 workdir 之内
//	vm.IsNotExist(err error) bool                       // 跨平台 mapping：os.ErrNotExist 或 "no such file"
//
// 调用架构
//
//	[上游] gosandbox/vm/box, gosandbox/vm/applevm
//	         │ 调用本包导出 API
//	         ▼
//	[本文件] gosandbox/vm/fold.go
//	         │ 依赖
//	         ▼
//	[下游] 仅标准库

package vm

import (
	"errors"
	"os"
	"strings"
)

// ResolveCwd 把请求里的 cwd 映射成沙盒内的逻辑路径：空值取 workdir，否则必须落在 workdir 之内。
// 各 VM 后端（宿主容器 / Apple VM）共用这一条规则，避免三份实现漂移。
func ResolveCwd(workdir, cwd string) (string, error) {
	if cwd == "" {
		return workdir, nil
	}
	return CleanPath(workdir, cwd, true)
}

// IsNotExist 判断错误是否表示「文件不存在」。Linux 与 darwin 的 os.Root 报错文本不同，
// 这里统一两种形态，调用方不必各自写 strings.Contains。
func IsNotExist(err error) bool {
	return errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "no such file")
}
