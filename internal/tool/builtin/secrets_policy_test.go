package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

func readFileOutput(t *testing.T, policy *secrets.Policy, dir, rel string) (string, error) {
	t.Helper()
	for _, item := range (Workspace{Dir: dir, Secrets: policy}).Tools("read_file") {
		if item.Name() != "read_file" {
			continue
		}
		args, err := json.Marshal(map[string]string{"path": rel})
		if err != nil {
			t.Fatal(err)
		}
		return item.Execute(context.Background(), args)
	}
	t.Fatal("read_file tool was not assembled")
	return "", nil
}

func TestWorkspaceSensitiveFileProtectionIsPerInstance(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret.pem"), []byte("private material"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := readFileOutput(t, secrets.NewPolicy(false, true, nil), dir, "secret.pem"); err == nil {
		t.Fatalf("protect_sensitive_files instance read a sensitive file: %q", got)
	}
	if got, err := readFileOutput(t, secrets.NewPolicy(false, false, nil), dir, "secret.pem"); err != nil || !strings.Contains(got, "private material") {
		t.Fatalf("unprotected instance read = %q, err = %v", got, err)
	}
}
