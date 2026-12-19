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

	// The candidate passed into dedup must also be canonicalized with the
	// instance lookup; the host process env value must never decide whether a
	// root is a duplicate.
	cfg3 := Default()
	cfg3.SetExpansionLookup(func(name string) string {
		if name == "WP04_PLUGIN_ROOT_TOKEN" {
			return "injected-token"
		}
		return ""
	})
	cfg3.Skills.Paths = []string{filepath.Join(base, "injected-token")}
	if !cfg3.stringSliceContainsPath(cfg3.Skills.Paths, filepath.Join(base, "${WP04_PLUGIN_ROOT_TOKEN}")) {
		t.Fatalf("candidate dedup used host process env: %v", cfg3.Skills.Paths)
	}
	if cfg3.stringSliceContainsPath(cfg3.Skills.Paths, filepath.Join(base, "host-sentinel")) {
		t.Fatalf("candidate dedup treated host sentinel path as duplicate: %v", cfg3.Skills.Paths)
	}
}
