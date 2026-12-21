package app

import "testing"

func TestAgentWorkspaceRootDefault(t *testing.T) {
	if got := agentWorkspaceRoot("", "/srv/data"); got != "/srv/data/agent-runs" {
		t.Fatalf("empty workspace root = %q, want /srv/data/agent-runs", got)
	}
	if got := agentWorkspaceRoot("/tmp/custom", "/srv/data"); got != "/tmp/custom" {
		t.Fatalf("explicit workspace root = %q, want /tmp/custom", got)
	}
	if got := agentWorkspaceRoot("  ", "  "); got != "" {
		t.Fatalf("no data dir = %q, want empty", got)
	}
}
