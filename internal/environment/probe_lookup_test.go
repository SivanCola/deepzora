package environment

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLookPathUsesInjectedPath(t *testing.T) {
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "host-tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, "instance-tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(key string) string {
		if key == "PATH" {
			return instanceDir
		}
		return ""
	}
	got, err := lookPathInLookup("instance-tool", lookup)
	if err != nil || filepath.Clean(got) != filepath.Clean(filepath.Join(instanceDir, "instance-tool")) {
		t.Fatalf("injected PATH lookup = %q, %v", got, err)
	}
	if _, err := lookPathInLookup("host-tool", lookup); err == nil {
		t.Fatal("instance probe lookup resolved a binary from the host PATH")
	}
	if got, err := lookPathInLookup("host-tool", nil); err != nil || filepath.Clean(got) != filepath.Clean(filepath.Join(hostDir, "host-tool")) {
		t.Fatalf("legacy PATH lookup = %q, %v", got, err)
	}
}
