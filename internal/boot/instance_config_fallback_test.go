package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	globalCfg := config.Default()
	globalCfg.DefaultModel = "global-sentinel/g"
	globalCfg.Providers = []config.ProviderEntry{{Name: "global-sentinel", Kind: "openai", Model: "g", Models: []string{"g"}, BaseURL: "http://127.0.0.1:2/v1"}}
	if err := os.MkdirAll(globalHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := globalCfg.SaveTo(filepath.Join(globalHome, "config.toml")); err != nil {
		t.Fatal(err)
	}
	paths := config.NewInstancePaths(instanceHome)
	_, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
	}))
	if err == nil || !strings.Contains(err.Error(), "instance config") {
		t.Fatalf("missing instance config BuildRuntime error = %v, want fail-closed instance config error", err)
	}
	t.Setenv("WP04_BOOT_EXPAND", "from-host")
	if err := os.WriteFile(paths.CredentialsPath, []byte("WP04_BOOT_EXPAND=from-dotenv\n"), 0o600); err != nil {
		t.Fatalf("write instance dotenv: %v", err)
	}
	skillDir := filepath.Join(instanceHome, "skills-from-dotenv")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("create instance skill root: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "dotenv-skill.md"), []byte("---\ndescription: dotenv skill\n---\nplaybook"), 0o600); err != nil {
		t.Fatalf("write instance skill: %v", err)
	}
	instanceCfg := config.Default()
	instanceCfg.DefaultModel = "instance/instance-model"
	instanceCfg.Providers = []config.ProviderEntry{{Name: "instance", Kind: "openai", Model: "instance-model", Models: []string{"instance-model"}, BaseURL: "http://127.0.0.1:3/v1"}}
	instanceCfg.Skills.Paths = []string{filepath.Join(instanceHome, "skills-${WP04_BOOT_EXPAND}")}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("write instance config: %v", err)
	}
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
	}))
	if err != nil {
		t.Fatalf("instance config BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	if got := res.Controller.ModelRef(); got != "instance/instance-model" {
		t.Fatalf("instance model ref = %q, want instance/instance-model", got)
	}
	foundDotenvSkill := false
	for _, sk := range res.Controller.AllSkills() {
		if sk.Name == "dotenv-skill" {
			foundDotenvSkill = true
		}
	}
	if !foundDotenvSkill {
		t.Fatalf("instance config expansion did not use instance .env: skills=%+v", res.Controller.AllSkills())
	}
	hostSkillDir := filepath.Join(instanceHome, "skills-from-host")
	if err := os.MkdirAll(hostSkillDir, 0o755); err != nil {
		t.Fatalf("create host skill root: %v", err)
	}
	if err := os.WriteFile(filepath.Join(hostSkillDir, "host-skill.md"), []byte("---\ndescription: host skill\n---\nplaybook"), 0o600); err != nil {
		t.Fatalf("write host skill: %v", err)
	}
	instanceCfg.Skills.Paths = []string{filepath.Join(instanceHome, "skills-${WP04_BOOT_EXPAND}")}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("rewrite instance config: %v", err)
	}
	res2, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
		LookupEnv: func(name string) string {
			if name == "WP04_BOOT_EXPAND" {
				return "from-lookup"
			}
			return ""
		},
	}))
	if err != nil {
		t.Fatalf("instance config BuildRuntime with lookup: %v", err)
	}
	defer res2.Controller.Close()
	foundLookupSkill, foundHostSkill := false, false
	for _, sk := range res2.Controller.AllSkills() {
		if sk.Name == "host-skill" {
			foundHostSkill = true
		}
		if sk.Name == "dotenv-skill" {
			foundLookupSkill = true
		}
	}
	if foundHostSkill {
		t.Fatal("instance config expansion read host process environment")
	}
	if foundLookupSkill {
		t.Fatal("injected LookupEnv did not override instance .env")
	}
}

func TestInstanceConfigSnapshotBindsInstanceExpansionLookup(t *testing.T) {
	t.Setenv("WP04_SNAPSHOT_TOKEN", "host-sentinel")
	paths := config.NewInstancePaths(t.TempDir())
	cfg := config.Default()
	cfg.Plugins = []config.PluginEntry{{
		Name: "snapshot-env", Type: "stdio", Command: "echo",
		Env: map[string]string{"TOKEN": "${WP04_SNAPSHOT_TOKEN}"},
	}}
	lookup := func(name string) string {
		if name == "WP04_SNAPSHOT_TOKEN" {
			return "instance-token"
		}
		return ""
	}
	resolved, _, err := resolveBuildSelection(t.TempDir(), Options{
		Paths: paths, ConfigSnapshot: cfg, LookupEnv: lookup,
	})
	if err != nil {
		t.Fatalf("resolveBuildSelection: %v", err)
	}
	if resolved.ExpansionLookup() == nil {
		t.Fatal("instance ConfigSnapshot was left with process-global expansion")
	}
	if got := resolved.Plugins[0].ExpandedPlugin().Env["TOKEN"]; got != "instance-token" {
		t.Fatalf("plugin expansion = %q, want instance-token", got)
	}

	bound := config.Default()
	bound.SetExpansionLookup(func(name string) string {
		if name == "WP04_SNAPSHOT_TOKEN" {
			return "caller-token"
		}
		return ""
	})
	// Append the entry after the lookup was bound: resolveBuildSelection must
	// resync it so the late entry cannot read host process env.
	bound.Plugins = []config.PluginEntry{{
		Name: "snapshot-env", Type: "stdio", Command: "echo",
		Env: map[string]string{"TOKEN": "${WP04_SNAPSHOT_TOKEN}"},
	}}
	resolvedBound, _, err := resolveBuildSelection(t.TempDir(), Options{
		Paths: paths, ConfigSnapshot: bound, LookupEnv: lookup,
	})
	if err != nil {
		t.Fatalf("resolveBuildSelection bound: %v", err)
	}
	if got := resolvedBound.Plugins[0].ExpandedPlugin().Env["TOKEN"]; got != "caller-token" {
		t.Fatalf("caller-bound lookup was overwritten: %q", got)
	}
}
