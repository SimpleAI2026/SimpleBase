package agent

import (
	"strings"
	"testing"
)

func TestParseGuestCmdline(t *testing.T) {
	cfg, err := ParseGuestCmdline("console=hvc0 root=/dev/vda ro gosandbox.init=1 gosandbox.port=2048 " +
		"gosandbox.disk=/dev/vdb gosandbox.workdir=/workspace/ gosandbox.mount=ro0:/mnt/repo " +
		"gosandbox.mount=ro1:/mnt/cli gosandbox.rosetta=1")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 2048 || cfg.Disk != "/dev/vdb" || cfg.Workdir != "/workspace" || !cfg.Rosetta {
		t.Fatalf("got %+v", cfg)
	}
	if len(cfg.Mounts) != 2 || cfg.Mounts[1] != (GuestShare{Tag: "ro1", Guest: "/mnt/cli"}) {
		t.Fatalf("mounts %+v", cfg.Mounts)
	}

	for in, want := range map[string]string{
		"gosandbox.port=1":                               "gosandbox.init=1 missing",
		"gosandbox.init=1 gosandbox.port=x":              "invalid gosandbox.port",
		"gosandbox.init=1 gosandbox.disk=vdb":            "invalid gosandbox.disk",
		"gosandbox.init=1 gosandbox.workdir=/":           "invalid gosandbox.workdir",
		"gosandbox.init=1 gosandbox.mount=ro0":           "invalid gosandbox.mount",
		"gosandbox.init=1 gosandbox.mount=a:/etc":        "invalid gosandbox.mount",
		"gosandbox.init=1 gosandbox.mount=a:/mnt/../etc": "invalid gosandbox.mount",
	} {
		if _, err := ParseGuestCmdline(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", in, err, want)
		}
	}
	def, err := ParseGuestCmdline("gosandbox.init=1")
	if err != nil || def.Port != AgentPortDefault || def.Workdir != "/workspace" {
		t.Fatalf("defaults: %+v %v", def, err)
	}
}
