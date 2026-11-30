//go:build darwin

// 文件说明：exec_darwin.go — applevm 的同步执行与交互进程适配
//
// 用法
//
//	Exec 和 Start 复用 box.Session 的 Start/Output/Exited 帧，不重写进程协议。

package applevm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"syscall"

	"github.com/linkxzhou/SimpleBase/gosandbox/box"
	"github.com/linkxzhou/SimpleBase/gosandbox/internal/executil"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

func (d *Driver) Exec(ctx context.Context, t vm.Target, r vm.ExecSpec) (vm.ExecResult, error) {
	s, err := d.ensure(ctx, t)
	if err != nil {
		return vm.ExecResult{}, err
	}
	argv, ok := resolveArgv(r.Shell, r.Cmd, r.Args)
	if !ok {
		return vm.ExecResult{Stderr: []byte(r.Cmd + ": command not found\n"), ExitCode: 127}, nil
	}
	cwd, err := resolveCwd(d.workdir(t), r.Cwd)
	if err != nil {
		return vm.ExecResult{Stderr: []byte("sandbox: " + err.Error() + "\n"), ExitCode: 1}, nil
	}
	runCtx := ctx
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	h, err := s.Exec(runCtx, box.ExecRequest{Argv: argv, Env: d.commandEnv(d.workdir(t), r.Env), Cwd: cwd})
	if err != nil {
		if ctx.Err() != nil {
			return vm.ExecResult{}, ctx.Err()
		}
		return vm.ExecResult{}, fmt.Errorf("%w: exec: %v", vm.ErrBackend, err)
	}
	out := executil.NewCappedBuffer(d.opts.MaxOutputBytes)
	_, _ = io.Copy(out, h.Output())
	ex := h.Wait()
	_ = h.Close()
	res := vm.ExecResult{Stdout: out.Bytes(), ExitCode: int(ex.Code)}
	if ex.Signaled {
		res.ExitCode = 128 + int(ex.Signal)
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		res.TimedOut, res.ExitCode = true, -1
	}
	return res, nil
}

func (d *Driver) Start(ctx context.Context, t vm.Target, r vm.StartSpec) (vm.Proc, error) {
	s, err := d.ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	argv, ok := resolveArgv(r.Shell, r.Cmd, r.Args)
	if !ok {
		argv = []string{"/bin/sh", "-i"}
	}
	cwd, err := resolveCwd(d.workdir(t), r.Cwd)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", vm.ErrBackend, err)
	}
	env := d.commandEnv(d.workdir(t), r.Env)
	req := box.ExecRequest{Argv: argv, Env: env, Cwd: cwd, Stdin: true}
	if r.PTY != nil {
		req.TTY, req.Rows, req.Cols = true, r.PTY.Rows, r.PTY.Cols
		if !executil.HasEnv(env, "TERM") {
			req.Env = append(env, "TERM=xterm-256color")
		}
	}
	h, err := s.Exec(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%w: start: %v", vm.ErrBackend, err)
	}
	return &procAdapter{h: h}, nil
}

type procAdapter struct{ h *box.Handle }

func (a *procAdapter) PID() int              { return 0 }
func (a *procAdapter) Stdin() io.WriteCloser { return a.h }
func (a *procAdapter) Output() io.Reader     { return a.h.Output() }
func (a *procAdapter) Done() <-chan struct{} { return a.h.Done() }
func (a *procAdapter) Close() error          { return a.h.Close() }
func (a *procAdapter) Resize(s vm.PTYSize) error {
	return a.h.Resize(s.Rows, s.Cols)
}
func (a *procAdapter) Signal(sig syscall.Signal) error { return a.h.Signal(int32(sig)) }
func (a *procAdapter) Wait() vm.ProcExit {
	ex := a.h.Wait()
	return vm.ProcExit{ExitCode: int(ex.Code), Signaled: ex.Signaled}
}

var _ vm.Interactive = (*Driver)(nil)
