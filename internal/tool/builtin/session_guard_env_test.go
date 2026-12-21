package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionGuardHintPathsUseInjectedLookup(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	stateRoot := filepath.Join(hostHome, ".deepzora")
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := NewSessionDataGuard(stateRoot, nil)
	legacyHasHomeForm := false
	for _, needle := range legacy.hintNeedles {
		if strings.Contains(needle, "~/.deepzora/") {
			legacyHasHomeForm = true
		}
	}
	if !legacyHasHomeForm {
		t.Fatalf("legacy guard did not abbreviate host home: %v", legacy.hintNeedles)
	}
	isolated := NewSessionDataGuardWithEnv(stateRoot, nil, func(string) string { return "" })
	for _, needle := range isolated.hintNeedles {
		if strings.Contains(needle, "~/.deepzora/") || strings.Contains(needle, "$home/") || strings.Contains(needle, "${home}/") {
			t.Fatalf("instance guard abbreviated host home without injection: %v", isolated.hintNeedles)
		}
	}
	injected := NewSessionDataGuardWithEnv(stateRoot, nil, func(name string) string {
		if name == "HOME" {
			return hostHome
		}
		return ""
	})
	injectedHasHomeForm := false
	for _, needle := range injected.hintNeedles {
		if strings.Contains(needle, "~/.deepzora/") {
			injectedHasHomeForm = true
		}
	}
	if !injectedHasHomeForm {
		t.Fatalf("injected guard did not abbreviate injected home: %v", injected.hintNeedles)
	}
}
