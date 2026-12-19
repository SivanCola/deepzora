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

func TestInstanceBootLoadsHooksFromItsOwnHome(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	if err := os.WriteFile(filepath.Join(globalHome, "settings.json"), []byte(`{"hooks":{"SessionStart":[{"command":"echo global-sentinel-hook"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instanceHome, "settings.json"), []byte(`{"hooks":{"SessionStart":[{"command":"echo instance-scoped-hook"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := config.NewInstancePaths(instanceHome)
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
	var commands []string
	for _, resolved := range res.Controller.HookRunner().Hooks() {
		commands = append(commands, resolved.Command)
	}
	joined := strings.Join(commands, "\n")
	if !strings.Contains(joined, "instance-scoped-hook") {
		t.Fatalf("instance boot hooks = %q, want instance home hook", joined)
	}
	if strings.Contains(joined, "global-sentinel-hook") {
		t.Fatalf("instance boot loaded global DEEPZORA_HOME hook: %q", joined)
	}
	if got := os.Getenv("DEEPZORA_HOME"); got != globalHome {
		t.Fatalf("boot changed DEEPZORA_HOME: %q -> %q", globalHome, got)
	}
}
