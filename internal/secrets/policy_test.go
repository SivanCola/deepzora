package secrets

import (
	"strings"
	"testing"
)

func TestInstancePoliciesDoNotShareCredentialKeys(t *testing.T) {
	t.Setenv("DEEPZORA_POLICY_TEST_KEY_A", "first")
	t.Setenv("DEEPZORA_POLICY_TEST_KEY_B", "second")
	t.Setenv("DEEPZORA_POLICY_TEST_PLAIN_TOKEN", "plain")
	a := NewPolicy(false, false, []string{"DEEPZORA_POLICY_TEST_KEY_A"})
	b := NewPolicy(true, true, []string{"DEEPZORA_POLICY_TEST_KEY_B"})

	envA := strings.Join(a.ProcessEnv(), "\n")
	if strings.Contains(envA, "DEEPZORA_POLICY_TEST_KEY_A=") {
		t.Fatal("policy A exposed its own credential key")
	}
	if !strings.Contains(envA, "DEEPZORA_POLICY_TEST_KEY_B=second") {
		t.Fatal("policy A stripped another instance's credential key")
	}
	if !strings.Contains(envA, "DEEPZORA_POLICY_TEST_PLAIN_TOKEN=plain") {
		t.Fatal("policy A filtered credential-like keys while filter_subprocess_env is off")
	}

	envB := strings.Join(b.ProcessEnv(), "\n")
	if strings.Contains(envB, "DEEPZORA_POLICY_TEST_KEY_B=") {
		t.Fatal("policy B exposed its own credential key")
	}
	if strings.Contains(envB, "DEEPZORA_POLICY_TEST_PLAIN_TOKEN=") {
		t.Fatal("policy B did not filter credential-like keys while filter_subprocess_env is on")
	}
}
