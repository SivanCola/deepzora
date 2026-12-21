package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestDesktopPluginViewsSurfaceAuthorizationMismatch(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := config.DeepzoraHomeDir()
	root := filepath.Join(home, "plugins", "desktop-authz")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "apiVersion": "deepzora.com/plugin/v2",
  "name": "desktop-authz",
  "version": "1.0.0",
  "contributes": {
    "mcpServers": {"helper": {"command": "bin/helper"}}
  }
}`
	if err := os.WriteFile(filepath.Join(root, pluginpkg.NativeManifest), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := pluginpkg.InstalledPlugin{
		Name: "desktop-authz", Root: "plugins/desktop-authz", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	views := app.Plugins()
	if len(views) != 1 {
		t.Fatalf("Plugins() = %+v", views)
	}
	warnings := strings.Join(views[0].Warnings, "\n")
	if !strings.Contains(warnings, "does not cover current permission tier") || !strings.Contains(warnings, "full_trust") {
		t.Fatalf("Plugins() warnings = %q, want authorization mismatch", warnings)
	}
	doctor := app.PluginDoctor("desktop-authz")
	if doctor.Error != "" || !strings.Contains(strings.Join(doctor.Warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("PluginDoctor() = %+v, want retained authorization warning", doctor)
	}

	entry.AuthorizedTier = "bogus"
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	views = NewApp().Plugins()
	if len(views) != 1 || !strings.Contains(strings.Join(views[0].Warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("unknown authorization Plugins() warnings = %+v, want mismatch", views)
	}

	entry.AuthorizedTier = "full_trust"
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	views = NewApp().Plugins()
	if len(views) != 1 || strings.Contains(strings.Join(views[0].Warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("approved Plugins() warnings = %+v", views)
	}

	entry.AuthorizedTier = ""
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	views = NewApp().Plugins()
	if len(views) != 1 || strings.Contains(strings.Join(views[0].Warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("legacy unrecorded authorization must not warn: %+v", views)
	}
}
