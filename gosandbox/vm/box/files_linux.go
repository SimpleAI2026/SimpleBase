//go:build linux

// 文件说明：files_linux.go — gosandbox/vm/box 的 guest 文件操作入口
//
// 用法
//
//	共用实现：vm/internal/boxvm；路径校验先于 ensure，错误映射仍使用 vm 包统一规则。
//
// 调用架构
//
//	[上游] internal/app
//	[本文件] gosandbox/vm/box/files_linux.go
//	[下游] gosandbox/vm/internal/boxvm, gosandbox/vm
//	[同包] capabilities.go, contracts_linux_test.go, diskuse_linux.go, driver_linux.go, driver_other.go 等 15 个
//
// 主要符号
//
//	(d *Driver) ReadFile(ctx context.Context, t vm.Target, p string) ([]byte, error)
//	(d *Driver) WriteFile(ctx context.Context, t vm.Target, p string, data []byte) error
//	(d *Driver) RemoveFile(ctx context.Context, t vm.Target, p string) error
//	(d *Driver) ListDir(ctx context.Context, t vm.Target, p string) ([]vm.FileEntry, error)

package box

import (
	"context"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm/internal/boxvm"
)

// ReadFile 读沙盒内的文件。
func (d *Driver) ReadFile(ctx context.Context, t vm.Target, p string) ([]byte, error) {
	return boxvm.ReadFile(ctx, t, d.ensure, d.workdir(t), p, d.opts.MaxFileBytes, execError)
}

// WriteFile 写沙盒内的文件。
func (d *Driver) WriteFile(ctx context.Context, t vm.Target, p string, data []byte) error {
	return boxvm.WriteFile(ctx, t, d.ensure, d.workdir(t), p, data, execError)
}

// RemoveFile 删除文件；不存在视为成功。
func (d *Driver) RemoveFile(ctx context.Context, t vm.Target, p string) error {
	return boxvm.RemoveFile(ctx, t, d.ensure, d.workdir(t), p, execError)
}

// ListDir 列一层目录。
func (d *Driver) ListDir(ctx context.Context, t vm.Target, p string) ([]vm.FileEntry, error) {
	return boxvm.ListDir(ctx, t, d.ensure, d.workdir(t), p, execError)
}
