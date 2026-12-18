package environment

import (
	"context"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestProbeProcessEnvUsesInstancePolicyFromContext(t *testing.T) {
	t.Setenv("DEEPZORA_PROBE_POLICY_TOKEN", "inherit")
	ctx := secrets.WithPolicy(context.Background(), secrets.NewPolicy(true, false, nil))
	if env := strings.Join(probeProcessEnv(ctx), "\n"); strings.Contains(env, "DEEPZORA_PROBE_POLICY_TOKEN=") {
		t.Fatal("environment probe inherited credential-like variable despite instance filter")
	}
	if env := strings.Join(probeProcessEnv(context.Background()), "\n"); !strings.Contains(env, "DEEPZORA_PROBE_POLICY_TOKEN=inherit") {
		t.Fatal("legacy probe context should keep the process environment")
	}
}
