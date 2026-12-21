package control

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/memory"
)

func TestMemoryReloadPreservesInstanceDiscoveryOptions(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	t.Setenv("DEEPZORA_EXPERIMENT_NO_MEMORY", "1")
	hostDir := filepath.Join(hostHome, ".deepzora")
	if err := os.MkdirAll(hostDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostDir, "sentinel.md"), []byte("HOST RELOAD SENTINEL"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	userDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(userDir, "DEEPZORA.md"), []byte("# Instance\n@~/.deepzora/sentinel.md\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mem := memory.Load(memory.Options{
		CWD:                     root,
		UserDir:                 userDir,
		LookupEnv:               func(string) string { return "" },
		SkipUserHomeConventions: true,
	})
	manager := newMemoryManager(mem)
	manager.writeMu.Lock()
	manager.applyWrite(mem, "note")
	manager.writeMu.Unlock()
	reloaded := manager.current()
	if reloaded == nil {
		t.Fatal("reloaded memory snapshot is nil")
	}
	if reloaded.Store.Dir == "" {
		t.Fatal("memory reload lost LookupEnv and read the process experiment switch")
	}
	if !reloaded.SkipUserHomeConventions {
		t.Fatal("memory reload lost SkipUserHomeConventions")
	}
	for _, doc := range reloaded.Docs {
		if strings.Contains(doc.Body, "HOST RELOAD SENTINEL") {
			t.Fatalf("memory reload imported host sentinel: %+v", reloaded.Docs)
		}
	}
}
