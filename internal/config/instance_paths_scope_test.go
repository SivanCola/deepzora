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

func TestNewInstancePathsBlankRootFailsClosed(t *testing.T) {
	for _, root := range []string{"", "   ", "relative/instance"} {
		paths := NewInstancePaths(root)
		if paths == nil {
			t.Fatal("NewInstancePaths returned nil")
		}
		if paths.Root != "" || paths.HomeDir != "" || paths.ConfigPath != "" || paths.CredentialsPath != "" || paths.SessionDir != "" || paths.CacheDir != "" {
			t.Fatalf("blank NewInstancePaths(%q) = %#v, want fail-closed empty paths", root, paths)
		}
	}
}
