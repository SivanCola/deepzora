package modules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func boolPtr(v bool) *bool { return &v }

func installOfficialModule(t *testing.T, home, name string, enabled bool) {
	t.Helper()
	st, err := pluginpkg.LoadState(home)
	if err != nil {
		t.Fatal(err)
	}
	replaced := false
	for i := range st.Plugins {
		if st.Plugins[i].Name == name && st.Plugins[i].Source == "plugincenter:official/"+name {
			st.Plugins[i].Enabled = enabled
			replaced = true
		}
	}
	if !replaced {
		st.Plugins = append(st.Plugins, pluginpkg.InstalledPlugin{
			Name:    name,
			Source:  "plugincenter:official/" + name,
			Root:    "plugins/" + name,
			Enabled: enabled,
		})
	}
	if err := pluginpkg.SaveState(home, st); err != nil {
		t.Fatal(err)
	}
}

func TestResolveFreshHomeOnlyPreinstallsCoding(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	sel := ResolveAt(home, state, config.Default())
	if !sel.CodingEnabled() || sel.State(Coding).Source != "builtin" {
		t.Fatalf("coding = %+v", sel.State(Coding))
	}
	if sel.SchedulerEnabled() || sel.State(Scheduler).Installed {
		t.Fatalf("scheduler must not be installed on a fresh home: %+v", sel.State(Scheduler))
	}
	if len(sel.States()) != 2 {
		t.Fatalf("module states = %+v, want coding and scheduler only", sel.States())
	}
}

func TestResolveConfigCanOnlyNarrow(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	cfg := config.Default()
	cfg.Modules.Coding = boolPtr(false)
	cfg.Modules.Scheduler = boolPtr(true)
	sel := ResolveAt(home, state, cfg)
	if sel.CodingEnabled() {
		t.Fatal("config false did not disable coding")
	}
	if sel.SchedulerEnabled() {
		t.Fatal("config enabled an uninstalled optional module")
	}
	installOfficialModule(t, home, "scheduler", false)
	sel = ResolveAt(home, state, cfg)
	if sel.SchedulerEnabled() {
		t.Fatal("config widened a disabled official module")
	}
	installOfficialModule(t, home, "scheduler", true)
	if !ResolveAt(home, state, nil).SchedulerEnabled() {
		t.Fatal("installed scheduler was not enabled")
	}
	cfg.Modules.Scheduler = boolPtr(false)
	if ResolveAt(home, state, cfg).SchedulerEnabled() {
		t.Fatal("config false did not narrow the installed scheduler")
	}
}

func TestResolveDisablesModuleWithInvalidRecordedAuthorization(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	installOfficialModule(t, home, "scheduler", true)
	setAuth := func(tier string) {
		st, err := pluginpkg.LoadState(home)
		if err != nil {
			t.Fatal(err)
		}
		for i := range st.Plugins {
			if st.Plugins[i].Name == "scheduler" {
				st.Plugins[i].AuthorizedTier = tier
			}
		}
		if err := pluginpkg.SaveState(home, st); err != nil {
			t.Fatal(err)
		}
	}
	setAuth("bogus")
	if sel := ResolveAt(home, state, nil); sel.SchedulerEnabled() {
		t.Fatalf("invalid recorded authorization enabled scheduler: %+v", sel.State(Scheduler))
	}
	setAuth("basic")
	if sel := ResolveAt(home, state, nil); !sel.SchedulerEnabled() {
		t.Fatalf("basic recorded authorization disabled scheduler: %+v", sel.State(Scheduler))
	}
}

func TestResolveLegacyUpgradeKeepsUsedModules(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	cfg := config.Default()
	sel := ResolveAt(home, state, cfg)
	if !sel.SchedulerEnabled() || sel.State(Scheduler).Source != "legacy" {
		t.Fatalf("scheduler legacy state = %+v enabled=%v", sel.State(Scheduler), sel.SchedulerEnabled())
	}
	cfg.Modules.Scheduler = boolPtr(false)
	if ResolveAt(home, state, cfg).SchedulerEnabled() {
		t.Fatal("legacy scheduler ignored config narrowing")
	}
	write(filepath.Join(home, "plugin-center.lock.json"), `{"version":1,"entries":[],"removed":["official/scheduler"]}`)
	cfg.Modules.Scheduler = nil
	if ResolveAt(home, state, cfg).SchedulerEnabled() {
		t.Fatal("uninstalled official scheduler was resurrected from legacy marker")
	}
	fresh := ResolveAt(t.TempDir(), t.TempDir(), cfg)
	if fresh.SchedulerEnabled() {
		t.Fatalf("empty homes inherited legacy modules: %+v", fresh.States())
	}
}

func TestResolveEmptyLegacyCollectionsDoNotInstallModules(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"schemaVersion":2,"tasks":[]}`)
	sel := ResolveAt(home, state, nil)
	if !sel.CodingEnabled() {
		t.Fatal("coding module must stay enabled")
	}
	if sel.SchedulerEnabled() || sel.State(Scheduler).Installed {
		t.Fatalf("scheduler installed from empty legacy collection: %+v", sel.State(Scheduler))
	}
}

func TestWithEnabledNeverInstallsMissingModule(t *testing.T) {
	sel := ResolveAt(t.TempDir(), t.TempDir(), nil).WithEnabled(Scheduler, true)
	if sel.SchedulerEnabled() {
		t.Fatal("WithEnabled installed an uninstalled module")
	}
	legacy := LegacySelection().WithEnabled(Scheduler, false)
	if legacy.SchedulerEnabled() || !legacy.CodingEnabled() {
		t.Fatalf("legacy narrow = %+v", legacy.States())
	}
}

func TestResolveCorruptStateFilesFailClosed(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)

	assertOnlyCoding := func(label string, sel Selection) {
		t.Helper()
		if !sel.CodingEnabled() {
			t.Fatalf("%s: coding disabled", label)
		}
		if sel.SchedulerEnabled() || sel.State(Scheduler).Installed {
			t.Fatalf("%s: scheduler resurrected from legacy markers: %+v", label, sel.State(Scheduler))
		}
	}

	lockPath := filepath.Join(home, "plugin-center.lock.json")
	write(lockPath, `{"version":1,"removed":["official/scheduler"`)
	assertOnlyCoding("corrupt lock", ResolveAt(home, state, nil))
	write(lockPath, `{"version":99,"entries":[],"removed":[]}`)
	assertOnlyCoding("unsupported lock version", ResolveAt(home, state, nil))
	write(lockPath, `{"version":1,"entries":[],"removed":["official/scheduler"]}`)
	if ResolveAt(home, state, nil).SchedulerEnabled() {
		t.Fatal("uninstalled official scheduler was resurrected from legacy marker")
	}

	write(lockPath, `{"version":1,"entries":[],"removed":[]}`)
	statePath := filepath.Join(home, "plugin-packages.json")
	write(statePath, `{"version":1,"plugins":[`)
	assertOnlyCoding("corrupt plugin state", ResolveAt(home, state, nil))
	write(statePath, `{"version":1,"plugins":[]}`)
	sel := ResolveAt(home, state, config.Default())
	if !sel.SchedulerEnabled() || sel.State(Scheduler).Source != "legacy" {
		t.Fatalf("repaired plugin state = %+v", sel.States())
	}
}
