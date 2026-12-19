package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInstanceBootUsesPrivateHistoryCatalog(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	paths := config.NewInstancePaths(instanceHome)
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace,
		ConfigSnapshot: instanceLifecycleConfig("openai"), Sink: event.Discard,
	}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	instanceCatalog := filepath.Join(paths.CacheDir, "history-search", "v1.sqlite")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(instanceCatalog); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("instance history catalog %s was not created", instanceCatalog)
		}
		time.Sleep(20 * time.Millisecond)
	}
	globalCatalog := filepath.Join(globalHome, "cache", "history-search", "v1.sqlite")
	if _, err := os.Stat(globalCatalog); !os.IsNotExist(err) {
		t.Fatalf("instance boot opened global history catalog: %v", err)
	}
}
