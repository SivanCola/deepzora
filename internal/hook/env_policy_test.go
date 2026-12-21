package hook

import (
	"context"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestHookProcessEnvUsesInstancePolicyFromContext(t *testing.T) {
	t.Setenv("DEEPZORA_HOOK_POLICY_TOKEN", "inherit")
	ctx := secrets.WithPolicy(context.Background(), secrets.NewPolicy(true, false, nil))
	if env := strings.Join(hookProcessEnv(ctx), "\n"); strings.Contains(env, "DEEPZORA_HOOK_POLICY_TOKEN=") {
		t.Fatal("hook subprocess inherited credential-like variable despite instance filter")
	}
	if env := strings.Join(hookProcessEnv(context.Background()), "\n"); !strings.Contains(env, "DEEPZORA_HOOK_POLICY_TOKEN=inherit") {
		t.Fatal("legacy hook context should keep the process environment")
	}
	options := RuntimeOptions{ProcessEnv: secrets.NewPolicy(true, false, nil).ProcessEnv}
	if env := strings.Join(hookRuntimeEnv(context.Background(), options), "\n"); strings.Contains(env, "DEEPZORA_HOOK_POLICY_TOKEN=") {
		t.Fatal("bound hook runner policy inherited credential-like variable under background context")
	}
	if env := strings.Join(hookRuntimeEnv(context.Background(), RuntimeOptions{}), "\n"); !strings.Contains(env, "DEEPZORA_HOOK_POLICY_TOKEN=inherit") {
		t.Fatal("legacy hook runtime options should keep the process environment")
	}
}
