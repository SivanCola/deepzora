package capdiag_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/capdiag"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestCollectPluginAuthorizationMismatch(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	pluginRoot := filepath.Join(home, "plugins", "guarded")
	if err := os.MkdirAll(pluginRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"guarded","version":"1.0.0","contributes":{"mcpServers":{"helper":{"command":"bin/helper"}}}}`
	if err := os.WriteFile(filepath.Join(pluginRoot, pluginpkg.NativeManifest), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pluginpkg.Upsert(home, pluginpkg.InstalledPlugin{
		Name: "guarded", Root: "plugins/guarded", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}); err != nil {
		t.Fatal(err)
	}
	report := capdiag.Collect(capdiag.Options{
		Root:            workspace,
		HomeDir:         home,
		DeepzoraHomeDir: home,
		Live:            false,
	})
	var found *capdiag.PluginPackageInfo
	for i := range report.Plugins.Packages {
		if report.Plugins.Packages[i].Name == "guarded" {
			found = &report.Plugins.Packages[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("plugin package missing from diagnostics: %+v", report.Plugins.Packages)
	}
	if found.Status != "unauthorized" {
		t.Fatalf("plugin status = %q, want unauthorized", found.Status)
	}
	if !strings.Contains(strings.Join(found.Warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("plugin warnings = %v, want authorization mismatch", found.Warnings)
	}
	foundIssue := false
	for _, issue := range report.Issues {
		if issue.Code == "plugin.authorization_mismatch" && issue.Subsystem == "plugins" && issue.Name == "guarded" && issue.Severity == "warning" {
			foundIssue = true
		}
	}
	if !foundIssue {
		t.Fatalf("missing plugin.authorization_mismatch issue: %+v", report.Issues)
	}
}
