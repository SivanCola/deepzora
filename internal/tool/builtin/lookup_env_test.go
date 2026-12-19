package builtin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoginShellUsesInjectedEnvironmentLookup(t *testing.T) {
	t.Setenv("SHELL", "/definitely-missing-shell")
	if got := loginShellWithEnv(func(name string) string {
		if name == "SHELL" {
			return "/bin/sh"
		}
		return ""
	}); got != "/bin/sh" {
		t.Fatalf("loginShellWithEnv = %q, want /bin/sh", got)
	}
}

func TestLoginShellLookupUsesInjectedPath(t *testing.T) {
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "myshell"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	instanceShell := filepath.Join(instanceDir, "myshell")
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
	if got := loginShellWithEnv(lookup); got != instanceShell {
		t.Fatalf("injected login shell = %q, want %q", got, instanceShell)
	}
	emptyPath := func(name string) string {
		if name == "SHELL" {
			return "myshell"
		}
		return ""
	}
	if got := loginShellWithEnv(emptyPath); got == filepath.Join(hostDir, "myshell") {
		t.Fatal("loginShellWithEnv resolved a shell from the host PATH")
	}
}
