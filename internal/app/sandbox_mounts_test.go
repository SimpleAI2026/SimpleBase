package app

import (
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
	"github.com/linkxzhou/SimpleBase/internal/sandbox"
)

func TestSandboxReadOnlyMountsMetadataRoundTrip(t *testing.T) {
	mounts := []vm.Mount{{Host: "/repo", Guest: "/mnt/repo", ReadOnly: true}}
	original := sandbox.Sandbox{Metadata: map[string]string{"owner": "e2e"}, ReadOnlyMounts: mounts}
	row := toSandboxRow(original)
	if !strings.Contains(row.Metadata, sandboxReadOnlyMountsMetadata) {
		t.Fatalf("metadata=%s", row.Metadata)
	}
	if _, changed := original.Metadata[sandboxReadOnlyMountsMetadata]; changed {
		t.Fatal("caller metadata was mutated")
	}
	got := toSandbox(row)
	if len(got.ReadOnlyMounts) != 1 || got.ReadOnlyMounts[0] != mounts[0] {
		t.Fatalf("mounts=%+v", got.ReadOnlyMounts)
	}
	if _, exposed := got.Metadata[sandboxReadOnlyMountsMetadata]; exposed {
		t.Fatal("internal mount metadata leaked into user metadata")
	}
	if got.Metadata["owner"] != "e2e" {
		t.Fatalf("metadata=%+v", got.Metadata)
	}
}
