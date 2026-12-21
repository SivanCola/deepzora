package environment

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLookPathUsesInjectedPath(t *testing.T) {
	hostFile, instanceFile := "host-tool", "instance-tool"
	if runtime.GOOS == "windows" {
		hostFile += ".exe"
		instanceFile += ".exe"
	}
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, hostFile), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, instanceFile), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(key string) string {
		if key == "PATH" {
			return instanceDir
		}
		return ""
	}
	got, err := lookPathInLookup("instance-tool", lookup)
	if err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Clean(filepath.Join(instanceDir, instanceFile))) {
		t.Fatalf("injected PATH lookup = %q, %v", got, err)
	}
	if _, err := lookPathInLookup("host-tool", lookup); err == nil {
		t.Fatal("instance probe lookup resolved a binary from the host PATH")
	}
	if got, err := lookPathInLookup("host-tool", nil); err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Clean(filepath.Join(hostDir, hostFile))) {
		t.Fatalf("legacy PATH lookup = %q, %v", got, err)
	}
}
