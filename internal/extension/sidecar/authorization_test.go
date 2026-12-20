package sidecar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestLoadRuntimePackagesHonorsRecordedAuthorization(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "plugins", "rtauth")
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "apiVersion": "deepzora.com/plugin/v2",
  "name": "rtauth",
  "version": "1.0.0",
  "runtime": {"command": "${DEEPZORA_PLUGIN_ROOT}/bin/sidecar"}
}`
	if err := os.WriteFile(filepath.Join(root, pluginpkg.NativeManifest), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := pluginpkg.InstalledPlugin{
		Name: "rtauth", Root: "plugins/rtauth", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	packages, warnings := LoadRuntimePackages(home)
	if len(packages) != 0 {
		t.Fatalf("unauthorized runtime package loaded: %+v", packages)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("warnings missing authorization rejection: %#v", warnings)
	}

	entry.AuthorizedTier = "full_trust"
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	packages, warnings = LoadRuntimePackages(home)
	if len(packages) != 1 || packages[0].Installed.Name != "rtauth" {
		t.Fatalf("authorized runtime package missing: %+v warnings=%#v", packages, warnings)
	}
}
