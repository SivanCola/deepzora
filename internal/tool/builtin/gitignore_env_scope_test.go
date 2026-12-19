package builtin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWalkIgnorerUsesInjectedGitConfigEnvironment(t *testing.T) {
	hostDir := t.TempDir()
	excludes := filepath.Join(hostDir, "host-excludes")
	if err := os.WriteFile(excludes, []byte("ignored.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hostConfig := filepath.Join(hostDir, "gitconfig")
	if err := os.WriteFile(hostConfig, []byte("[core]\n\texcludesFile = "+excludes+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", hostConfig)
	workspace := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(workspace, "ignored.txt")

	legacy := newWalkIgnorer(workspace, nil, nil)
	if !legacy.ignored(target, false) {
		t.Fatal("legacy walk ignorer did not read host git config")
	}
	isolated := newWalkIgnorer(workspace, nil, nil, func(string) string { return "" })
	if isolated.ignored(target, false) {
		t.Fatal("instance walk ignorer read host process git config")
	}
}
