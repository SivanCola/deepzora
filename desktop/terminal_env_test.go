package service

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWorkspaceSecretsProcessEnvFailsClosedOnInvalidConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows path canonicalization treats a config path beneath a regular file as missing")
	}
	blockedHome := filepath.Join(t.TempDir(), "home-is-file")
	if err := os.WriteFile(blockedHome, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPZORA_HOME", blockedHome)
	root := t.TempDir()
	env, err := workspaceSecretsProcessEnv(root)
	if err == nil || env != nil {
		t.Fatalf("workspaceSecretsProcessEnv returned env=%v err=%v; want fail-closed error", env != nil, err)
	}
}
