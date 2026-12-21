package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPConfigPathForEntryAtUsesExplicitHomeFallback(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	if err := os.MkdirAll(globalHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, "config.toml"), []byte("[[plugins]]\nname = \"shared\"\ntype = \"http\"\nurl = \"https://global.invalid\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	explicitHome := t.TempDir()
	explicitConfig := filepath.Join(explicitHome, "config.toml")
	if err := os.WriteFile(explicitConfig, []byte("[[plugins]]\nname = \"shared\"\ntype = \"http\"\nurl = \"https://instance.invalid\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := MCPConfigPathForEntryAt(t.TempDir(), explicitHome, PluginEntry{Name: "shared"})
	if got != explicitConfig {
		t.Fatalf("explicit-home MCP provenance = %q, want %q", got, explicitConfig)
	}
}
