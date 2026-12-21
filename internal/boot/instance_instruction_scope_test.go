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

func TestInstanceBootSkipsHostInstructionConventions(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	hostDir := filepath.Join(hostHome, ".deepzora")
	if err := os.MkdirAll(hostDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(hostDir, "sentinel.md")
	if err := os.WriteFile(sentinelPath, []byte("HOST BOOT INSTRUCTION SENTINEL"), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := robustTempDir(t)
	doc := "# Instance workspace docs\n@~/.deepzora/sentinel.md\n@" + filepath.ToSlash(sentinelPath) + "\n"
	if err := os.WriteFile(filepath.Join(workspace, "DEEPZORA.md"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	instanceHome := t.TempDir()
	paths := config.NewInstancePaths(instanceHome)
	cfg := instanceLifecycleConfig("openai")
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
	set := res.Controller.Memory()
	if set == nil {
		t.Fatal("instance controller memory is nil")
	}
	if !set.SkipUserHomeConventions {
		t.Fatal("instance boot memory did not enable SkipUserHomeConventions")
	}
	foundInstanceDoc := false
	for _, d := range set.Docs {
		if strings.Contains(d.Body, "HOST BOOT INSTRUCTION SENTINEL") {
			t.Fatalf("instance boot imported host instruction sentinel: %+v", set.Docs)
		}
		if strings.Contains(d.Body, "Instance workspace docs") {
			foundInstanceDoc = true
		}
	}
	if !foundInstanceDoc {
		t.Fatalf("instance workspace instruction document missing: %+v", set.Docs)
	}
}
