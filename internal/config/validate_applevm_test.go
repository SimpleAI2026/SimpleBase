package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appleVMArtifacts(t *testing.T) SandboxAppleVMConfig {
	t.Helper()
	dir := t.TempDir()
	out := SandboxAppleVMConfig{}
	for _, p := range []*string{&out.Kernel, &out.Initrd, &out.Rootfs} {
		f, err := os.CreateTemp(dir, "art")
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		*p = f.Name()
	}
	return out
}

func withAppleVMPlatform(t *testing.T, goos, goarch string) {
	t.Helper()
	old := appleVMPlatform
	appleVMPlatform = func() (string, string) { return goos, goarch }
	t.Cleanup(func() { appleVMPlatform = old })
}

func TestSandboxValidateAppleVM(t *testing.T) {
	cfg := validTestConfig(t)
	cfg.Sandbox = validEnabledSandbox()
	cfg.Sandbox.Backend = SandboxBackendAppleVM
	cfg.Sandbox.AppleVM = appleVMArtifacts(t)

	withAppleVMPlatform(t, "darwin", "arm64")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid applevm config: %v", err)
	}

	t.Run("unsupported platform", func(t *testing.T) {
		withAppleVMPlatform(t, "linux", "amd64")
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "requires darwin/arm64") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("artifact missing", func(t *testing.T) {
		c := cfg
		c.Sandbox.AppleVM.Rootfs = filepath.Join(t.TempDir(), "nope.img")
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "boot artifacts missing") ||
			!strings.Contains(err.Error(), "sandbox.applevm.rootfs") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("artifact relative or empty", func(t *testing.T) {
		c := cfg
		c.Sandbox.AppleVM.Kernel = "vmlinuz"
		c.Sandbox.AppleVM.Initrd = ""
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), "kernel must be an absolute path") ||
			!strings.Contains(err.Error(), "initrd is required") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("spec range", func(t *testing.T) {
		c := cfg
		c.Sandbox.AppleVM.CPUs = 64
		c.Sandbox.AppleVM.MemoryMiB = 100
		c.Sandbox.AppleVM.DiskMiB = 1
		err := c.Validate()
		for _, want := range []string{"applevm.cpus", "applevm.memory_mib", "applevm.disk_mib"} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %s, got %v", want, err)
			}
		}
	})
}

func TestSandboxValidateUnknownBackendMessage(t *testing.T) {
	cfg := validTestConfig(t)
	cfg.Sandbox = validEnabledSandbox()
	cfg.Sandbox.Backend = "cloud"
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "local, box, applevm or fake") {
		t.Fatalf("got %v", err)
	}
}
