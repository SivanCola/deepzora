package engine_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/engine"
)

func TestEngineLoadsExplicitConfigFileAndResolvesLookupEnv(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "docs", "guide.md"), []byte("# Guide\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mock := newMockProvider(t)
	dataDir := filepath.Join(t.TempDir(), "engine-data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dataDir, "config.toml")
	const keyEnv = "ENGINE_CONFIG_FILE_TEST_KEY_123"
	body := fmt.Sprintf(`default_model = "mock/mock-model"
[agent]
system_prompt = "Config file persona."
[environment]
enabled = false
[tools]
enabled = ["read_file", "write_file"]
[permissions]
ask = ["write_file"]
[[providers]]
name = "mock"
kind = "openai"
base_url = %q
models = ["mock-model"]
api_key_env = %q
`, mock.url(), keyEnv)
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(keyEnv) != "" {
		t.Fatalf("test env key %s unexpectedly set", keyEnv)
	}
	eng, err := engine.New(context.Background(), engine.Options{
		Workspace: workspace, DataDir: dataDir, ConfigPath: configPath,
		PermissionMode: "workspace-write",
		LookupEnv: func(name string) string {
			if name == keyEnv {
				return "file-secret-key"
			}
			return os.Getenv(name)
		},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{ID: "file-config"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	task, err := session.Submit(context.Background(), "READ_DOCS summarize the guide")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	result, err := task.Wait(context.Background())
	if err != nil || result.Status != engine.TaskCompleted || result.Text != "Read the guide." {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	recorded := mock.recorded()
	if len(recorded) == 0 {
		t.Fatal("no provider request")
	}
	first := recorded[0]
	if first.Auth != "Bearer file-secret-key" || first.Model != "mock-model" {
		t.Fatalf("auth=%q model=%q", first.Auth, first.Model)
	}
	if !contains(first.Tools, "read_file") || !contains(first.Tools, "write_file") || contains(first.Tools, "bash") {
		t.Fatalf("tools from config file = %v", first.Tools)
	}
	messages, _ := first.Body["messages"].([]any)
	system := ""
	if len(messages) > 0 {
		if m, ok := messages[0].(map[string]any); ok {
			if role, _ := m["role"].(string); role == "system" {
				system, _ = m["content"].(string)
			}
		}
	}
	if !strings.Contains(system, "Config file persona.") {
		t.Fatalf("config file system prompt missing: %q", system)
	}
	if os.Getenv(keyEnv) != "" {
		t.Fatalf("engine mutated process environment %s", keyEnv)
	}
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
