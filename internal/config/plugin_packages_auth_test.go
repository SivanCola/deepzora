package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestMergeInstalledPluginPackagesHonorsRecordedAuthorization(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "plugins", "authz")
	writeConfigTestFile(t, filepath.Join(root, pluginpkg.NativeManifest), `{
  "apiVersion": "deepzora.com/plugin/v2",
  "name": "authz",
  "version": "1.0.0",
  "contributes": {
    "skills": "skills",
    "mcpServers": {"helper": {"command": "bin/helper"}}
  }
}`)
	entry := pluginpkg.InstalledPlugin{
		Name: "authz", Root: "plugins/authz", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	warnings := MergeInstalledPluginPackagesAt(cfg, home, t.TempDir())
	if len(cfg.Plugins) != 0 {
		t.Fatalf("unauthorized plugin MCP servers merged: %#v", cfg.Plugins)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "does not cover current permission tier") {
		t.Fatalf("warnings missing authorization rejection: %#v", warnings)
	}

	entry.AuthorizedTier = "full_trust"
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	cfg = Default()
	warnings = MergeInstalledPluginPackagesAt(cfg, home, t.TempDir())
	if len(cfg.Plugins) != 1 || cfg.Plugins[0].Name != "helper" {
		t.Fatalf("authorized plugin MCP server missing: %#v warnings=%#v", cfg.Plugins, warnings)
	}
}
