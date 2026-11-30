//go:build darwin

// 文件说明：driver_darwin.go — applevm 的 vm.Driver 生命周期与控制会话
//
// 用法
//
//	d, err := New(ctx, opts)  // 先 Probe，再按需为每个 Target 启动虚拟机
//	Ensure 等待 guest agent 经 vsock 回连，并用 box.Attach 建立既有帧会话。
//
// 调用架构
//
//	[上游] internal/app、internal/sandbox
//	         │
//	         ▼
//	[本文件] Root/<name>/disk.img 与 Session 生命周期
//	         │
//	         ▼
//	[下游] vmm_darwin.go、gosandbox/box、gosandbox/vm

package applevm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linkxzhou/SimpleBase/gosandbox/box"
	"github.com/linkxzhou/SimpleBase/gosandbox/internal/fsx"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

type machine interface {
	WaitAgent(context.Context) (net.Conn, error)
	Stop() error
	Running() bool
	Close()
}

var startMachine = func(opts Options, disk, console, cmdline string, mounts []GuestMount) (machine, error) {
	return startVirtualMachine(opts, disk, console, cmdline, mounts)
}

// Driver 每个沙盒对应一台虚拟机、一条 agent 控制会话与一个稀疏可写盘。
type Driver struct {
	opts Options

	mu       sync.Mutex
	machines map[string]machine
	sessions map[string]*box.Session
	locks    map[string]*sync.Mutex
}

func New(_ context.Context, opts Options) (*Driver, error) {
	opts = opts.withDefaults()
	if err := Probe(opts); err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(opts.Root); err == nil {
		opts.Root = real
	}
	return &Driver{opts: opts, machines: map[string]machine{}, sessions: map[string]*box.Session{}, locks: map[string]*sync.Mutex{}}, nil
}

func (d *Driver) lock(name string) *sync.Mutex {
	d.mu.Lock()
	defer d.mu.Unlock()
	l := d.locks[name]
	if l == nil {
		l = &sync.Mutex{}
		d.locks[name] = l
	}
	return l
}

func (d *Driver) dir(name string) (string, error) {
	if name == "" || filepath.Clean(name) != name || filepath.Base(name) != name || name == "." {
		return "", fmt.Errorf("%w: invalid sandbox name", vm.ErrInvalid)
	}
	return filepath.Join(d.opts.Root, name), nil
}

func (d *Driver) workdir(t vm.Target) string {
	if t.Spec.Workdir != "" {
		return filepath.Clean(t.Spec.Workdir)
	}
	return d.opts.Workdir
}

func (d *Driver) liveSession(name string) *box.Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.sessions[name]
	if s == nil {
		return nil
	}
	select {
	case <-s.Done():
		delete(d.sessions, name)
		return nil
	default:
		return s
	}
}

func (d *Driver) Ensure(ctx context.Context, t vm.Target) error {
	_, err := d.ensure(ctx, t)
	return err
}

func (d *Driver) ensure(ctx context.Context, t vm.Target) (*box.Session, error) {
	if s := d.liveSession(t.Name); s != nil {
		return s, nil
	}
	l := d.lock(t.Name)
	l.Lock()
	defer l.Unlock()
	if s := d.liveSession(t.Name); s != nil {
		return s, nil
	}
	if t.Spec.Network != "" && t.Spec.Network != "none" {
		return nil, fmt.Errorf("%w: applevm has no outbound network device", vm.ErrNotSupported)
	}
	if t.Spec.Image != "" && t.Spec.Image != "host" {
		return nil, fmt.Errorf("%w: applevm uses the configured rootfs instead of container images", vm.ErrNotSupported)
	}
	mounts, err := GuestMounts(t.Spec.ReadOnlyMounts)
	if err != nil {
		return nil, err
	}
	for _, m := range mounts {
		fi, statErr := os.Stat(m.Host)
		if statErr != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%w: readonly mount host %s is not an existing directory", vm.ErrInvalid, m.Host)
		}
	}
	workdir := d.workdir(t)
	if _, err := vm.CleanPath(workdir, workdir, true); err != nil {
		return nil, err
	}
	opts := d.opts.withDefaults()
	opts.Workdir = workdir
	if t.Spec.CPUs > 0 {
		opts.CPUs = t.Spec.CPUs
	}
	if t.Spec.MemoryMiB > 0 {
		opts.MemoryMiB = t.Spec.MemoryMiB
	}
	if opts.CPUs < 1 || opts.CPUs > 16 || opts.MemoryMiB < 512 || opts.MemoryMiB > 65536 {
		return nil, fmt.Errorf("%w: applevm sandbox resources are outside the supported range", vm.ErrInvalid)
	}
	root, err := d.dir(t.Name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("%w: create sandbox root: %v", vm.ErrBackend, err)
	}
	disk := filepath.Join(root, "disk.img")
	if err := ensureSparseDisk(disk, int64(opts.DiskMiB)<<20); err != nil {
		return nil, fmt.Errorf("%w: create writable disk: %v", vm.ErrBackend, err)
	}
	m, err := startMachine(opts, disk, filepath.Join(root, "console.log"), BuildCmdline(opts, mounts), mounts)
	if err != nil {
		return nil, fmt.Errorf("%w: start applevm: %v", vm.ErrBackend, err)
	}
	conn, err := m.WaitAgent(ctx)
	if err != nil {
		_ = m.Stop()
		m.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: wait for guest agent: %v", vm.ErrBackend, err)
	}
	s, err := box.Attach(ctx, box.Config{
		Name: t.Name, Root: root, Workspace: workdir, LogDir: filepath.Join(root, "logs"),
		Log: func(level, msg string, kv ...any) {
			if d.opts.Log != nil {
				d.opts.Log(level, msg, kv...)
			}
		},
	}, conn)
	if err != nil {
		_ = conn.Close()
		_ = m.Stop()
		m.Close()
		return nil, fmt.Errorf("%w: attach guest agent: %v", vm.ErrBackend, err)
	}
	d.mu.Lock()
	d.machines[t.Name] = m
	d.sessions[t.Name] = s
	d.mu.Unlock()
	_ = os.Remove(filepath.Join(root, "stopped"))
	return s, nil
}

func ensureSparseDisk(path string, size int64) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() == 0 {
		return f.Truncate(size)
	}
	return nil
}

func (d *Driver) Status(_ context.Context, name string) (string, error) {
	root, err := d.dir(name)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(root, "disk.img")); errors.Is(err, os.ErrNotExist) {
		return vm.VMAbsent, nil
	} else if err != nil {
		return "", fmt.Errorf("%w: status: %v", vm.ErrBackend, err)
	}
	d.mu.Lock()
	m := d.machines[name]
	d.mu.Unlock()
	if d.liveSession(name) != nil || (m != nil && m.Running()) {
		return vm.VMRunning, nil
	}
	return vm.VMStopped, nil
}

func (d *Driver) Stop(_ context.Context, name string) error {
	root, err := d.dir(name)
	if err != nil {
		return err
	}
	l := d.lock(name)
	l.Lock()
	defer l.Unlock()
	d.mu.Lock()
	s, m := d.sessions[name], d.machines[name]
	delete(d.sessions, name)
	delete(d.machines, name)
	d.mu.Unlock()
	var errs []error
	if s != nil {
		if err := s.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if m != nil {
		if err := m.Stop(); err != nil {
			errs = append(errs, err)
		}
		m.Close()
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.WriteFile(filepath.Join(root, "stopped"), nil, 0o600); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: stop: %v", vm.ErrBackend, errors.Join(errs...))
	}
	return nil
}

func (d *Driver) Remove(ctx context.Context, name string) error {
	if err := d.Stop(ctx, name); err != nil {
		return err
	}
	root, err := d.dir(name)
	if err != nil {
		return err
	}
	if err := fsx.RemoveAll(root); err != nil {
		return fmt.Errorf("%w: remove: %v", vm.ErrBackend, err)
	}
	d.mu.Lock()
	delete(d.locks, name)
	d.mu.Unlock()
	return nil
}

func (d *Driver) commandEnv(workdir string, extra map[string]string) []string {
	env := []string{"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + workdir, "TMPDIR=/tmp", "LANG=C.UTF-8"}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func resolveArgv(shell, cmd string, args []string) ([]string, bool) {
	if shell != "" {
		return []string{"/bin/sh", "-c", shell}, true
	}
	return append([]string{cmd}, args...), cmd != ""
}

func resolveCwd(workdir, cwd string) (string, error) {
	if cwd == "" {
		return workdir, nil
	}
	return vm.CleanPath(workdir, cwd, true)
}

func isNotExist(err error) bool {
	return errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "no such file")
}

var (
	_ vm.Driver  = (*Driver)(nil)
	_ vm.Mounter = (*Driver)(nil)
)
