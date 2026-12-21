package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func rootsUnder(roots []string, home string) bool {
	if home == "" {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	prefix := home + string(filepath.Separator)
	for _, root := range roots {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
		if root == home || strings.HasPrefix(root, prefix) {
			return true
		}
	}
	return false
}

func TestDefaultConfigHostWritableRootsDoNotReadProcessHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no host writable cache dirs")
	}
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	cfg := Default()
	if roots := cfg.ProgramWritableRoots(t.TempDir()); rootsUnder(roots, hostHome) {
		t.Fatalf("default config read process home caches: %v", roots)
	}
	cfg.SetExpansionLookup(func(name string) string {
		if name == "HOME" || name == "USERPROFILE" {
			return hostHome
		}
		return ""
	})
	if roots := cfg.ProgramWritableRoots(t.TempDir()); !rootsUnder(roots, hostHome) {
		t.Fatalf("injected host home caches missing: %v", roots)
	}
}

func TestLoadForRootReadOnlySnapshotsHostHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no host writable cache dirs")
	}
	homeA := t.TempDir()
	homeB := t.TempDir()
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	t.Setenv("HOME", homeA)
	t.Setenv("USERPROFILE", homeA)
	root := t.TempDir()
	cfg, err := LoadForRootReadOnly(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", homeB)
	t.Setenv("USERPROFILE", homeB)
	roots := cfg.ProgramWritableRoots(root)
	if !rootsUnder(roots, homeA) || rootsUnder(roots, homeB) {
		t.Fatalf("loaded config did not keep its host home snapshot: %v", roots)
	}
}

func TestLoadForRootReadOnlyAtUsesInjectedHomeOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no host writable cache dirs")
	}
	processHome := t.TempDir()
	injectedHome := t.TempDir()
	t.Setenv("HOME", processHome)
	t.Setenv("USERPROFILE", processHome)
	instanceHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceHome, ".env"), []byte("HOME="+injectedHome+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cfg, err := LoadForRootReadOnlyAt(root, instanceHome)
	if err != nil {
		t.Fatal(err)
	}
	roots := cfg.ProgramWritableRoots(root)
	if !rootsUnder(roots, injectedHome) || rootsUnder(roots, processHome) {
		t.Fatalf("instance config leaked process home caches: %v", roots)
	}
}
