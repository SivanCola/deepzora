package control

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

const clipboardPolicyHelperFlag = "GO_WANT_DEEPZORA_CLIPBOARD_POLICY_HELPER"

func TestClipboardPolicyHelperProcess(t *testing.T) {
	if os.Getenv(clipboardPolicyHelperFlag) != "1" {
		return
	}
	token := os.Getenv("DEEPZORA_CLIPBOARD_POLICY_TOKEN")
	if token == "" {
		token = "none"
	}
	_, _ = fmt.Fprint(os.Stdout, token)
	os.Exit(0)
}

func clipboardHelperEnv() []string {
	env := []string{"PATH=/usr/bin:/bin", clipboardPolicyHelperFlag + "=1"}
	if root := os.Getenv("SYSTEMROOT"); root != "" {
		env = append(env, "SYSTEMROOT="+root)
	}
	return env
}

func TestClipboardToolUsesInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_CLIPBOARD_POLICY_TOKEN", "inherit")
	t.Setenv(clipboardPolicyHelperFlag, "1")
	args := []string{"-test.run=^TestClipboardPolicyHelperProcess$"}
	out, _, err := runClipboardToolWithEnv(clipboardHelperEnv, os.Args[0], args...)
	if err != nil {
		t.Fatalf("runClipboardToolWithEnv: %v", err)
	}
	if strings.TrimSpace(string(out)) != "none" {
		t.Fatalf("clipboard tool inherited token: %q", out)
	}
	legacy, _, err := runClipboardToolWithEnv(nil, os.Args[0], args...)
	if err != nil || strings.TrimSpace(string(legacy)) != "inherit" {
		t.Fatalf("legacy clipboard env = %q, %v; want inherit", legacy, err)
	}
}
