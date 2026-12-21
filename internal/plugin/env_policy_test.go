package plugin

import (
	"strings"
	"testing"
)

func TestSpecProcessEnvPrefersInstanceBaseEnv(t *testing.T) {
	t.Setenv("DEEPZORA_PLUGIN_TEST_TOKEN", "inherit")
	instance := Spec{BaseEnv: []string{"PATH=/custom/bin", "INSTANCE_ONLY=1"}}
	env := strings.Join(specProcessEnv(instance), "\n")
	if !strings.Contains(env, "INSTANCE_ONLY=1") || strings.Contains(env, "DEEPZORA_PLUGIN_TEST_TOKEN=") {
		t.Fatalf("instance env = %q, want only BaseEnv", env)
	}
	if !strings.Contains(strings.Join(specProcessEnv(Spec{}), "\n"), "DEEPZORA_PLUGIN_TEST_TOKEN=inherit") {
		t.Fatal("legacy spec without BaseEnv should keep the process environment")
	}
}
