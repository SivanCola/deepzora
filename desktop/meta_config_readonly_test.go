package service

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestDesktopStartupSettingsDefersCredentialsUntilRuntimeLoad(t *testing.T) {
	isolateDesktopUserDirs(t)
	const key = "TEST_STARTUP_PROVIDER_KEY"
	t.Setenv(key, "existing-environment")
	cfg := config.Default()
	cfg.Providers = append(cfg.Providers, config.ProviderEntry{
		Name: "startup", Kind: "openai", BaseURL: "https://example.invalid/v1",
		APIKeyEnv: key, Models: []string{"sample"}, Default: "sample",
	})
	if err := cfg.SaveTo(config.UserConfigPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.UserCredentialsPath(), []byte(key+"=stored-test-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "deepzora.toml"), []byte("[invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	app.tabs["startup"] = &WorkspaceTab{ID: "startup", WorkspaceRoot: root}
	app.activeTabID = "startup"
	view := app.DesktopStartupSettings()
	reloaded, err := app.ReloadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv(key) != "existing-environment" {
		t.Error("startup or reload changed the process credential")
	}
	if view.ConfigWarningsRevision == 0 || reloaded.ConfigWarningsRevision <= view.ConfigWarningsRevision {
		t.Fatal("startup and reload must advance the configuration warning revision")
	}
	runtimeConfig, err := config.LoadForRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := runtimeConfig.Provider("startup")
	if !ok || entry.APIKey() != "stored-test-key" {
		t.Fatal("runtime load did not resolve the configured provider credential")
	}
	want := desktopStartupSettingsFromConfig(runtimeConfig)
	want.ConfigPath = config.UserConfigPath()
	want.ConfigWarnings = runtimeConfig.LoadWarnings()
	for _, got := range []DesktopStartupSettingsView{view, reloaded} {
		want.ConfigWarningsRevision = got.ConfigWarningsRevision
		if len(got.ConfigWarnings) == 0 || !reflect.DeepEqual(got, want) {
			t.Fatalf("startup lost display settings or project warnings: got %+v, want %+v", got, want)
		}
	}
}

func TestTabMetaExtrasRefreshDoesNotPinCredentials(t *testing.T) {
	isolateDesktopUserDirs(t)
	const key = "TEST_META_READ_ONLY_KEY"
	if _, err := config.SetCredential(key, "saved-meta-key"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(key, "existing-environment")
	cfg := config.Default()
	cfg.DefaultModel = "custom/vision"
	cfg.Agent.VisionModel = "custom/vision"
	cfg.Providers = []config.ProviderEntry{{
		Name: "custom", Kind: "openai", BaseURL: "https://example.invalid/v1",
		APIKeyEnv: key, Models: []string{"vision"}, ModelOverrides: map[string]config.ProviderModelOverride{"vision": {Vision: new(true)}},
	}}
	if err := cfg.SaveTo(config.UserConfigPath()); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	tab := &WorkspaceTab{ID: "meta-read", WorkspaceRoot: t.TempDir(), model: cfg.DefaultModel}
	app.tabs[tab.ID] = tab
	app.activeTabID = tab.ID
	app.refreshTabMetaExtras(tab)
	if got := os.Getenv(key); got != "existing-environment" {
		t.Fatalf("metadata refresh rewrote process credential environment: %q", got)
	}
	extras := tab.metaExtras.Load()
	if extras == nil || !extras.imageInputEnabled || !extras.visionFallbackEnabled {
		t.Fatalf("credential-free metadata lost configured image capabilities: %+v", extras)
	}
}
