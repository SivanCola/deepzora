package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunLegacyUpgradeBeforeShellMigratesConfiguredLegacyHome(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.toml"), []byte("default_model = \"m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "new-home")
	t.Setenv("DEEPZORA_HOME", target)
	t.Setenv("DEEPZORA_LEGACY_HOME", legacy)
	t.Setenv("DEEPZORA_OFFICIAL_MODULE_REPO", "")
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", "")
	if err := runLegacyUpgradeBeforeShell(); err != nil {
		t.Fatalf("runLegacyUpgradeBeforeShell: %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"m\"\n" {
		t.Fatalf("target config = %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".deepzora-migration", "upgrade-receipt.json")); err != nil {
		t.Fatalf("upgrade receipt missing: %v", err)
	}
}

func TestRunLegacyUpgradeBeforeShellSkipsIsolatedDefaultProfile(t *testing.T) {
	root := t.TempDir()
	fakeHome := filepath.Join(root, "user")
	legacy := filepath.Join(fakeHome, ".deepzora")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.toml"), []byte("default_model = \"m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "isolated-home")
	t.Setenv("HOME", fakeHome)
	t.Setenv("DEEPZORA_HOME", target)
	t.Setenv("DEEPZORA_LEGACY_HOME", "")
	t.Setenv("DEEPZORA_OFFICIAL_MODULE_REPO", "")
	if err := runLegacyUpgradeBeforeShell(); err != nil {
		t.Fatalf("runLegacyUpgradeBeforeShell: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("isolated home imported the default legacy profile: %v", err)
	}
}
