package config

import (
	"path/filepath"
	"testing"
)

func TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup(t *testing.T) {
	t.Setenv("WP04_PLUGIN_ROOT_TOKEN", "host-sentinel")
	base := t.TempDir()
	pluginRoot := filepath.Join(base, "host-sentinel")
	cfg := Default()
	cfg.SetExpansionLookup(func(name string) string {
		if name == "WP04_PLUGIN_ROOT_TOKEN" {
			return "injected-token"
		}
		return ""
	})
	cfg.Skills.Paths = []string{filepath.Join(base, "${WP04_PLUGIN_ROOT_TOKEN}")}
	cfg.addPluginSkillRoot(pluginRoot, "instance-pkg", false)
	foundRoot := false
	for _, p := range cfg.Skills.Paths {
		if p == pluginRoot {
			foundRoot = true
		}
	}
	if !foundRoot {
		t.Fatalf("plugin skill root not appended; host process env was used for dedup: %v", cfg.Skills.Paths)
	}
	if owners := cfg.PluginPackageSkillOwners()[CanonicalSkillPath(pluginRoot)]; len(owners) != 1 || owners[0] != "instance-pkg" {
		t.Fatalf("plugin skill owners = %v", cfg.PluginPackageSkillOwners())
	}

	cfg2 := Default()
	cfg2.SetExpansionLookup(func(string) string { return "" })
	cfg2.Skills.Paths = []string{"~/plugins/skills"}
	tildeRoot := filepath.Join(t.TempDir(), "skills")
	cfg2.addPluginSkillRoot(tildeRoot, "tilde-pkg", false)
	foundTildeRoot := false
	for _, p := range cfg2.Skills.Paths {
		if p == tildeRoot {
			foundTildeRoot = true
		}
	}
	if !foundTildeRoot {
		t.Fatalf("tilde comparison consumed host home or dropped plugin root: %v", cfg2.Skills.Paths)
	}
}
