package skillwatch

import (
	"os"
	"strings"
	"testing"
)

func TestHelperProcessEnvUsesInjectedEnvironment(t *testing.T) {
	t.Setenv("DEEPZORA_WATCH_HOST_ONLY", "host")
	env := helperProcessEnv(func() []string { return []string{"PATH=/instance/bin", "HOME=/instance/home"} })
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "DEEPZORA_WATCH_HOST_ONLY=") {
		t.Fatal("instance helper env leaked host environment")
	}
	if !strings.Contains(joined, "PATH=/instance/bin") || !strings.Contains(joined, watchHelperEnv+"=1") {
		t.Fatalf("instance helper env = %v, want instance PATH and helper marker", env)
	}
	legacy := strings.Join(helperProcessEnv(nil), "\n")
	if !strings.Contains(legacy, "DEEPZORA_WATCH_HOST_ONLY=host") {
		t.Fatal("legacy helper env should inherit process environment")
	}
	if _, ok := os.LookupEnv(watchHelperEnv); ok {
		t.Fatal("helperProcessEnv mutated process environment")
	}
}
