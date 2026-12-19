package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestMergeInstalledPluginPackagesAtUsesExplicitHome(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	writePkg := func(home, name, server string) string {
		t.Helper()
		root := filepath.Join(home, "plugins", name)
		if err := os.MkdirAll(filepath.Join(root, "skills"), 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"` + name + `","version":"1.0.0","contributes":{"skills":"skills","mcpServers":{"` + server + `":{"command":"bin/helper"}}}}`
		if err := os.WriteFile(filepath.Join(root, pluginpkg.NativeManifest), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := pluginpkg.Upsert(home, pluginpkg.InstalledPlugin{Name: name, Root: filepath.Join("plugins", name), Version: "1.0.0", ManifestKind: "deepzora", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		return root
	}
	_ = writePkg(globalHome, "global-pkg", "global-helper")
	instanceRoot := writePkg(instanceHome, "instance-pkg", "instance-helper")
	cfg := Default()
	_ = MergeInstalledPluginPackagesAt(cfg, instanceHome, workspace)
	var instanceFound, globalFound bool
	for _, p := range cfg.Plugins {
		switch p.Name {
		case "instance-helper":
			instanceFound = true
		case "global-helper":
			globalFound = true
		}
	}
	if !instanceFound || globalFound {
		t.Fatalf("merged plugins instance=%v global=%v; want instance only", instanceFound, globalFound)
	}
	if owner, ok := cfg.PluginPackageOwner("instance-helper"); !ok || owner != "instance-pkg" {
		t.Fatalf("instance plugin owner = %q, %v", owner, ok)
	}
	foundRoot := false
	for _, p := range cfg.Skills.Paths {
		if strings.HasPrefix(p, instanceRoot) {
			foundRoot = true
		}
		if strings.HasPrefix(p, globalHome) {
			t.Fatalf("instance merge loaded global skill root %q", p)
		}
	}
	if !foundRoot {
		t.Fatalf("instance plugin skill root missing: %v", cfg.Skills.Paths)
	}
}
