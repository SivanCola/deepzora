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

func TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	globalCfg := config.Default()
	globalCfg.DefaultModel = "global-sentinel/g"
	globalCfg.Providers = []config.ProviderEntry{{Name: "global-sentinel", Kind: "openai", Model: "g", Models: []string{"g"}, BaseURL: "http://127.0.0.1:2/v1"}}
	if err := os.MkdirAll(globalHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := globalCfg.SaveTo(filepath.Join(globalHome, "config.toml")); err != nil {
		t.Fatal(err)
	}
	paths := config.NewInstancePaths(instanceHome)
	_, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
	}))
	if err == nil || !strings.Contains(err.Error(), "instance config") {
		t.Fatalf("missing instance config BuildRuntime error = %v, want fail-closed instance config error", err)
	}
	instanceCfg := config.Default()
	instanceCfg.DefaultModel = "instance/instance-model"
	instanceCfg.Providers = []config.ProviderEntry{{Name: "instance", Kind: "openai", Model: "instance-model", Models: []string{"instance-model"}, BaseURL: "http://127.0.0.1:3/v1"}}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("write instance config: %v", err)
	}
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
	}))
	if err != nil {
		t.Fatalf("instance config BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	if got := res.Controller.ModelRef(); got != "instance/instance-model" {
		t.Fatalf("instance model ref = %q, want instance/instance-model", got)
	}
}
