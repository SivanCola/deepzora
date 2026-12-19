package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagerResolvesServerCommandThroughInjectedEnv(t *testing.T) {
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "host-ls"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, "instance-ls"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManagerWithEnv(t.TempDir(), DefaultSpecs(), func() []string { return []string{"PATH=" + instanceDir} })
	got, err := m.resolveServerCommand(ServerSpec{Command: "instance-ls"})
	if err != nil || filepath.Clean(got) != filepath.Clean(filepath.Join(instanceDir, "instance-ls")) {
		t.Fatalf("injected LSP path = %q, %v", got, err)
	}
	if _, err := m.resolveServerCommand(ServerSpec{Command: "host-ls"}); err == nil {
		t.Fatal("instance LSP lookup resolved a host PATH binary")
	}
	legacy := NewManager(t.TempDir(), DefaultSpecs())
	if got, err := legacy.resolveServerCommand(ServerSpec{Command: "host-ls"}); err != nil || filepath.Clean(got) != filepath.Clean(filepath.Join(hostDir, "host-ls")) {
		t.Fatalf("legacy LSP path = %q, %v", got, err)
	}
}
