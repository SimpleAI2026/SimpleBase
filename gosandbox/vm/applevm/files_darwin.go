//go:build darwin

// 文件说明：files_darwin.go — applevm 的 guest 文件操作入口
//
// 用法
//
//	ReadFile / WriteFile / RemoveFile / ListDir 复用 vm/internal/boxvm 的 agent/fs.go 帧调用骨架。

package applevm

import (
	"context"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm/internal/boxvm"
)

func (d *Driver) ReadFile(ctx context.Context, t vm.Target, p string) ([]byte, error) {
	return boxvm.ReadFile(ctx, t, d.ensure, d.workdir(t), p, d.opts.MaxFileBytes, execError)
}

func (d *Driver) WriteFile(ctx context.Context, t vm.Target, p string, data []byte) error {
	return boxvm.WriteFile(ctx, t, d.ensure, d.workdir(t), p, data, execError)
}

func (d *Driver) RemoveFile(ctx context.Context, t vm.Target, p string) error {
	return boxvm.RemoveFile(ctx, t, d.ensure, d.workdir(t), p, execError)
}

func (d *Driver) ListDir(ctx context.Context, t vm.Target, p string) ([]vm.FileEntry, error) {
	return boxvm.ListDir(ctx, t, d.ensure, d.workdir(t), p, execError)
}
