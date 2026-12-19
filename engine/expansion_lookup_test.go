package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngineConfigExpansionUsesInjectedLookup(t *testing.T) {
	t.Setenv("WP04_EXPAND_TOKEN", "host-sentinel")
	dataDir := t.TempDir()
	configPath := filepath.Join(dataDir, "config.toml")
	body := "default_model = \"mock/m\"\n" +
		"[[providers]]\n" +
		"name = \"mock\"\n" +
		"kind = \"openai\"\n" +
		"base_url = \"https://example.invalid\"\n" +
		"models = [\"m\"]\n" +
		"api_key_env = \"WP04_EXPAND_API_KEY\"\n" +
		"[[plugins]]\n" +
		"name = \"svc\"\n" +
		"type = \"http\"\n" +
		"url = \"https://example.invalid/${WP04_EXPAND_TOKEN}\"\n" +
		"[plugins.headers]\n" +
		"Authorization = \"Bearer ${WP04_EXPAND_TOKEN}\"\n" +
		"[skills]\n" +
		"paths = [\"/skills/${WP04_EXPAND_TOKEN}\"]\n"
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) string {
		switch name {
		case "WP04_EXPAND_TOKEN":
			return "injected-token"
		case "WP04_EXPAND_API_KEY":
			return "provider-key"
		}
		return ""
	}
	opts := Options{Workspace: t.TempDir(), DataDir: dataDir, ConfigPath: configPath, LookupEnv: lookup}
	cfg, _, err := buildEngineConfig(opts)
	if err != nil {
		t.Fatalf("buildEngineConfig: %v", err)
	}
	expanded := cfg.Plugins[0].ExpandedPlugin()
	if strings.Contains(expanded.URL, "host-sentinel") || !strings.Contains(expanded.URL, "injected-token") {
		t.Fatalf("engine expanded plugin URL = %q, want injected token", expanded.URL)
	}
	if got := expanded.Headers["Authorization"]; got != "Bearer injected-token" {
		t.Fatalf("engine expanded plugin header = %q", got)
	}
	paths := cfg.SkillCustomPaths()
	if len(paths) != 1 || strings.Contains(paths[0], "host-sentinel") || !strings.Contains(paths[0], "injected-token") {
		t.Fatalf("engine skill paths = %v, want injected token", paths)
	}

	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte("WP04_EXPAND_TOKEN=dotenv-token\nWP04_EXPAND_API_KEY=provider-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.LookupEnv = nil
	cfg, _, err = buildEngineConfig(opts)
	if err != nil {
		t.Fatalf("buildEngineConfig with dotenv: %v", err)
	}
	expanded = cfg.Plugins[0].ExpandedPlugin()
	if strings.Contains(expanded.URL, "host-sentinel") || !strings.Contains(expanded.URL, "dotenv-token") {
		t.Fatalf("engine dotenv expanded plugin URL = %q, want dotenv token", expanded.URL)
	}
}

func TestEngineConfigExpansionNeverFallsBackToHostProcessEnv(t *testing.T) {
	t.Setenv("WP04_HOST_EXPAND_TOKEN", "host-sentinel")
	t.Setenv("WP04_HOST_PROVIDER_KEY", "host-provider-key")
	dataDir := t.TempDir()
	configPath := filepath.Join(dataDir, "config.toml")
	body := strings.Join([]string{
		`default_model = "mock/m"`,
		`[[providers]]`,
		`name = "mock"`,
		`kind = "openai"`,
		`base_url = "https://example.invalid"`,
		`models = ["m"]`,
		`api_key_env = "WP04_HOST_PROVIDER_KEY"`,
		`[[plugins]]`,
		`name = "svc"`,
		`type = "http"`,
		`url = "https://example.invalid/${WP04_HOST_EXPAND_TOKEN}"`,
		`[plugins.headers]`,
		`Authorization = "Bearer ${WP04_HOST_EXPAND_TOKEN}"`,
		`[skills]`,
		`paths = ["/skills/${WP04_HOST_EXPAND_TOKEN}"]`,
	}, "\n")
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := buildEngineConfig(Options{Workspace: t.TempDir(), DataDir: dataDir, ConfigPath: configPath})
	if err != nil {
		t.Fatalf("buildEngineConfig: %v", err)
	}
	// Provider.APIKeyEnv keeps the documented process-environment fallback.
	if got := cfg.Providers[0].APIKey(); got != "host-provider-key" {
		t.Fatalf("provider APIKeyEnv process fallback = %q, want host-provider-key", got)
	}
	expanded := cfg.Plugins[0].ExpandedPlugin()
	if strings.Contains(expanded.URL, "host-sentinel") || expanded.URL != "https://example.invalid/" {
		t.Fatalf("engine expanded plugin URL = %q, host env must not leak", expanded.URL)
	}
	if got := expanded.Headers["Authorization"]; strings.Contains(got, "host-sentinel") || got != "Bearer " {
		t.Fatalf("engine expanded plugin header = %q, host env must not leak", got)
	}
	paths := cfg.SkillCustomPaths()
	if len(paths) != 1 || strings.Contains(paths[0], "host-sentinel") || paths[0] != "/skills/" {
		t.Fatalf("engine skill paths = %v, host env must not leak", paths)
	}
}
