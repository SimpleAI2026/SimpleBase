// 文件说明：exec.go — vm/box 与 vm/applevm 共用的 box.Session 进程执行骨架
//
// 用法
//
//	Exec / Start 统一处理 ensure 与执行；ErrorWrapper 保留各后端既有错误文本。
//	ResolveArgv 解析 Shell 或 Cmd+Args；Proc 把 box.Handle 适配为 vm.Proc。
//
// 调用架构
//
//	[上游] gosandbox/vm/box, gosandbox/vm/applevm
//	[下游] gosandbox/box, gosandbox/internal/executil, gosandbox/vm
//
// 主要符号
//
//	Exec、Start、ResolveArgv、CommandEnv、EnsureFunc、ErrorWrapper、Proc

package boxvm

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

// ErrorWrapper 保留不同后端对底层错误的脱敏策略。
type ErrorWrapper func(op string, err error) error

// EnsureFunc 获取或启动目标沙盒的会话。
type EnsureFunc func(context.Context, vm.Target) (*box.Session, error)

// ResolveArgv 解析 Shell 或 Cmd+Args。
func ResolveArgv(shell, cmd string, args []string) ([]string, bool) {
	if shell != "" {
		return []string{"/bin/sh", "-c", shell}, true
	}
	return append([]string{cmd}, args...), cmd != ""
}

// CommandEnv 是沙盒内命令的最小环境加调用方追加值。
func CommandEnv(workdir string, extra map[string]string) []string {
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + workdir,
		"TMPDIR=/tmp",
		"LANG=C.UTF-8",
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

// Exec 获取或启动会话后执行一条命令。超时不是 error：TimedOut=true、ExitCode=-1。
func Exec(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir string, env []string, maxOutput int, r vm.ExecSpec, wrap ErrorWrapper) (vm.ExecResult, error) {
	s, err := ensure(ctx, t)
	if err != nil {
		return vm.ExecResult{}, err
	}
	argv, ok := ResolveArgv(r.Shell, r.Cmd, r.Args)
	if !ok {
		return vm.ExecResult{Stderr: []byte(r.Cmd + ": command not found\n"), ExitCode: 127}, nil
	}
	cwd, err := vm.ResolveCwd(workdir, r.Cwd)
	if err != nil {
		return vm.ExecResult{Stderr: []byte("sandbox: " + err.Error() + "\n"), ExitCode: 1}, nil
	}

	runCtx := ctx
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	h, err := s.Exec(runCtx, box.ExecRequest{Argv: argv, Env: env, Cwd: cwd})
	if err != nil {
		if ctx.Err() != nil {
			return vm.ExecResult{}, ctx.Err()
		}
		return vm.ExecResult{}, wrap("exec", err)
	}

	// 输出上限：超限部分丢弃但仍读完，避免 agent 的输出泵被卡住。
	out := executil.NewCappedBuffer(maxOutput)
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

// Start 获取或启动会话后启动一个保持句柄的进程。
func Start(ctx context.Context, t vm.Target, ensure EnsureFunc, workdir string, env []string, r vm.StartSpec, wrap ErrorWrapper) (vm.Proc, error) {
	s, err := ensure(ctx, t)
	if err != nil {
		return nil, err
	}
	argv, ok := ResolveArgv(r.Shell, r.Cmd, r.Args)
	if !ok {
		argv = []string{"/bin/sh", "-i"}
	}
	cwd, err := vm.ResolveCwd(workdir, r.Cwd)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", vm.ErrBackend, err)
	}
	req := box.ExecRequest{Argv: argv, Env: env, Cwd: cwd, Stdin: true}
	if r.PTY != nil {
		req.TTY, req.Rows, req.Cols = true, r.PTY.Rows, r.PTY.Cols
		if !executil.HasEnv(env, "TERM") {
			req.Env = append(env, "TERM=xterm-256color")
		}
	}
	h, err := s.Exec(ctx, req)
	if err != nil {
		return nil, wrap("start", err)
	}
	return &Proc{h: h}, nil
}

// Proc 把 box.Handle 适配为 vm.Proc。
type Proc struct{ h *box.Handle }

func (p *Proc) PID() int              { return 0 } // agent 里的 pid，宿主看不到
func (p *Proc) Stdin() io.WriteCloser { return p.h }
func (p *Proc) Output() io.Reader     { return p.h.Output() }
func (p *Proc) Done() <-chan struct{} { return p.h.Done() }
func (p *Proc) Close() error          { return p.h.Close() }
func (p *Proc) Resize(s vm.PTYSize) error {
	return p.h.Resize(s.Rows, s.Cols)
}
func (p *Proc) Signal(sig syscall.Signal) error { return p.h.Signal(int32(sig)) }
func (p *Proc) Wait() vm.ProcExit {
	ex := p.h.Wait()
	return vm.ProcExit{ExitCode: int(ex.Code), Signaled: ex.Signaled}
}
