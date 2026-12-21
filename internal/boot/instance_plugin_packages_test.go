package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestInstanceBootMergesOnlyInstancePluginPackages(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	install := func(home, name, server, skill string) {
		t.Helper()
		root := filepath.Join(home, "plugins", name)
		skillDir := filepath.Join(root, "skills", skill)
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"` + name + `","version":"1.0.0","contributes":{"skills":"skills","mcpServers":{"` + server + `":{"command":"bin/helper"}}}}`
		if err := os.WriteFile(filepath.Join(root, pluginpkg.NativeManifest), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\ndescription: "+skill+" description\n---\nbody\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := pluginpkg.Upsert(home, pluginpkg.InstalledPlugin{Name: name, Root: filepath.Join("plugins", name), Version: "1.0.0", ManifestKind: "deepzora", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	install(globalHome, "global-pkg", "global-helper", "global-skill")
	install(instanceHome, "instance-pkg", "instance-helper", "instance-skill")
	cfg := instanceLifecycleConfig("openai")
	paths := config.NewInstancePaths(instanceHome)
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
		Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace,
		ConfigSnapshot: cfg, Sink: event.Discard,
	}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	defer res.Controller.Close()
	var instancePlugin, globalPlugin bool
	for _, p := range cfg.Plugins {
		switch p.Name {
		case "instance-helper":
			instancePlugin = true
		case "global-helper":
			globalPlugin = true
		}
	}
	if !instancePlugin || globalPlugin {
		t.Fatalf("instance boot plugin merge instance=%v global=%v", instancePlugin, globalPlugin)
	}
	var instanceSkill, globalSkill bool
	for _, sk := range res.Controller.AllSkills() {
		if strings.Contains(sk.Description, "instance-skill description") {
			instanceSkill = true
		}
		if strings.Contains(sk.Description, "global-skill description") {
			globalSkill = true
		}
	}
	if !instanceSkill || globalSkill {
		t.Fatalf("instance boot plugin skills instance=%v global=%v", instanceSkill, globalSkill)
	}
}
