package gitcmd

import (
	"context"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestCommandUsesInstancePolicyFromContext(t *testing.T) {
	t.Setenv("DEEPZORA_GIT_POLICY_TOKEN", "inherit")
	ctx := secrets.WithPolicy(context.Background(), secrets.NewPolicy(true, false, nil))
	cmd := newCommand(ctx, []string{"version"}, nil)
	env := strings.Join(cmd.Env, "\n")
	if strings.Contains(env, "DEEPZORA_GIT_POLICY_TOKEN=") {
		t.Fatal("git subprocess inherited a credential-like variable despite the instance filter")
	}
	if !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") || !strings.Contains(env, "GIT_OPTIONAL_LOCKS=0") {
		t.Fatalf("git hardening variables missing from %q", env)
	}
	legacy := strings.Join(newCommand(context.Background(), []string{"version"}, nil).Env, "\n")
	if !strings.Contains(legacy, "DEEPZORA_GIT_POLICY_TOKEN=inherit") {
		t.Fatal("legacy context should keep the process environment")
	}
}
