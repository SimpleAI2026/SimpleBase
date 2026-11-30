//go:build darwin

// 文件说明：vmm_darwin.go — Virtualization.framework 的 Go 侧句柄与 vsock 连接
//
// 用法
//
//	startVirtualMachine 启动虚拟机；nextEvent 等待 guest agent 回连或虚拟机停止。
//	所有 Objective-C 调用在 vmm_darwin.m 的单一串行队列上执行。
//
// 调用架构
//
//	[上游] driver_darwin.go、probe_darwin.go
//	         │
//	         ▼
//	[本文件] Go net.Conn / context 适配
//	         │
//	         ▼
//	[下游] vmm_darwin.m（Virtualization.framework / Security.framework）

package applevm

/*
#cgo CFLAGS: -fblocks
#cgo LDFLAGS: -framework Foundation -framework Virtualization -framework Security -framework CoreFoundation
#include <stdlib.h>
#include "vmm_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"
)

type virtualMachine struct {
	ptr       *C.sbvm
	closeOnce sync.Once
}

type virtualMachineEvent struct {
	kind       int
	fd         int
	connection unsafe.Pointer
	err        error
}

func nativeVirtualizationCheck() error {
	var detail *C.char
	if C.sbvm_check_virtualization(&detail) == 0 {
		return nil
	}
	return errors.New(takeCString(detail))
}

func startVirtualMachine(opts Options, disk, console, cmdline string, mounts []GuestMount) (*virtualMachine, error) {
	cfg := C.sbvm_config{
		cpus:         C.int(opts.CPUs),
		memory_bytes: C.uint64_t(opts.MemoryMiB) << 20,
		agent_port:   C.uint32_t(AgentPort),
		rosetta:      0,
	}
	if opts.Rosetta {
		cfg.rosetta = 1
	}
	strings := []*C.char{
		C.CString(opts.Kernel), C.CString(opts.Initrd), C.CString(opts.Rootfs),
		C.CString(disk), C.CString(cmdline), C.CString(console),
	}
	defer func() {
		for _, s := range strings {
			C.free(unsafe.Pointer(s))
		}
	}()
	cfg.kernel = strings[0]
	cfg.initrd = strings[1]
	cfg.rootfs = strings[2]
	cfg.disk = strings[3]
	cfg.cmdline = strings[4]
	cfg.console = strings[5]

	var shareMem unsafe.Pointer
	if len(mounts) > 0 {
		shareMem = C.malloc(C.size_t(len(mounts)) * C.size_t(unsafe.Sizeof(C.sbvm_share{})))
		if shareMem == nil {
			return nil, errors.New("applevm: allocate share configuration")
		}
		defer C.free(shareMem)
		shares := unsafe.Slice((*C.sbvm_share)(shareMem), len(mounts))
		for i, m := range mounts {
			tag, path := C.CString(m.Tag), C.CString(m.Host)
			strings = append(strings, tag, path)
			shares[i] = C.sbvm_share{tag: tag, path: path}
		}
		cfg.shares = (*C.sbvm_share)(shareMem)
		cfg.share_count = C.int(len(mounts))
	}
	var detail *C.char
	ptr := C.sbvm_start(&cfg, &detail)
	if ptr == nil {
		return nil, errors.New(takeCString(detail))
	}
	return &virtualMachine{ptr: ptr}, nil
}

func (v *virtualMachine) nextEvent(ctx context.Context) (virtualMachineEvent, error) {
	for {
		if err := ctx.Err(); err != nil {
			return virtualMachineEvent{}, err
		}
		var event C.sbvm_event
		if C.sbvm_next_event(v.ptr, 250, &event) == 0 {
			continue
		}
		out := virtualMachineEvent{kind: int(event.kind), fd: int(event.fd), connection: event.connection}
		if event.error != nil {
			out.err = errors.New(C.GoString(event.error))
		}
		C.sbvm_event_dispose(&event)
		return out, nil
	}
}

func (v *virtualMachine) WaitAgent(ctx context.Context) (net.Conn, error) {
	for {
		event, err := v.nextEvent(ctx)
		if err != nil {
			return nil, err
		}
		switch event.kind {
		case C.SBVM_EVENT_CONNECTED:
			conn := v.connection(event)
			if conn == nil {
				return nil, errors.New("applevm: guest connected without a socket")
			}
			return conn, nil
		case C.SBVM_EVENT_STOPPED:
			if event.err != nil {
				return nil, fmt.Errorf("applevm: virtual machine stopped before the guest agent connected: %v", event.err)
			}
			return nil, errors.New("applevm: virtual machine stopped before the guest agent connected")
		}
	}
}

func (v *virtualMachine) Stop() error {
	if v == nil || v.ptr == nil {
		return nil
	}
	var detail *C.char
	if C.sbvm_stop(v.ptr, &detail) != 0 {
		return errors.New(takeCString(detail))
	}
	return nil
}

func (v *virtualMachine) Running() bool {
	return v != nil && v.ptr != nil && C.sbvm_is_running(v.ptr) != 0
}

func (v *virtualMachine) Close() {
	if v == nil {
		return
	}
	v.closeOnce.Do(func() {
		if v.ptr != nil {
			C.sbvm_free(v.ptr)
			v.ptr = nil
		}
	})
}

func (v *virtualMachine) connection(event virtualMachineEvent) net.Conn {
	if event.fd < 0 {
		return nil
	}
	return &vsockConn{
		file: os.NewFile(uintptr(event.fd), "applevm-vsock"), machine: v,
		connection: event.connection, address: vsockAddr("host"),
	}
}

func takeCString(s *C.char) string {
	if s == nil {
		return "unknown Virtualization.framework error"
	}
	out := C.GoString(s)
	C.sbvm_string_free(s)
	return out
}

type vsockAddr string

func (a vsockAddr) Network() string { return "vsock" }
func (a vsockAddr) String() string  { return string(a) }

// vsockConn 保留 VZVirtioSocketConnection：框架在最后一个 Objective-C 引用释放时
// 也会关闭描述符，所以引用必须与 Go 侧连接同生命周期。
type vsockConn struct {
	file       *os.File
	machine    *virtualMachine
	connection unsafe.Pointer
	address    net.Addr
	closeOnce  sync.Once
	closeErr   error
}

func (c *vsockConn) Read(p []byte) (int, error)  { return c.file.Read(p) }
func (c *vsockConn) Write(p []byte) (int, error) { return c.file.Write(p) }
func (c *vsockConn) LocalAddr() net.Addr         { return c.address }
func (c *vsockConn) RemoteAddr() net.Addr        { return vsockAddr("guest") }
func (c *vsockConn) SetDeadline(t time.Time) error {
	if err := c.file.SetReadDeadline(t); err != nil {
		return err
	}
	return c.file.SetWriteDeadline(t)
}
func (c *vsockConn) SetReadDeadline(t time.Time) error  { return c.file.SetReadDeadline(t) }
func (c *vsockConn) SetWriteDeadline(t time.Time) error { return c.file.SetWriteDeadline(t) }
func (c *vsockConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.file.Close()
		if c.machine != nil && c.machine.ptr != nil {
			C.sbvm_connection_release(c.machine.ptr, c.connection)
		}
	})
	return c.closeErr
}

func (c *vsockConn) String() string {
	return fmt.Sprintf("vsock(%v)", c.address)
}
