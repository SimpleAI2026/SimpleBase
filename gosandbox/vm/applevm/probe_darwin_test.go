//go:build darwin

package applevm

import (
	"errors"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"golang.org/x/sys/unix"
)

func TestProbeReasons(t *testing.T) {
	opts := validOptions(t)
	oldVirtualization, oldStatfs := probeVirtualization, probeStatfs
	t.Cleanup(func() { probeVirtualization, probeStatfs = oldVirtualization, oldStatfs })
	probeStatfs = func(_ string, st *unix.Statfs_t) error {
		st.Bavail = 1 << 30
		st.Bsize = 4096
		return nil
	}
	probeVirtualization = func() error { return errors.New("missing com.apple.security.virtualization entitlement") }
	if err := Probe(opts); !errors.Is(err, vm.ErrUnavailable) || !isVirtualizationUnsupported(err) || !strings.Contains(err.Error(), "entitlement") {
		t.Fatalf("virtualization: %v", err)
	}

	probeVirtualization = func() error { return nil }
	missing := opts
	missing.Kernel = missing.Kernel + ".missing"
	if err := Probe(missing); !errors.Is(err, vm.ErrUnavailable) || !isBootArtifactsMissing(err) || !strings.Contains(err.Error(), missing.Kernel) {
		t.Fatalf("artifacts: %v", err)
	}

	probeStatfs = func(_ string, st *unix.Statfs_t) error {
		st.Bavail = 1
		st.Bsize = 4096
		return nil
	}
	if err := Probe(opts); !errors.Is(err, vm.ErrUnavailable) || !isInsufficientDisk(err) {
		t.Fatalf("disk: %v", err)
	}

	probeStatfs = oldStatfs
	if err := Probe(opts); err != nil {
		t.Fatalf("valid probe: %v", err)
	}
}
