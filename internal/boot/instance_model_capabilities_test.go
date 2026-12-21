package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/provider"
)

func TestInstanceBootModelCapabilitiesIgnoreGlobalCache(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_CACHE_HOME", filepath.Join(globalHome, "cache"))
	if err := os.MkdirAll(instanceHome, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := instanceLifecycleConfig("openai")
	entry := cfg.Providers[0]
	global := config.NewModelCapabilityResolver()
	global.PutCatalog(entry, []provider.ModelInfo{{
		ID: entry.Model, Name: "GlobalCachedModel",
		InputModalities: []provider.ModelModality{provider.ModalityText},
	}})
	paths := config.NewInstancePaths(instanceHome)
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths:          paths,
		SessionDir:     paths.SessionDir,
		WorkspaceRoot:  workspace,
		ConfigSnapshot: cfg,
		Sink:           event.Discard,
	}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	if !res.Controller.ImageInputEnabled() {
		t.Fatal("instance boot loaded global text-only capability cache")
	}
	if _, err := os.Stat(filepath.Join(globalHome, "cache", "model-capabilities-v2.json")); err != nil {
		t.Fatalf("global sentinel capability cache missing after setup: %v", err)
	}
}
