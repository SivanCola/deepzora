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

func TestEngineAutoLoadsDataDirConfigAndDotEnvWithoutEnvMutation(t *testing.T) {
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
	const keyEnv = "ENGINE_AUTO_DOTENV_KEY_789"
	configBody := fmt.Sprintf(`default_model = "mock/mock-model"
[agent]
system_prompt = "Auto config persona."
[tools]
enabled = ["read_file", "write_file"]
[[providers]]
name = "mock"
kind = "openai"
base_url = %q
models = ["mock-model"]
api_key_env = %q
`, mock.url(), keyEnv)
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"), []byte(configBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte(keyEnv+"=dotenv-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(keyEnv) != "" {
		t.Fatalf("test env key %s unexpectedly set", keyEnv)
	}
	eng, err := engine.New(context.Background(), engine.Options{
		Workspace: workspace, DataDir: dataDir, PermissionMode: "workspace-write",
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{ID: "auto-config"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	task, err := session.Submit(context.Background(), "READ_DOCS summarize")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	result, err := task.Wait(context.Background())
	if err != nil || result.Status != engine.TaskCompleted || result.Text != "Read the guide." {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	recorded := mock.recorded()
	if len(recorded) == 0 || recorded[0].Auth != "Bearer dotenv-secret" || recorded[0].Model != "mock-model" {
		t.Fatalf("first request = %+v", recorded)
	}
	if contains(recorded[0].Tools, "bash") {
		t.Fatalf("auto config tools leaked bash: %v", recorded[0].Tools)
	}
	if os.Getenv(keyEnv) != "" {
		t.Fatalf("engine mutated process environment %s", keyEnv)
	}

	// Explicit LookupEnv overrides DataDir/.env without mutating process env.
	override, err := engine.New(context.Background(), engine.Options{
		Workspace: workspace, DataDir: dataDir, PermissionMode: "workspace-write",
		LookupEnv: func(name string) string {
			if name == keyEnv {
				return "lookup-secret"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("engine.New override: %v", err)
	}
	t.Cleanup(func() { _ = override.Close(context.Background()) })
	session2, err := override.NewSession(context.Background(), engine.SessionOptions{ID: "override-config"})
	if err != nil {
		t.Fatalf("NewSession override: %v", err)
	}
	task2, err := session2.Submit(context.Background(), "READ_DOCS summarize")
	if err != nil {
		t.Fatalf("Submit override: %v", err)
	}
	if _, err := task2.Wait(context.Background()); err != nil {
		t.Fatalf("Wait override: %v", err)
	}
	recorded = mock.recorded()
	if recorded[len(recorded)-1].Auth != "Bearer lookup-secret" {
		t.Fatalf("override auth = %q", recorded[len(recorded)-1].Auth)
	}
	if os.Getenv(keyEnv) != "" {
		t.Fatalf("override engine mutated process environment %s", keyEnv)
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
