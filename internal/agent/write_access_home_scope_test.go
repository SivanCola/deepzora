package agent

import (
	"context"
	"os"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
)

func TestDisableUserHomeFallbackKeepsInstanceHomeEmpty(t *testing.T) {
	t.Setenv("HOME", "/sentinel-host-home")
	t.Setenv("USERPROFILE", "/sentinel-host-home")
	isolated := New(nil, nil, NewSession(""), Options{DisableUserHomeFallback: true}, event.Discard)
	if got := isolated.homeDir(); got != "" {
		t.Fatalf("isolated agent homeDir read process home: %q", got)
	}
	legacy := New(nil, nil, NewSession(""), Options{}, event.Discard)
	want, _ := os.UserHomeDir()
	if got := legacy.homeDir(); got != want {
		t.Fatalf("legacy agent homeDir = %q, want %q", got, want)
	}
	runner := NewSubagentRunner(SubagentRunnerOptions{
		DisableUserHomeFallback: true,
	})
	child := runner.subagentOptions(context.Background(), 1, nil, 0, 1, "", nil)
	if !child.DisableUserHomeFallback {
		t.Fatal("subagent options did not retain DisableUserHomeFallback")
	}
	if child.HomeDir != "" {
		t.Fatalf("subagent HomeDir = %q, want empty", child.HomeDir)
	}
}
