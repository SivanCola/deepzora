package control

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestPartialInstancePathsDoNotFallBackToGlobal(t *testing.T) {
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	ctrl := New(Options{Paths: &config.InstancePaths{}, Sink: event.Discard})
	defer ctrl.Close()
	if got := ctrl.homeDir(); got != "" {
		t.Fatalf("partial instance homeDir = %q", got)
	}
	if got := ctrl.cacheDir(); got != "" {
		t.Fatalf("partial instance cacheDir = %q", got)
	}
	if got := ctrl.stateDir(); got != "" {
		t.Fatalf("partial instance stateDir = %q", got)
	}
	if got := ctrl.userConfigPath(); got != "" {
		t.Fatalf("partial instance userConfigPath = %q", got)
	}
	legacy := New(Options{Sink: event.Discard})
	defer legacy.Close()
	if legacy.homeDir() == "" || legacy.cacheDir() == "" || legacy.userConfigPath() == "" {
		t.Fatal("legacy controller without Paths lost global fallback")
	}
}
