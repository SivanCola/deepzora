package service

import (
	"context"
	"errors"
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
	for _, id := range []modules.ID{modules.Browser, modules.Team, modules.Scheduler, modules.Bots} {
		if selection.Enabled(id) {
			t.Fatalf("%s enabled on a fresh desktop home", id)
		}
	}
	if err := app.ConnectBotChannel("missing"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("ConnectBotChannel error = %v, want ErrDesktopModuleDisabled", err)
	}
}

func TestDesktopModuleSelectionMigratesLegacyMarkers(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "team", "roster.json"), `{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}`)
	writeDesktopModuleMarker(t, filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	writeDesktopModuleMarker(t, filepath.Join(state, "browser", "operations-v1.json"), `{"version":1,"operations":{"op-1":{"id":"op-1","state":"executed"}}}`)
	writeDesktopModuleMarker(t, filepath.Join(home, "bot-channels", "connections.json"), `[{"id":"bot-1","name":"Bot","provider":"telegram"}]`)
	app := NewApp()
	selection := app.desktopModuleSelection()
	for _, id := range []modules.ID{modules.Coding, modules.Browser, modules.Team, modules.Scheduler, modules.Bots} {
		if !selection.Enabled(id) {
			t.Fatalf("legacy module %s was not migrated: %+v", id, selection.States())
		}
	}
	// Bots are enabled with team identity, so the API gate allows the call and
	// reports the missing connection instead of the module error.
	err := app.ConnectBotChannel("missing")
	if err == nil || errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("ConnectBotChannel with migrated bots = %v", err)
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
	app.teamState.mu.Lock()
	teamDone := app.teamState.done
	app.teamState.mu.Unlock()
	if teamDone != nil {
		t.Fatal("team host started without team module")
	}

	// Ordinary scheduled tasks do not require installing team.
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
	app.teamState.mu.Lock()
	teamDone = app.teamState.done
	app.teamState.mu.Unlock()
	if teamDone != nil {
		t.Fatal("enabling scheduler forced the team module to start")
	}

	// Team module starts its own host loop only when enabled.
	writeDesktopModuleMarker(t, filepath.Join(state, "team", "roster.json"), `{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}`)
	app.startModuleBackgroundServices(app.desktopModuleSelection())
	app.teamState.mu.Lock()
	teamDone = app.teamState.done
	app.teamState.mu.Unlock()
	if teamDone == nil {
		t.Fatal("team module did not start team host")
	}
	cancel()
	_ = app.stopTeamHostContext(context.Background())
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
	for _, id := range []string{"browser", "team", "bots"} {
		if view := byID[id]; view.Installed || view.Enabled || view.Source != "missing" {
			t.Fatalf("unused %s module view = %+v, want missing", id, view)
		}
	}
}

func TestDesktopModuleResolverHonorsNarrowingConfig(t *testing.T) {
	isolateDesktopUserDirs(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	state := config.MemoryUserDir()
	writeDesktopModuleMarker(t, filepath.Join(state, "team", "roster.json"), `{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}`)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[modules]\nteam = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	selection := app.desktopModuleSelection()
	if selection.TeamEnabled() {
		t.Fatal("config did not narrow desktop module selection")
	}
}
