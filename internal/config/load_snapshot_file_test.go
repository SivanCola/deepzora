package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigFileSnapshotReadsOnlyExplicitFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sdk.toml")
	body := `default_model = "mock/mock-model"
[agent]
system_prompt = "SDK file persona"
[environment]
enabled = false
[tools]
enabled = ["read_file", "write_file"]
[permissions]
ask = ["write_file"]
[modules]
coding = false
[[providers]]
name = "mock"
kind = "openai"
base_url = "http://127.0.0.1:1/v1"
models = ["mock-model"]
api_key_env = "SDK_FILE_KEY"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfigFileSnapshot(path)
	if err != nil {
		t.Fatalf("LoadConfigFileSnapshot: %v", err)
	}
	if cfg.DefaultModel != "mock/mock-model" || cfg.Agent.SystemPrompt != "SDK file persona" {
		t.Fatalf("config = %q prompt=%q", cfg.DefaultModel, cfg.Agent.SystemPrompt)
	}
	if cfg.Modules.Coding == nil || *cfg.Modules.Coding {
		t.Fatalf("module state = %+v", cfg.Modules)
	}
	if len(cfg.Tools.Enabled) != 2 || cfg.Tools.Enabled[0] != "read_file" || len(cfg.Permissions.Ask) != 1 {
		t.Fatalf("tools=%v permissions=%v", cfg.Tools.Enabled, cfg.Permissions.Ask)
	}
	if len(cfg.Providers) != 1 || cfg.Providers[0].Name != "mock" || cfg.Providers[0].APIKeyEnv != "SDK_FILE_KEY" {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
	if _, err := LoadConfigFileSnapshot(filepath.Join(dir, "missing.toml")); err == nil {
		t.Fatal("missing file succeeded")
	}
	bad := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(bad, []byte("[providers\nname = \"x\""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfigFileSnapshot(bad); err == nil {
		t.Fatal("malformed file succeeded")
	}
}
