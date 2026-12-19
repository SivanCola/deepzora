package environment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbeHomeUsesInjectedEnvironmentLookup(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	shellPath := filepath.Join(hostHome, "bin", "zsh")
	legacy := FormatSection(nil, "test/os", shellPath, map[string]string{"go": "~/bin/go"})
	if !strings.Contains(legacy, "- Shell: ~/bin/zsh") || !strings.Contains(legacy, "- go: ~/bin/go") {
		t.Fatalf("legacy format did not redact host home: %q", legacy)
	}
	isolated := FormatSectionWithLookup(nil, "test/os", shellPath, map[string]string{"go": "~/bin/go"}, func(string) string { return "" })
	if strings.Contains(isolated, "~/bin/zsh") {
		t.Fatalf("instance format redacted host home without injection: %q", isolated)
	}
	if !strings.Contains(isolated, filepath.ToSlash(shellPath)) {
		t.Fatalf("instance format did not keep absolute shell path: %q", isolated)
	}
	if !strings.Contains(isolated, "- go: ~/bin/go") {
		t.Fatalf("instance format rewrote override without injected home: %q", isolated)
	}
	injected := FormatSectionWithLookup(nil, "test/os", shellPath, map[string]string{"go": "~/bin/go"}, func(name string) string {
		if name == "HOME" {
			return hostHome
		}
		return ""
	})
	if !strings.Contains(injected, "- Shell: ~/bin/zsh") || !strings.Contains(injected, "- go: ~/bin/go") {
		t.Fatalf("injected format did not use injected home: %q", injected)
	}
	if got := expandHome("~/bin/go", func(string) string { return "" }); got != "~/bin/go" {
		t.Fatalf("instance expandHome read process home: %q", got)
	}
	if got := expandHome("~/bin/go", func(name string) string {
		if name == "HOME" {
			return "/injected/home"
		}
		return ""
	}); got != filepath.Join("/injected/home", "bin", "go") {
		t.Fatalf("injected expandHome = %q", got)
	}
	if err := os.WriteFile(filepath.Join(hostHome, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}
