package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFrozenProviderAPIKeySourceLabelIgnoresGlobalCredentialStore(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	const key = "DEEPZORA_CONNECTION_WP04_FROZEN_LABEL_KEY"
	creds := UserCredentialsPath()
	if err := os.MkdirAll(filepath.Dir(creds), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(creds, []byte(key+"=global-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	build := func() *Config {
		cfg := Default()
		cfg.Providers = []ProviderEntry{{
			Name: "instance", Kind: "openai", Model: "m", Models: []string{"m"},
			BaseURL: "https://api.openai.com/v1", APIKeyEnv: key,
		}}
		return cfg
	}
	missing := build()
	missing.FreezeProviderCredentialsWithLookup(func(string) string { return "" })
	if got := missing.Providers[0].APIKey(); got != "" {
		t.Fatalf("frozen missing API key = %q, want empty", got)
	}
	if got := missing.Providers[0].APIKeySourceLabel(); got != "" {
		t.Fatalf("frozen missing source label = %q, want empty without reading global .env", got)
	}
	resolved := build()
	resolved.FreezeProviderCredentialsWithLookup(func(name string) string {
		if name == key {
			return "instance-key"
		}
		return ""
	})
	if got := resolved.Providers[0].APIKey(); got != "instance-key" {
		t.Fatalf("frozen instance API key = %q, want instance-key", got)
	}
	if got := resolved.Providers[0].APIKeySourceLabel(); got == "" || got == "Deepzora credentials (.env)" {
		t.Fatalf("frozen instance source label = %q, want instance source", got)
	}
}
