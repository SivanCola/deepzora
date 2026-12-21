package builtin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoginShellUsesInjectedEnvironmentLookup(t *testing.T) {
	t.Setenv("SHELL", "/definitely-missing-shell")
	injectedShell := filepath.Join(t.TempDir(), "injected-shell")
	if runtime.GOOS == "windows" {
		injectedShell += ".exe"
	}
	if err := os.WriteFile(injectedShell, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := loginShellWithEnv(func(name string) string {
		if name == "SHELL" {
			return injectedShell
		}
		return ""
	}); got != injectedShell {
		t.Fatalf("loginShellWithEnv = %q, want %q", got, injectedShell)
	}
}

func TestLoginShellLookupUsesInjectedPath(t *testing.T) {
	shellName := "myshell"
	if runtime.GOOS == "windows" {
		shellName += ".exe"
	}
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, shellName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	instanceShell := filepath.Join(instanceDir, shellName)
	if err := os.WriteFile(instanceShell, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) string {
		switch name {
		case "SHELL":
			return "myshell"
		case "PATH":
			return instanceDir
		default:
			return ""
		}
	}
	if got := loginShellWithEnv(lookup); !strings.EqualFold(got, instanceShell) {
		t.Fatalf("injected login shell = %q, want %q", got, instanceShell)
	}
	emptyPath := func(name string) string {
		if name == "SHELL" {
			return "myshell"
		}
		return ""
	}
	if got := loginShellWithEnv(emptyPath); strings.EqualFold(got, filepath.Join(hostDir, shellName)) {
		t.Fatal("loginShellWithEnv resolved a shell from the host PATH")
	}
}
