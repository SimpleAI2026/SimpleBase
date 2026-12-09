//go:build darwin

// 文件说明：exec_darwin.go — applevm 的同步执行与交互进程入口
//
// 用法
//
//	Exec 和 Start 复用 vm/internal/boxvm 的 box.Session 执行骨架，不重写进程协议。

package applevm

import (
	"context"
	"fmt"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm/internal/boxvm"
)

func execError(op string, err error) error {
	return fmt.Errorf("%w: %s: %v", vm.ErrBackend, op, err)
}

func (d *Driver) Exec(ctx context.Context, t vm.Target, r vm.ExecSpec) (vm.ExecResult, error) {
	workdir := d.workdir(t)
	return boxvm.Exec(ctx, t, d.ensure, workdir, boxvm.CommandEnv(workdir, r.Env), d.opts.MaxOutputBytes, r, execError)
}

func (d *Driver) Start(ctx context.Context, t vm.Target, r vm.StartSpec) (vm.Proc, error) {
	workdir := d.workdir(t)
	return boxvm.Start(ctx, t, d.ensure, workdir, boxvm.CommandEnv(workdir, r.Env), r, execError)
}

var _ vm.Interactive = (*Driver)(nil)
