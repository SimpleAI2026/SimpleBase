//go:build darwin

package applevm

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/linkxzhou/SimpleBase/gosandbox/agent"
	"github.com/linkxzhou/SimpleBase/gosandbox/box"
	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

type fakeMachine struct {
	once    sync.Once
	host    net.Conn
	peer    net.Conn
	running atomic.Bool
}

func newFakeMachine() *fakeMachine {
	m := &fakeMachine{}
	m.host, m.peer = net.Pipe()
	m.running.Store(true)
	return m
}

func (m *fakeMachine) WaitAgent(context.Context) (net.Conn, error) {
	go func() { _ = agent.Serve(m.peer, m.peer, io.Discard) }()
	return m.host, nil
}
func (m *fakeMachine) Stop() error { m.running.Store(false); return nil }
func (m *fakeMachine) Running() bool {
	return m.running.Load()
}
func (m *fakeMachine) Close() {
	m.once.Do(func() { _ = m.peer.Close() })
}

func testDriver(t *testing.T) (*Driver, *vm.Target) {
	t.Helper()
	oldStart := startMachine
	t.Cleanup(func() { startMachine = oldStart })
	startMachine = func(Options, string, string, string, []GuestMount) (machine, error) {
		return newFakeMachine(), nil
	}
	workdir := t.TempDir()
	d := &Driver{
		opts:     Options{Root: filepath.Join(t.TempDir(), "vms"), Workdir: workdir, DiskMiB: 512, MaxFileBytes: 1 << 20},
		machines: map[string]machine{}, sessions: map[string]*box.Session{}, locks: map[string]*sync.Mutex{},
	}
	target := &vm.Target{Name: "vm1", Spec: vm.Spec{Workdir: workdir}}
	return d, target
}

func TestDriverLifecycleAndOperations(t *testing.T) {
	d, target := testDriver(t)
	ctx := context.Background()
	if err := d.Ensure(ctx, *target); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(d.opts.Root, target.Name, "disk.img"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() != 512<<20 {
		t.Fatalf("disk size=%d", st.Size())
	}
	res, err := d.Exec(ctx, *target, vm.ExecSpec{Shell: "printf applevm-ok"})
	if err != nil || res.ExitCode != 0 || string(res.Stdout) != "applevm-ok" {
		t.Fatalf("exec: %+v %v", res, err)
	}
	file := filepath.Join(target.Spec.Workdir, "hello.txt")
	proc, err := d.Start(ctx, *target, vm.StartSpec{Shell: "read value; printf 'got:%s' \"$value\""})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = proc.Stdin().Write([]byte("interactive\n"))
	output, err := io.ReadAll(proc.Output())
	exit := proc.Wait()
	if err != nil || string(output) != "got:interactive" || exit.ExitCode != 0 || exit.Signaled {
		t.Fatalf("interactive: %q %+v %v", output, exit, err)
	}
	_ = proc.Close()
	tty, err := d.Start(ctx, *target, vm.StartSpec{Cmd: "/bin/sh", Args: []string{"-c", "stty size"}, PTY: &vm.PTYSize{Cols: 120, Rows: 40}})
	if err != nil {
		t.Fatal(err)
	}
	ttyOutput, err := io.ReadAll(tty.Output())
	ttyExit := tty.Wait()
	if err != nil || strings.TrimSpace(string(ttyOutput)) != "40 120" || ttyExit.ExitCode != 0 {
		t.Fatalf("pty: %q %+v %v", ttyOutput, ttyExit, err)
	}
	_ = tty.Close()
	if err := d.WriteFile(ctx, *target, file, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	data, err := d.ReadFile(ctx, *target, file)
	if err != nil || string(data) != "hello" {
		t.Fatalf("read: %q %v", data, err)
	}
	entries, err := d.ListDir(ctx, *target, "")
	if err != nil || len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("list: %+v %v", entries, err)
	}
	logs, err := d.Logs(ctx, target.Name, vm.LogQuery{})
	if err != nil || len(logs) == 0 {
		t.Fatalf("logs: %+v %v", logs, err)
	}
	if status, err := d.Status(ctx, target.Name); err != nil || status != vm.VMRunning {
		t.Fatalf("running: %q %v", status, err)
	}
	if _, err := d.Metrics(ctx, target.Name); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveFile(ctx, *target, file); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReadFile(ctx, *target, file); !errors.Is(err, vm.ErrFileNotFound) {
		t.Fatalf("removed file: %v", err)
	}
	if err := d.Stop(ctx, target.Name); err != nil {
		t.Fatal(err)
	}
	if status, _ := d.Status(ctx, target.Name); status != vm.VMStopped {
		t.Fatalf("stopped: %q", status)
	}
	if err := d.Remove(ctx, target.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.opts.Root, target.Name, "disk.img")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disk remains: %v", err)
	}
}

func TestDriverDialPortHalfClose(t *testing.T) {
	d, target := testDriver(t)
	ctx := context.Background()
	if err := d.Ensure(ctx, *target); err != nil {
		t.Fatal(err)
	}
	defer d.Remove(ctx, target.Name)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		data, _ := io.ReadAll(conn)
		_, _ = conn.Write([]byte(strings.ToUpper(string(data))))
	}()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	conn, err := d.DialPort(ctx, target.Name, port)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("half-close")); err != nil {
		t.Fatal(err)
	}
	if err := conn.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(conn)
	if err != nil || string(data) != "HALF-CLOSE" {
		t.Fatalf("response=%q err=%v", data, err)
	}
	_ = conn.Close()
}

func TestDriverCapabilitiesAndMountChecks(t *testing.T) {
	d, target := testDriver(t)
	if !vm.SupportsReadOnlyMounts(d) {
		t.Fatal("readonly mounts must be advertised")
	}
	if _, ok := any(d).(vm.Watcher); ok {
		t.Fatal("watcher must not be advertised")
	}
	if _, ok := any(d).(vm.Pauser); ok {
		t.Fatal("pauser must not be advertised")
	}
	if _, ok := any(d).(vm.Snapshotter); ok {
		t.Fatal("snapshotter must not be advertised")
	}
	bad := *target
	bad.Spec.ReadOnlyMounts = []vm.Mount{{Host: t.TempDir(), Guest: "/opt/repo", ReadOnly: true}}
	if err := d.Ensure(context.Background(), bad); !errors.Is(err, vm.ErrInvalid) {
		t.Fatalf("guest outside /mnt: %v", err)
	}
}
