package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInstanceBootModelSettingsIgnoreGlobalConfig(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	globalCfg := config.Default()
	globalCfg.DefaultModel = "global-sentinel"
	globalCfg.Providers = []config.ProviderEntry{{
		Name: "global-sentinel", Kind: "openai", Model: "g", Models: []string{"g"},
		BaseURL: "http://127.0.0.1:2/v1",
	}}
	if err := globalCfg.SaveTo(filepath.Join(globalHome, "config.toml")); err != nil {
		t.Fatalf("write global sentinel config: %v", err)
	}
	paths := config.NewInstancePaths(instanceHome)
	envBefore := os.Getenv("DEEPZORA_HOME")
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths:          paths,
		SessionDir:     paths.SessionDir,
		WorkspaceRoot:  workspace,
		ConfigSnapshot: instanceLifecycleConfig("openai"),
		Sink:           event.Discard,
	}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	applied, desired, err := res.Controller.ModelSettingsState()
	if err != nil {
		t.Fatalf("ModelSettingsState: %v", err)
	}
	if applied != desired {
		t.Fatalf("instance model settings = %q/%q, want immutable snapshot match", applied, desired)
	}
	if err := res.Controller.ValidateModelContinuation(); err != nil {
		t.Fatalf("instance continuation = %v, want snapshot to remain valid", err)
	}
	if res.Controller.ImageCapabilityChanged() {
		t.Fatal("instance image capability compared against global config")
	}
	if got := os.Getenv("DEEPZORA_HOME"); got != envBefore {
		t.Fatalf("boot changed DEEPZORA_HOME: %q -> %q", envBefore, got)
	}
}
