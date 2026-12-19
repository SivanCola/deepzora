package builtin

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSearchWithEnvUsesInjectedPath(t *testing.T) {
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "rg"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, "rg"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(key string) string {
		if key == "PATH" {
			return instanceDir
		}
		return ""
	}
	if got := ResolveSearchWithEnv("auto", "", nil, lookup); got.RgPath != filepath.Join(instanceDir, "rg") {
		t.Fatalf("injected search path = %q, want instance rg", got.RgPath)
	}
	var warn bytes.Buffer
	if got := ResolveSearchWithEnv("rg", "", &warn, func(string) string { return "" }); got.RgPath != "" {
		t.Fatalf("empty instance PATH resolved host rg: %q", got.RgPath)
	}
	if got := ResolveSearch("auto", "", nil); got.RgPath != filepath.Join(hostDir, "rg") {
		t.Fatalf("legacy search path = %q, want host rg", got.RgPath)
	}
}
