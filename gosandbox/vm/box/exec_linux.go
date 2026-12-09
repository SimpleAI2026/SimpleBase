//go:build linux

// 文件说明：exec_linux.go — gosandbox/vm/box 的进程执行入口
//
// 用法
//
//	同包调用：resolveArgv() → contracts_linux_test.go, driver_test.go；vm.ResolveCwd() → driver_test.go
//	Exec / Start 复用 vm/internal/boxvm 的 ensure 与会话执行骨架。
//
// 调用架构
//
//	[上游] internal/app
//	[本文件] gosandbox/vm/box/exec_linux.go
//	[下游] gosandbox/vm/internal/boxvm, gosandbox/vm
//	[同包] capabilities.go, contracts_linux_test.go, diskuse_linux.go, driver_linux.go, driver_other.go 等 15 个
//	[关键引用] resolveArgv ← contracts_linux_test.go, driver_test.go；vm.ResolveCwd ← driver_test.go
//
// 主要符号
//
//	(d *Driver) Exec(ctx context.Context, t vm.Target, r vm.ExecSpec) (vm.ExecResult, error)
//	resolveArgv(shell, cmd string, args []string) ([]string, bool)
//	(d *Driver) Start(ctx context.Context, t vm.Target, r vm.StartSpec) (vm.Proc, error)
//	execError(op string, err error) error

package box

import (
	"context"
	"fmt"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm/internal/boxvm"
)

func execError(op string, _ error) error {
	return fmt.Errorf("%w: %s", vm.ErrBackend, op)
}

// Exec 在沙盒里执行一条命令。超时不是 error：TimedOut=true、ExitCode=-1。
func (d *Driver) Exec(ctx context.Context, t vm.Target, r vm.ExecSpec) (vm.ExecResult, error) {
	workdir := d.workdir(t)
	return boxvm.Exec(ctx, t, d.ensure, workdir, boxvm.CommandEnv(workdir, r.Env), d.opts.MaxOutputBytes, r, execError)
}

// resolveArgv 解析 Shell 或 Cmd+Args。
func resolveArgv(shell, cmd string, args []string) ([]string, bool) {
	return boxvm.ResolveArgv(shell, cmd, args)
}

// Start 在沙盒里启动一个保持句柄的进程。
func (d *Driver) Start(ctx context.Context, t vm.Target, r vm.StartSpec) (vm.Proc, error) {
	workdir := d.workdir(t)
	return boxvm.Start(ctx, t, d.ensure, workdir, boxvm.CommandEnv(workdir, r.Env), r, execError)
}
