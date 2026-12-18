package control

import (
	"strings"
	"testing"
)

func TestClipboardToolUsesInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_CLIPBOARD_POLICY_TOKEN", "inherit")
	script := `printf '%s' "${DEEPZORA_CLIPBOARD_POLICY_TOKEN:-none}"`
	out, _, err := runClipboardToolWithEnv(func() []string { return []string{"PATH=/usr/bin:/bin"} }, "/bin/sh", "-c", script)
	if err != nil {
		t.Fatalf("runClipboardToolWithEnv: %v", err)
	}
	if strings.TrimSpace(string(out)) != "none" {
		t.Fatalf("clipboard tool inherited token: %q", out)
	}
	legacy, _, err := runClipboardToolWithEnv(nil, "/bin/sh", "-c", script)
	if err != nil || strings.TrimSpace(string(legacy)) != "inherit" {
		t.Fatalf("legacy clipboard env = %q, %v; want inherit", legacy, err)
	}
}
