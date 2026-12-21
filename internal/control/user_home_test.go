package control

import (
	"os"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestControllerUserHomeDirScopesInstanceEnvironment(t *testing.T) {
	t.Setenv("HOME", "/sentinel-host-home")
	instancePaths := config.NewInstancePaths(t.TempDir())
	instance := New(Options{Paths: instancePaths, Sink: event.Discard})
	defer instance.Close()
	if got := instance.userHomeDir(); got != "" {
		t.Fatalf("instance userHomeDir() read process environment: %q", got)
	}
	injected := New(Options{Paths: config.NewInstancePaths(t.TempDir()), UserHomeDir: "/injected/home", Sink: event.Discard})
	defer injected.Close()
	if got := injected.userHomeDir(); got != "/injected/home" {
		t.Fatalf("injected instance userHomeDir() = %q", got)
	}
	legacy := New(Options{Sink: event.Discard})
	defer legacy.Close()
	legacyWant, _ := os.UserHomeDir()
	if got := legacy.userHomeDir(); got != legacyWant {
		t.Fatalf("legacy userHomeDir() = %q, want %q", got, legacyWant)
	}
}
