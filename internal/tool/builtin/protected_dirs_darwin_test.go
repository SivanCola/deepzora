//go:build darwin

package builtin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestProtectedDirsArePruned(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	for _, name := range []string{"Music", "Pictures", "Movies", "Library"} {
		abs := filepath.Join(home, name)
		if !isProtectedDir(abs) {
			t.Errorf("isProtectedDir(%q) = false, want true", abs)
		}
		if skipWalkDirFor(home, abs, name, nil) != true {
			t.Errorf("skipWalkDir did not prune protected %q", abs)
		}
	}
}

func TestProtectedMatchIsByAbsPathNotBasename(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	root := filepath.Join(home, "code", "proj")
	projMusic := filepath.Join(root, "Music")
	if isProtectedDir(projMusic) {
		t.Errorf("a project's own Music dir %q must not be protected", projMusic)
	}
	if skipWalkDirFor(root, projMusic, "Music", nil) {
		t.Errorf("skipWalkDir wrongly pruned a project dir named Music")
	}
}

func TestProtectedRootItselfIsNotPruned(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	music := filepath.Join(home, "Music")
	if skipWalkDirFor(music, music, "Music", nil) {
		t.Error("explicitly targeting ~/Music as the walk root must not be pruned")
	}
}

func TestProtectedDirsUseInjectedPolicyHome(t *testing.T) {
	home := t.TempDir()
	policy := &secrets.Policy{HostHomeInjected: true, UserHomeDir: home}
	for _, name := range []string{"Music", "Pictures", "Movies", "Library"} {
		abs := filepath.Join(home, name)
		if !isProtectedDirFor(abs, policy) {
			t.Errorf("isProtectedDirFor(%q, policy) = false, want true", abs)
		}
		if !skipWalkDirFor(home, abs, name, policy) {
			t.Errorf("skipWalkDirFor did not prune injected protected %q", abs)
		}
	}
	project := filepath.Join(home, "code", "Music")
	if isProtectedDirFor(project, policy) {
		t.Error("project Music outside the injected home root must stay searchable")
	}
	empty := &secrets.Policy{HostHomeInjected: true}
	if isProtectedDirFor(filepath.Join(home, "Library"), empty) {
		t.Error("injected empty home must not read the process home or prune protected dirs")
	}
	legacy := &secrets.Policy{}
	if isProtectedDirFor(filepath.Join(home, "Library"), legacy) {
		t.Error("legacy policy must use the process home map, not an arbitrary injected home")
	}
}
