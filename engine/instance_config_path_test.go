package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNewBindsExplicitConfigPathToInstancePaths(t *testing.T) {
	workspace := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "engine-data")
	configPath := filepath.Join(t.TempDir(), "custom-config.toml")
	if err := os.WriteFile(configPath, []byte("default_model = \"p/m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	eng, err := New(context.Background(), Options{
		Workspace:  workspace,
		DataDir:    dataDir,
		ConfigPath: configPath,
		Providers: []Provider{{
			Name: "p", Kind: "openai", BaseURL: "http://127.0.0.1:9/v1",
			Model: "m", APIKey: "test-key",
		}},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	if eng.paths.ConfigPath != configPath {
		t.Fatalf("engine paths.ConfigPath = %q, want %q", eng.paths.ConfigPath, configPath)
	}
	session, err := eng.NewSession(context.Background(), SessionOptions{ID: "explicit-config"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	paths := session.ctrl.Paths()
	if paths == nil || paths.ConfigPath != configPath {
		t.Fatalf("controller paths.ConfigPath = %+v, want %q", paths, configPath)
	}
	if paths.CredentialsPath != filepath.Join(dataDir, ".env") {
		t.Fatalf("controller paths.CredentialsPath = %q, want DataDir/.env", paths.CredentialsPath)
	}
}
