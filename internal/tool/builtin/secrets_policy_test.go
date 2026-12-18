package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func runBashOutput(t *testing.T, policy *secrets.Policy, command string) string {
	t.Helper()
	for _, item := range (Workspace{Dir: t.TempDir(), Secrets: policy}).Tools("bash") {
		if item.Name() != "bash" {
			continue
		}
		args, err := json.Marshal(map[string]string{"command": command})
		if err != nil {
			t.Fatal(err)
		}
		out, err := item.Execute(context.Background(), args)
		if err != nil {
			t.Fatalf("bash execute: %v", err)
		}
		return strings.TrimSpace(out)
	}
	t.Fatal("bash tool was not assembled")
	return ""
}

func TestWorkspaceSecretPoliciesAreIndependentPerInstance(t *testing.T) {
	t.Setenv("DEEPZORA_POLICY_SECRET_TOKEN", "inherit-token")
	t.Setenv("DEEPZORA_POLICY_CUSTOM_A", "stored-a")
	t.Setenv("DEEPZORA_POLICY_CUSTOM_B", "stored-b")
	command := `printf '%s|%s|%s' "${DEEPZORA_POLICY_SECRET_TOKEN:-missing}" "${DEEPZORA_POLICY_CUSTOM_A:-missing}" "${DEEPZORA_POLICY_CUSTOM_B:-missing}"`
	if got := runBashOutput(t, secrets.NewPolicy(false, false, []string{"DEEPZORA_POLICY_CUSTOM_A"}), command); got != "inherit-token|missing|stored-b" {
		t.Fatalf("policy A env = %q, want inherit-token|missing|stored-b", got)
	}
	if got := runBashOutput(t, secrets.NewPolicy(true, false, []string{"DEEPZORA_POLICY_CUSTOM_B"}), command); got != "missing|stored-a|missing" {
		t.Fatalf("policy B env = %q, want missing|stored-a|missing", got)
	}
}
