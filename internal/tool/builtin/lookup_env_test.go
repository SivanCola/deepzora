package builtin

import "testing"

func TestLoginShellUsesInjectedEnvironmentLookup(t *testing.T) {
	t.Setenv("SHELL", "/definitely-missing-shell")
	if got := loginShellWithEnv(func(name string) string {
		if name == "SHELL" {
			return "/bin/sh"
		}
		return ""
	}); got != "/bin/sh" {
		t.Fatalf("loginShellWithEnv = %q, want /bin/sh", got)
	}
}
