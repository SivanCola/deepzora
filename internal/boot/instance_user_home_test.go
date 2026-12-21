package boot

import (
	"os"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceUserHomeDirUsesInjectedLookup(t *testing.T) {
	legacyWant, _ := os.UserHomeDir()
	if got := (Options{}).userHomeDir(); got != legacyWant {
		t.Fatalf("legacy userHomeDir() = %q, want %q", got, legacyWant)
	}
	instance := Options{Paths: config.NewInstancePaths(t.TempDir())}
	if got := instance.userHomeDir(); got != "" {
		t.Fatalf("instance userHomeDir() read host environment: %q", got)
	}
	injected := Options{
		Paths: config.NewInstancePaths(t.TempDir()),
		LookupEnv: func(name string) string {
			return map[string]string{"HOME": "/injected/home", "USERPROFILE": "/injected/profile"}[name]
		},
	}
	if got := injected.userHomeDir(); got != "/injected/profile" && got != "/injected/home" {
		t.Fatalf("instance injected userHomeDir() = %q", got)
	}
	unset := Options{
		Paths:     config.NewInstancePaths(t.TempDir()),
		LookupEnv: func(string) string { return "" },
	}
	if got := unset.userHomeDir(); got != "" {
		t.Fatalf("instance empty userHomeDir() = %q, want empty", got)
	}
}
