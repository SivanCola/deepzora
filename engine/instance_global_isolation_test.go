package engine_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/engine"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestEngineSessionIgnoresGlobalHomeArtifacts(t *testing.T) {
	globalHome := t.TempDir()
	instanceData := filepath.Join(t.TempDir(), "engine-data")
	workspace := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	if err := os.WriteFile(filepath.Join(globalHome, "config.toml"), []byte("default_model = \"global-sentinel/g\"\n[[providers]]\nname = \"global-sentinel\"\nkind = \"openai\"\nbase_url = \"http://127.0.0.1:9/v1\"\nmodels = [\"g\"]\napi_key_env = \"DEEPZORA_CONNECTION_WP04_GLOBAL_SENTINEL_KEY\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("DEEPZORA_CONNECTION_WP04_GLOBAL_SENTINEL_KEY=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	globalMarker := filepath.Join(globalHome, "global-hook-ran")
	hookSettings, _ := json.Marshal(map[string]any{
		"hooks": map[string]any{"SessionStart": []any{map[string]string{"command": "echo ran > " + globalMarker}}},
	})
	if err := os.WriteFile(filepath.Join(globalHome, "settings.json"), hookSettings, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(globalHome, "skills", "global-skill", "SKILL.md"): "---\ndescription: global skill sentinel\n---\nbody\n",
		filepath.Join(globalHome, "commands", "global-cmd.md"):          "---\ndescription: global command sentinel\n---\nbody\n",
		filepath.Join(globalHome, "prompts", "system.md"):               "GLOBAL SENTINEL PROMPT",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	globalPluginRoot := filepath.Join(globalHome, "plugins", "global-plugin")
	if err := os.MkdirAll(filepath.Join(globalPluginRoot, "skills", "global-plugin-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalPluginRoot, pluginpkg.NativeManifest), []byte(`{"apiVersion":"deepzora.com/plugin/v2","name":"global-plugin","version":"1.0.0","contributes":{"skills":"skills"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalPluginRoot, "skills", "global-plugin-skill", "SKILL.md"), []byte("---\ndescription: global plugin skill sentinel\n---\nbody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginpkg.Upsert(globalHome, pluginpkg.InstalledPlugin{Name: "global-plugin", Root: "plugins/global-plugin", Version: "1.0.0", ManifestKind: "deepzora", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(instanceData, "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instanceData, "prompts", "system.md"), []byte("INSTANCE PROMPT"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := config.NewInstancePaths(instanceData)
	if err := os.MkdirAll(instanceData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ConfigPath, []byte("[agent]\nsystem_prompt_file = \"prompts/system.md\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := newMockProvider(t)
	eng := newTestEngine(t, workspace, provider.url(), func(opts *engine.Options) {
		opts.ConfigPath = paths.ConfigPath
		opts.DataDir = instanceData
		opts.Model = "mock/mock-model"
		opts.SystemPrompt = ""
	})
	ctx := context.Background()
	sess, err := eng.NewSession(ctx, engine.SessionOptions{ID: "isolation-session"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if result, err := sess.Run(ctx, "hello"); err != nil || result.Status != engine.TaskCompleted {
		t.Fatalf("Run: result=%+v err=%v", result, err)
	}
	requests := provider.recorded()
	if len(requests) == 0 {
		t.Fatal("provider received no request")
	}
	raw, _ := json.Marshal(requests[0].Body)
	body := string(raw)
	if !strings.Contains(body, "INSTANCE PROMPT") {
		t.Fatal("provider request did not use instance prompt")
	}
	for _, sentinel := range []string{"GLOBAL SENTINEL PROMPT", "global skill sentinel", "global command sentinel", "global plugin skill sentinel"} {
		if strings.Contains(body, sentinel) {
			t.Fatalf("provider request leaked global artifact %q", sentinel)
		}
	}
	if _, err := os.Stat(globalMarker); !os.IsNotExist(err) {
		t.Fatalf("instance session ran global hook: %v", err)
	}
	if value, ok := os.LookupEnv("DEEPZORA_CONNECTION_WP04_GLOBAL_SENTINEL_KEY"); ok {
		t.Fatalf("instance session loaded global credential into process env: %q", value)
	}
}
