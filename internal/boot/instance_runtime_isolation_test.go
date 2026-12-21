package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInstanceBootScopesPromptStyleAndMCPActivation(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	if err := os.MkdirAll(filepath.Join(globalHome, "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, "prompts", "system.md"), []byte("GLOBAL SENTINEL PROMPT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(instanceHome, "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instanceHome, "prompts", "system.md"), []byte("INSTANCE PROMPT"), 0o600); err != nil {
		t.Fatal(err)
	}
	styleDir := filepath.Join(workspace, ".deepzora", "output-styles")
	if err := os.MkdirAll(styleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(styleDir, "instance-style.md"), []byte("---\nname: instance-style\ndescription: instance style\n---\nINSTANCE STYLE BODY"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := instanceLifecycleConfig("openai")
	cfg.Agent.SystemPromptFile = "prompts/system.md"
	cfg.Agent.OutputStyle = "instance-style"
	entry := config.PluginEntry{
		Name: "repo-http", Type: "http", URL: "http://127.0.0.1:1",
		Source: config.MCPSourceProjectConfig,
	}
	cfg.Plugins = []config.PluginEntry{entry}
	if err := config.NewMCPActivationStore(globalHome).SetServerEnabled(entry, workspace, true); err != nil {
		t.Fatalf("seed global activation: %v", err)
	}

	var notices []string
	sink := event.FuncSink(func(ev event.Event) {
		if ev.Kind == event.Notice && strings.Contains(ev.Text, "project declares MCP servers") {
			notices = append(notices, ev.Text)
		}
	})
	paths := config.NewInstancePaths(instanceHome)
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths:          paths,
		SessionDir:     paths.SessionDir,
		WorkspaceRoot:  workspace,
		ConfigSnapshot: cfg,
		Sink:           sink,
	}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	prompt := res.Controller.SystemPrompt()
	if !strings.Contains(prompt, "INSTANCE PROMPT") {
		t.Fatalf("instance prompt did not use instance home prompt file")
	}
	if strings.Contains(prompt, "GLOBAL SENTINEL PROMPT") {
		t.Fatalf("instance prompt read global home prompt file")
	}
	if !strings.Contains(prompt, "INSTANCE STYLE BODY") {
		t.Fatalf("instance output style was not resolved from the workspace root")
	}
	if len(notices) == 0 {
		t.Fatal("instance boot suppressed project MCP notice using global activation approval")
	}
	if _, err := os.Stat(filepath.Join(instanceHome, "mcp-activation.json")); !os.IsNotExist(err) {
		t.Fatalf("instance boot wrote global-style activation state into instance home: %v", err)
	}
}
