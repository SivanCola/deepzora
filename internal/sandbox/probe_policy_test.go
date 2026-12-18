//go:build !windows

package sandbox

import (
	"testing"
)

func TestProbeExecutableWithEnvUsesInstancePolicy(t *testing.T) {
	t.Setenv("DEEPZORA_SANDBOX_POLICY_TOKEN", "inherit")
	script := `test -z "${DEEPZORA_SANDBOX_POLICY_TOKEN:-}"`
	if !probeExecutableWithEnv("/bin/sh", func() []string { return []string{"PATH=/usr/bin:/bin"} }, "-c", script) {
		t.Fatal("probe with instance env still saw the inherited credential-like variable")
	}
	if probeExecutableWithEnv("/bin/sh", nil, "-c", script) {
		t.Fatal("legacy probe should inherit the process environment")
	}
}
