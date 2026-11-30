package applevm

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

func writeKernel(t *testing.T, dir string, magic uint32) string {
	t.Helper()
	b := make([]byte, 0x200)
	binary.LittleEndian.PutUint32(b[0x38:], magic)
	p := filepath.Join(dir, "Image")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func validOptions(t *testing.T) Options {
	t.Helper()
	dir := t.TempDir()
	touch := func(n string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return Options{Root: filepath.Join(dir, "root"), Kernel: writeKernel(t, dir, arm64Magic),
		Initrd: touch("initrd"), Rootfs: touch("rootfs.img")}
}

func TestValidateBoot(t *testing.T) {
	o := validOptions(t)
	if err := ValidateBoot(o); err != nil {
		t.Fatalf("valid: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*Options)
		want string
	}{
		{"relative root", func(o *Options) { o.Root = "root" }, "root must be an absolute path"},
		{"missing rootfs", func(o *Options) { o.Rootfs = filepath.Join(t.TempDir(), "nope") }, "boot artifacts missing: rootfs="},
		{"relative kernel", func(o *Options) { o.Kernel = "Image" }, "kernel must be an absolute path"},
		{"gzip kernel", func(o *Options) { o.Kernel = writeKernel(t, t.TempDir(), 0x08088b1f) }, "not an uncompressed arm64"},
		{"cpus", func(o *Options) { o.CPUs = 32 }, "cpus must be 1-16"},
		{"memory", func(o *Options) { o.MemoryMiB = 64 }, "memory_mib"},
		{"disk", func(o *Options) { o.DiskMiB = 1 }, "disk_mib"},
	}
	for _, c := range cases {
		o2 := o
		c.mut(&o2)
		err := ValidateBoot(o2)
		if err == nil || !errors.Is(err, vm.ErrUnavailable) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestGuestMounts(t *testing.T) {
	ms, err := GuestMounts([]vm.Mount{
		{Host: "/Users/x/repo", Guest: "/mnt/repo", ReadOnly: true},
		{Host: "/opt/cli", Guest: "/mnt/cli/", ReadOnly: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ms[0].Tag != "ro0" || ms[1].Tag != "ro1" || ms[1].Guest != "/mnt/cli" {
		t.Fatalf("got %+v", ms)
	}
	for _, bad := range []vm.Mount{
		{Host: "/a", Guest: "/opt/repo", ReadOnly: true},
		{Host: "/a", Guest: "/mnt", ReadOnly: true},
		{Host: "/a", Guest: "/mnt/a b", ReadOnly: true},
		{Host: "/a", Guest: "/mnt/a:b", ReadOnly: true},
	} {
		if _, err := GuestMounts([]vm.Mount{bad}); !errors.Is(err, vm.ErrInvalid) {
			t.Errorf("%+v: got %v", bad, err)
		}
	}
	if _, err := GuestMounts([]vm.Mount{{Host: "/a", Guest: "/mnt/a"}}); !errors.Is(err, vm.ErrNotSupported) {
		t.Fatalf("writable mount: got %v", err)
	}
}

func TestBuildCmdline(t *testing.T) {
	got := BuildCmdline(Options{Rosetta: true}, []GuestMount{
		{Tag: "ro1", Guest: "/mnt/b"}, {Tag: "ro0", Guest: "/mnt/a"},
	})
	for _, want := range []string{
		"root=/dev/vda ro", "init=/usr/local/bin/gosandbox-inner", "gosandbox.init=1",
		"gosandbox.port=1024", "gosandbox.disk=/dev/vdb", "gosandbox.workdir=/workspace",
		"gosandbox.mount=ro0:/mnt/a gosandbox.mount=ro1:/mnt/b", "gosandbox.rosetta=1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cmdline missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(BuildCmdline(Options{}, nil), "rosetta") {
		t.Fatal("rosetta must be opt-in")
	}
}
