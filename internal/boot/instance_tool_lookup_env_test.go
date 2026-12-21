package boot

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceToolLookupEnvDefaultsToEmpty(t *testing.T) {
	if got := (Options{}).toolLookupEnv(); got != nil {
		t.Fatal("legacy options changed process environment lookup")
	}
	instance := Options{Paths: config.NewInstancePaths(t.TempDir())}
	lookup := instance.toolLookupEnv()
	if lookup == nil {
		t.Fatal("instance options have no injected tool environment lookup")
	}
	if got := lookup("SHELL"); got != "" {
		t.Fatalf("instance tool lookup SHELL = %q, want empty", got)
	}
	custom := Options{Paths: config.NewInstancePaths(t.TempDir()), LookupEnv: func(name string) string { return "/bin/sh" }}
	if got := custom.toolLookupEnv()("SHELL"); got != "/bin/sh" {
		t.Fatalf("explicit LookupEnv overridden: %q", got)
	}
}
