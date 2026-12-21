package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCredentialEnvNamesAtUsesExplicitCredentialFile(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("GLOBAL_STALE_API_KEY=global-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	instanceCredentials := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(instanceCredentials, []byte("INSTANCE_STORED_API_KEY=instance-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Providers: []ProviderEntry{{APIKeyEnv: "PROVIDER_API_KEY"}}}
	legacy := cfg.CredentialEnvNames()
	if !slices.Contains(legacy, "GLOBAL_STALE_API_KEY") || slices.Contains(legacy, "INSTANCE_STORED_API_KEY") {
		t.Fatalf("legacy credential names = %v, want global file only", legacy)
	}
	scoped := cfg.CredentialEnvNamesAt(instanceCredentials)
	if !slices.Contains(scoped, "PROVIDER_API_KEY") || !slices.Contains(scoped, "INSTANCE_STORED_API_KEY") {
		t.Fatalf("scoped credential names = %v, want provider and instance keys", scoped)
	}
	if slices.Contains(scoped, "GLOBAL_STALE_API_KEY") {
		t.Fatalf("scoped credential names read global .env: %v", scoped)
	}
}
