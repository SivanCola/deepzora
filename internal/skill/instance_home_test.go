package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkipUserHomeConventionsDoesNotReadProcessHome(t *testing.T) {
	t.Setenv("HOME", "/sentinel-host-home")
	t.Setenv("USERPROFILE", "/sentinel-host-home")
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	workspace := t.TempDir()
	store := New(Options{
		DeepzoraHomeDir:         t.TempDir(),
		ProjectRoot:             workspace,
		CustomPaths:             []string{"~/skills", "relative-skills"},
		SkipUserHomeConventions: true,
	})
	if store.homeDir != "" {
		t.Fatalf("instance skill store read process home: %q", store.homeDir)
	}
	if len(store.customPaths) != 1 || store.customPaths[0] != filepath.Join(workspace, "relative-skills") {
		t.Fatalf("instance custom paths = %v, want only workspace-relative root", store.customPaths)
	}
	bare := New(Options{ProjectRoot: workspace, SkipUserHomeConventions: true})
	if bare.deepzoraHomeDir != "" {
		t.Fatalf("instance skill store without DeepzoraHomeDir read global DEEPZORA_HOME: %q", bare.deepzoraHomeDir)
	}
	if bare.deepzoraHomeDir == globalHome {
		t.Fatalf("instance skill store leaked global home %q", globalHome)
	}
	if _, err := bare.CreateWithContent("bare-skill", ScopeGlobal, "---\ndescription: bare\n---\nbody"); err == nil {
		t.Fatal("bare instance skill store created a global skill without a home")
	}
	if _, err := os.Stat(filepath.Join(workspace, ".deepzora", "skills", "bare-skill")); !os.IsNotExist(err) {
		t.Fatalf("bare instance skill store wrote relative cwd skill: %v", err)
	}
	partialHome := t.TempDir()
	partial := New(Options{HomeDir: partialHome, ProjectRoot: workspace, SkipUserHomeConventions: true})
	if _, err := partial.CreateWithContent("partial-skill", ScopeGlobal, "---\ndescription: partial\n---\nbody"); err == nil {
		t.Fatal("instance store with injected user home but no DeepzoraHomeDir wrote a global skill")
	}
	if _, err := os.Stat(filepath.Join(partialHome, ".deepzora", "skills", "partial-skill")); !os.IsNotExist(err) {
		t.Fatalf("partial instance skill store wrote host user home global skill: %v", err)
	}
	instanceHome := t.TempDir()
	scoped := New(Options{DeepzoraHomeDir: instanceHome, ProjectRoot: workspace, SkipUserHomeConventions: true})
	created, err := scoped.CreateWithContent("scoped-skill", ScopeGlobal, "---\ndescription: scoped\n---\nbody")
	if err != nil {
		t.Fatalf("instance skill create: %v", err)
	}
	if want := filepath.Join(instanceHome, SkillsDirname, "scoped-skill", SkillFile); created != want {
		t.Fatalf("instance skill path = %q, want %q", created, want)
	}
	injectedHome := t.TempDir()
	injected := New(Options{
		DeepzoraHomeDir:         t.TempDir(),
		HomeDir:                 injectedHome,
		ProjectRoot:             workspace,
		CustomPaths:             []string{"~/skills"},
		SkipUserHomeConventions: true,
	})
	if injected.homeDir != injectedHome {
		t.Fatalf("injected skill store home = %q", injected.homeDir)
	}
	if len(injected.customPaths) != 1 || injected.customPaths[0] != filepath.Join(injectedHome, "skills") {
		t.Fatalf("injected custom paths = %v, want injected home skills root", injected.customPaths)
	}
	pluginRoot := filepath.Join(t.TempDir(), "plugin-skills")
	if err := os.MkdirAll(pluginRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP04_SKILL_PLUGIN_ENV", pluginRoot)
	canonicalRoot := canonicalSkillPathNoHost(pluginRoot)
	instance := New(Options{
		DeepzoraHomeDir:         t.TempDir(),
		ProjectRoot:             workspace,
		CustomPaths:             []string{pluginRoot},
		PluginPaths:             map[string][]string{"${WP04_SKILL_PLUGIN_ENV}": {"pkg"}},
		SkipUserHomeConventions: true,
	})
	if _, ok := instance.pluginPaths[canonicalRoot]; ok {
		t.Fatalf("instance skill store expanded plugin path with host env: %v", instance.pluginPaths)
	}
	legacy := New(Options{
		ProjectRoot: workspace,
		CustomPaths: []string{pluginRoot},
		PluginPaths: map[string][]string{"${WP04_SKILL_PLUGIN_ENV}": {"pkg"}},
	})
	if owners := legacy.pluginPaths[canonicalRoot]; len(owners) != 1 || owners[0] != "pkg" {
		t.Fatalf("legacy skill store plugin path expansion = %v, want pkg under %q", legacy.pluginPaths, canonicalRoot)
	}
}
