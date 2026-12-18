package lsp

import (
	"strings"
	"testing"
)

func TestManagerUsesInjectedProcessEnv(t *testing.T) {
	t.Setenv("DEEPZORA_LSP_SECRET_TOKEN", "inherit")
	m := NewManagerWithEnv(t.TempDir(), nil, func() []string {
		return []string{"PATH=/custom/bin", "CUSTOM_ONLY=1"}
	})
	env := strings.Join(m.clientEnv(), "\n")
	if !strings.Contains(env, "CUSTOM_ONLY=1") || strings.Contains(env, "DEEPZORA_LSP_SECRET_TOKEN=") {
		t.Fatalf("clientEnv = %q, want injected environment only", env)
	}
	legacy := NewManager(t.TempDir(), nil)
	if !strings.Contains(strings.Join(legacy.clientEnv(), "\n"), "PATH=") {
		t.Fatal("legacy manager should keep using the process environment")
	}
}
