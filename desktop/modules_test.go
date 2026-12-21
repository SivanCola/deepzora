package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
)

func writeDesktopModuleMarker(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopModuleSelectionDefaultsToBaseCapabilities(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	selection := app.desktopModuleSelection()
	if !selection.CodingEnabled() {
		t.Fatal("preinstalled coding module is not enabled")
	}
	if selection.SchedulerEnabled() {
		t.Fatalf("scheduler enabled on a fresh desktop home")
	}
	if len(selection.States()) != len(modules.All) {
		t.Fatalf("module states = %+v", selection.States())
	}
}

func TestDesktopModuleSelectionMigratesLegacyMarkers(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	app := NewApp()
	selection := app.desktopModuleSelection()
	for _, id := range []modules.ID{modules.Coding, modules.Scheduler} {
		if !selection.Enabled(id) {
			t.Fatalf("legacy module %s was not migrated: %+v", id, selection.States())
		}
	}
}

func TestStartModuleBackgroundServicesOnlyStartsEnabledModules(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.ctx = ctx
	app.heartbeat = newHeartbeatEngine(app)

	app.startModuleBackgroundServices(app.desktopModuleSelection())
	if app.heartbeat.running {
		t.Fatal("scheduler started without scheduler module")
	}
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	t.Cleanup(func() {
		if app.heartbeat != nil {
			app.heartbeat.Stop()
		}
	})
	app.startModuleBackgroundServices(app.desktopModuleSelection())
	if !app.heartbeat.running {
		t.Fatal("scheduler module did not start heartbeat background task")
	}
	cancel()
}

func TestDesktopModulesViewReportsResolvedStates(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[modules]\nscheduler = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	views := app.Modules()
	if len(views) != len(modules.All) {
		t.Fatalf("Modules() returned %d entries, want %d", len(views), len(modules.All))
	}
	byID := map[string]ModuleView{}
	for _, view := range views {
		byID[view.ID] = view
	}
	if coding := byID["coding"]; !coding.Installed || !coding.Enabled || coding.Source != "builtin" {
		t.Fatalf("coding module view = %+v", coding)
	}
	if scheduler := byID["scheduler"]; !scheduler.Installed || scheduler.Enabled || scheduler.Source != "legacy" {
		t.Fatalf("narrowed scheduler view = %+v, want installed legacy but disabled", scheduler)
	}
}

func TestDesktopModuleResolverHonorsNarrowingConfig(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[modules]\nscheduler = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	if app.desktopModuleSelection().SchedulerEnabled() {
		t.Fatal("config did not narrow desktop module selection")
	}
}
