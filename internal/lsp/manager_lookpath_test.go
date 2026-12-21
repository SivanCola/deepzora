package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestManagerResolvesServerCommandThroughInjectedEnv(t *testing.T) {
	hostFile, instanceFile := "host-ls", "instance-ls"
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
	m := NewManagerWithEnv(t.TempDir(), DefaultSpecs(), func() []string { return []string{"PATH=" + instanceDir} })
	got, err := m.resolveServerCommand(ServerSpec{Command: "instance-ls"})
	if err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Clean(filepath.Join(instanceDir, instanceFile))) {
		t.Fatalf("injected LSP path = %q, %v", got, err)
	}
	if _, err := m.resolveServerCommand(ServerSpec{Command: "host-ls"}); err == nil {
		t.Fatal("instance LSP lookup resolved a host PATH binary")
	}
	legacy := NewManager(t.TempDir(), DefaultSpecs())
	if got, err := legacy.resolveServerCommand(ServerSpec{Command: "host-ls"}); err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Clean(filepath.Join(hostDir, hostFile))) {
		t.Fatalf("legacy LSP path = %q, %v", got, err)
	}
}
