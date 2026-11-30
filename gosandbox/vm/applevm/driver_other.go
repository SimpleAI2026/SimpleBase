//go:build !darwin

// 文件说明：driver_other.go — applevm 在非 macOS 平台上的 fail-closed 桩
//
// 用法
//
//	New(ctx, opts) 始终返回 vm.ErrUnavailable；不会退回其它后端。

package applevm

import (
	"context"
	"fmt"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

// Driver 只用于让非 Darwin 构建仍能检查 vm.Driver 契约。
type Driver struct{}

func New(context.Context, Options) (*Driver, error) {
	return nil, fmt.Errorf("%w: applevm requires darwin/arm64", vm.ErrUnavailable)
}

func unavailable() error { return fmt.Errorf("%w: applevm requires darwin/arm64", vm.ErrUnavailable) }

func (*Driver) Ensure(context.Context, vm.Target) error { return unavailable() }
func (*Driver) Exec(context.Context, vm.Target, vm.ExecSpec) (vm.ExecResult, error) {
	return vm.ExecResult{}, unavailable()
}
func (*Driver) ReadFile(context.Context, vm.Target, string) ([]byte, error) {
	return nil, unavailable()
}
func (*Driver) WriteFile(context.Context, vm.Target, string, []byte) error { return unavailable() }
func (*Driver) RemoveFile(context.Context, vm.Target, string) error        { return unavailable() }
func (*Driver) ListDir(context.Context, vm.Target, string) ([]vm.FileEntry, error) {
	return nil, unavailable()
}
func (*Driver) Status(context.Context, string) (string, error) { return vm.VMAbsent, unavailable() }
func (*Driver) Stop(context.Context, string) error             { return unavailable() }
func (*Driver) Remove(context.Context, string) error           { return unavailable() }

var _ vm.Driver = (*Driver)(nil)
