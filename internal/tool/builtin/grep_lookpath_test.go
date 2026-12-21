package builtin

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveSearchWithEnvUsesInjectedPath(t *testing.T) {
	rgName := "rg"
	if runtime.GOOS == "windows" {
		rgName += ".exe"
	}
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, rgName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, rgName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(key string) string {
		if key == "PATH" {
			return instanceDir
		}
		return ""
	}
	if got := ResolveSearchWithEnv("auto", "", nil, lookup); !strings.EqualFold(got.RgPath, filepath.Join(instanceDir, rgName)) {
		t.Fatalf("injected search path = %q, want instance %s", got.RgPath, rgName)
	}
	var warn bytes.Buffer
	if got := ResolveSearchWithEnv("rg", "", &warn, func(string) string { return "" }); got.RgPath != "" {
		t.Fatalf("empty instance PATH resolved host rg: %q", got.RgPath)
	}
	if got := ResolveSearch("auto", "", nil); !strings.EqualFold(got.RgPath, filepath.Join(hostDir, rgName)) {
		t.Fatalf("legacy search path = %q, want host %s", got.RgPath, rgName)
	}
}
