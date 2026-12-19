package config

import "testing"

func TestPartialInstancePathsMissingWarnStateDirFailsClosed(t *testing.T) {
	if got := (&InstancePaths{}).MissingReasoningWarnStateDir(); got != "" {
		t.Fatalf("partial InstancePaths warn state dir = %q, want empty", got)
	}
	root := t.TempDir()
	if got := NewInstancePaths(root).MissingReasoningWarnStateDir(); got == "" {
		t.Fatal("complete InstancePaths warn state dir unexpectedly empty")
	}
}
