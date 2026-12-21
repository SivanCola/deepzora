package hook

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFailClosedGlobalHomeSkipsProcessGlobalHooks(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(globalHome, SettingsFilename), []byte(`{"hooks":{"Stop":[{"command":"echo global-hook"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	for _, h := range Load(LoadOptions{ProjectRoot: project, FailClosedGlobalHome: true}) {
		if h.Command == "echo global-hook" {
			t.Fatal("fail-closed hook load read the process global settings")
		}
	}
	found := false
	for _, h := range Load(LoadOptions{ProjectRoot: project}) {
		if h.Command == "echo global-hook" {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy hook load did not read the process global settings")
	}
	inspection := Inspect(LoadOptions{ProjectRoot: project, FailClosedGlobalHome: true})
	for _, source := range inspection.Sources {
		if source.Scope == ScopeGlobal {
			t.Fatalf("fail-closed inspection included global source: %+v", source)
		}
	}
}
